// Package queryexec 实现查询执行器 worker：把 session 的 intent 任务转成
// 对数据源连接器的 blessed SQL 模板查询，并把结果写回 Task.Result。
//
// 这是 MOMUS 缺陷1 的核心修复：只支持 blessed（白名单）参数化 SQL 模板，
// 不做 NL2SQL / 语义层；参数只从 Task.Input 取、以 $1/$2 参数化，
// 绝不拼接用户输入进 SQL，杜绝注入。
package queryexec

import (
	"context"
	"fmt"

	"aiops/internal/session"
)

// Queryer 抽象数据源查询（由 DB 连接器实现），避免 import 具体 DB 包。
type Queryer interface {
	Query(ctx context.Context, sql string, args ...any) ([]map[string]any, error)
}

// TaskStateMachine 推进任务状态机的窄接口（*session.Impl 满足）。
// TransitionTask 是 *Impl 的方法而非 Store/Service 接口方法，故用窄接口注入。
type TaskStateMachine interface {
	TransitionTask(ctx context.Context, taskID, from, to string) error
}

const (
	// defaultLimit 未指定 limit 时的默认返回条数。
	defaultLimit = 10
	// maxLimit limit 上限，超过即截断。
	maxLimit = 100
)

// errUnsupportedIntent 无 blessed 模板（design_qa / 未知 intent）时的拒答原因，
// 附"为什么拒 + 下一步"。
const errUnsupportedIntent = "该查询类型本期不支持，请查阅原始平台/联系值班"

// Executor 查询执行器：消费 pending/running 任务，执行后写回结果。
type Executor struct {
	store     session.Store
	queryer   Queryer
	sm        TaskStateMachine
	templates map[string]string
}

// New 构造执行器。sm 用于推进任务状态机（*session.Impl 满足）。
func New(store session.Store, queryer Queryer, sm TaskStateMachine) *Executor {
	return &Executor{
		store:     store,
		queryer:   queryer,
		sm:        sm,
		templates: defaultTemplates(),
	}
}

// Execute 消费一个任务：按 intent 选 blessed SQL 模板，参数化执行，写回结果。
//
// 返回 error 表示任务未能按预期推进（不存在、状态非法、状态迁移失败、
// 查询失败）；design_qa / 未知 intent 会置 rejected 并返回 nil。
func (e *Executor) Execute(ctx context.Context, taskID string) error {
	t, ok := e.store.GetTask(ctx, taskID)
	if !ok {
		return session.ErrTaskNotFound
	}
	if t.Status != session.TaskPending && t.Status != session.TaskRunning {
		return fmt.Errorf("queryexec: task %s status %q is not executable", taskID, t.Status)
	}

	tmpl, ok := e.templates[t.Intent]
	if !ok {
		// design_qa 或未知 intent：白名单无模板 → 拒答。
		return e.reject(ctx, t)
	}

	// 推进 pending -> running（已 running 的重试不再迁移）。
	if t.Status == session.TaskPending {
		if err := e.sm.TransitionTask(ctx, taskID, session.TaskPending, session.TaskRunning); err != nil {
			return err
		}
	}

	args, err := argsFor(t.Intent, t.Input)
	if err != nil {
		return e.fail(ctx, taskID, err)
	}

	rows, err := e.queryer.Query(ctx, tmpl, args...)
	if err != nil {
		return e.fail(ctx, taskID, err)
	}

	return e.complete(ctx, taskID, rows)
}

// reject 将任务置 rejected 并写入拒答原因（无 rejected 状态迁移，直接落库）。
func (e *Executor) reject(ctx context.Context, t session.Task) error {
	reason := errUnsupportedIntent
	t.Status = session.TaskRejected
	t.ErrorReason = &reason
	return e.store.SaveTask(ctx, t)
}

// fail 推进 running -> failed 并记录错误原因，返回原始 cause 供调用方感知。
func (e *Executor) fail(ctx context.Context, taskID string, cause error) error {
	if err := e.sm.TransitionTask(ctx, taskID, session.TaskRunning, session.TaskFailed); err != nil {
		return err
	}
	t, ok := e.store.GetTask(ctx, taskID)
	if !ok {
		return session.ErrTaskNotFound
	}
	reason := cause.Error()
	t.ErrorReason = &reason
	if err := e.store.SaveTask(ctx, t); err != nil {
		return err
	}
	return cause
}

// complete 推进 running -> done 并把查询结果写入 Result。
func (e *Executor) complete(ctx context.Context, taskID string, rows []map[string]any) error {
	if err := e.sm.TransitionTask(ctx, taskID, session.TaskRunning, session.TaskDone); err != nil {
		return err
	}
	t, ok := e.store.GetTask(ctx, taskID)
	if !ok {
		return session.ErrTaskNotFound
	}
	t.Result = map[string]any{"rows": rows}
	return e.store.SaveTask(ctx, t)
}

// argsFor 按 intent 从 Task.Input 提取参数，返回模板的参数化参数列表。
// 只读取白名单键，任何缺失/类型错误都返回 error（走 failed 路径）。
func argsFor(intent string, input map[string]any) ([]any, error) {
	switch intent {
	case session.IntentQueryMetric:
		name, ok := asString(input["name"])
		if !ok {
			return nil, fmt.Errorf("queryexec: query_metric 缺少字符串参数 name")
		}
		return []any{name, limitValue(input)}, nil
	case session.IntentQueryLog:
		service, ok := asString(input["service"])
		if !ok {
			return nil, fmt.Errorf("queryexec: query_log 缺少字符串参数 service")
		}
		return []any{service, limitValue(input)}, nil
	case session.IntentQueryEvent:
		namespace, ok := asString(input["namespace"])
		if !ok {
			return nil, fmt.Errorf("queryexec: query_event 缺少字符串参数 namespace")
		}
		return []any{namespace, limitValue(input)}, nil
	case session.IntentQueryStatus:
		service, ok := asString(input["service"])
		if !ok {
			return nil, fmt.Errorf("queryexec: query_status 缺少字符串参数 service")
		}
		return []any{service}, nil
	default:
		return nil, fmt.Errorf("queryexec: unsupported intent %q", intent)
	}
}

// asString 读取字符串参数。
func asString(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

// asInt 读取整数参数（兼容 JSON 反序列化出的 float64）。
func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case float32:
		return int(n), true
	default:
		return 0, false
	}
}

// limitValue 返回 limit 参数：缺省 defaultLimit，非正取默认，超 maxLimit 截断。
func limitValue(input map[string]any) int {
	n := defaultLimit
	if v, ok := asInt(input["limit"]); ok && v > 0 {
		n = v
	}
	if n > maxLimit {
		n = maxLimit
	}
	return n
}

// Package dsquery 实现数据源查询执行器 worker：把 session 的 query_status
// 意图路由到数据源 Registry 的状态查询，并把结果写回 Task.Result。
//
// 这是「数据源接入」的执行器，由 mockim 的 ExecFunc 或 cmd/demo 装配调用；
// 只处理 query_status 意图，其余 intent 置 rejected。
package dsquery

import (
	"context"
	"fmt"

	"aiops/internal/datasource"
	"aiops/internal/session"
)

// TaskStateMachine 推进任务状态机的窄接口（*session.Impl 满足）。
// TransitionTask 是 *Impl 的方法而非 Store/Service 接口方法，故用窄接口注入。
type TaskStateMachine interface {
	TransitionTask(ctx context.Context, taskID, from, to string) error
}

// errUnsupportedIntent 非 query_status 意图的拒答原因，附"为什么拒 + 下一步"。
const errUnsupportedIntent = "该查询类型请走 queryexec/联系值班"

// Executor 数据源状态查询执行器：消费 query_status 任务，写回结果。
type Executor struct {
	store session.Store
	reg   *datasource.Registry
	sm    TaskStateMachine
}

// New 构造执行器。sm 用于推进任务状态机（*session.Impl 满足）。
func New(store session.Store, reg *datasource.Registry, sm TaskStateMachine) *Executor {
	return &Executor{store: store, reg: reg, sm: sm}
}

// Execute 消费一个 query_status 任务：查数据源状态，写回 Task.Result。
//
// 仅处理 query_status；其他 intent 置 rejected（附原因+下一步）并返回 nil。
// 返回 error 表示任务未能按预期推进：不存在、状态非法、状态迁移失败、落库失败。
func (e *Executor) Execute(ctx context.Context, taskID string) error {
	t, ok := e.store.GetTask(ctx, taskID)
	if !ok {
		return session.ErrTaskNotFound
	}
	if t.Status != session.TaskPending && t.Status != session.TaskRunning {
		return fmt.Errorf("dsquery: task %s status %q is not executable", taskID, t.Status)
	}
	if t.Intent != session.IntentQueryStatus {
		return e.reject(ctx, t)
	}

	// 推进 pending -> running（已 running 的重试不再迁移）。
	if t.Status == session.TaskPending {
		if err := e.sm.TransitionTask(ctx, taskID, session.TaskPending, session.TaskRunning); err != nil {
			return err
		}
	}

	sts := filterByName(e.reg.Status(ctx), asName(t.Input))
	return e.complete(ctx, taskID, sts)
}

// reject 将非 query_status 任务置 rejected 并写入拒答原因（直接落库）。
func (e *Executor) reject(ctx context.Context, t session.Task) error {
	reason := errUnsupportedIntent
	t.Status = session.TaskRejected
	t.ErrorReason = &reason
	return e.store.SaveTask(ctx, t)
}

// complete 推进 running -> done 并把状态快照写入 Result。
func (e *Executor) complete(ctx context.Context, taskID string, sts []datasource.Status) error {
	if err := e.sm.TransitionTask(ctx, taskID, session.TaskRunning, session.TaskDone); err != nil {
		return err
	}
	t, ok := e.store.GetTask(ctx, taskID)
	if !ok {
		return session.ErrTaskNotFound
	}
	t.Result = toResult(sts)
	return e.store.SaveTask(ctx, t)
}

// filterByName 按 name 过滤状态快照；name 为空返回全部。
func filterByName(sts []datasource.Status, name string) []datasource.Status {
	if name == "" {
		return sts
	}
	out := make([]datasource.Status, 0, len(sts))
	for _, st := range sts {
		if st.Name == name {
			out = append(out, st)
		}
	}
	return out
}

// toResult 把 []Status 序列化为 Result（type 转 string）。
func toResult(sts []datasource.Status) map[string]any {
	items := make([]any, 0, len(sts))
	for _, st := range sts {
		items = append(items, map[string]any{
			"name":     st.Name,
			"type":     string(st.Type),
			"healthy":  st.Healthy,
			"error":    st.Error,
			"describe": st.Describe,
		})
	}
	return map[string]any{"datasources": items}
}

// asName 读取 input["name"]（非字符串或缺失均视为空，不触发过滤）。
func asName(input map[string]any) string {
	if input == nil {
		return ""
	}
	s, _ := input["name"].(string)
	return s
}

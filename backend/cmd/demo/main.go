// Command demo 是 AI 智能运维平台的端到端演示：mock IM + 真实数据源 +
// dsquery 执行器，跑通「用户消息 → 查数据源状态 → 回推结果」。
//
// 真实 IM 接入时仅替换 mockim，其余链路（session/datasource/dsquery）不变。
// 凭据全部从环境变量注入，未设置则跳过对应源（不 panic、不硬编码）。
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"

	"aiops/internal/datasource"
	"aiops/internal/dsquery"
	"aiops/internal/mockim"
	"aiops/internal/redisclient"
	"aiops/internal/session"
)

// assemble 装配端到端链路（可测试，不接真实网络）：
//
//	session.NewImpl(MemoryStore) → datasource.NewRegistry(sources...) →
//	dsquery.New(store, reg, sm) → mockim.New(sess, sess, execFunc)
//
// execFunc 把 dsquery.Execute 包成 mockim.ExecFunc。返回 adapter 与
// registry 及 *session.Impl，供测试与 main 复用。
func assemble(sources ...datasource.Source) (*mockim.Adapter, *datasource.Registry, *session.Impl) {
	store := session.NewMemoryStore()
	sess := session.NewImpl(store)
	reg := datasource.NewRegistry(sources...)
	ex := dsquery.New(store, reg, sess)
	exec := func(ctx context.Context, taskID string) error { return ex.Execute(ctx, taskID) }
	adapter := mockim.New(sess, sess, exec)
	return adapter, reg, sess
}

// run 走一次「用户消息 → 查询 → 回推」：调 adapter.Send 同步返回最终任务结果。
func run(ctx context.Context, adapter *mockim.Adapter, userID, intent string, input map[string]any) (session.TaskResult, error) {
	return adapter.Send(ctx, userID, intent, input)
}

func main() {
	ctx := context.Background()
	adapter, _, _ := assemble(buildSources(ctx)...)

	res, err := run(ctx, adapter, "alice", session.IntentQueryStatus, map[string]any{})
	if err != nil {
		fmt.Fprintf(os.Stderr, "demo: %v\n", err)
		os.Exit(1)
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(res); err != nil {
		fmt.Fprintf(os.Stderr, "demo: encode result: %v\n", err)
		os.Exit(1)
	}
}

// buildSources 按环境变量构建真实数据源；未设置的源打印 "skipped" 并跳过。
func buildSources(ctx context.Context) []datasource.Source {
	var sources []datasource.Source

	if dsn := os.Getenv("DEMO_MYSQL_DSN"); dsn != "" {
		db, err := sql.Open("mysql", dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "mysql skipped: %v\n", err)
		} else {
			sources = append(sources, datasource.NewMySQLSource("mysql", db))
		}
	} else {
		fmt.Fprintln(os.Stderr, "mysql skipped: DEMO_MYSQL_DSN unset")
	}

	if dsn := os.Getenv("DEMO_PGSQL_DSN"); dsn != "" {
		db, err := sql.Open("pgx", dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "pgsql skipped: %v\n", err)
		} else {
			sources = append(sources, datasource.NewPostgresSource("pgsql", db))
		}
	} else {
		fmt.Fprintln(os.Stderr, "pgsql skipped: DEMO_PGSQL_DSN unset")
	}

	if addr := os.Getenv("DEMO_REDIS_ADDR"); addr != "" {
		cli, err := redisclient.Dial(ctx, addr)
		if err == nil {
			if pw := os.Getenv("DEMO_REDIS_PASSWORD"); pw != "" {
				err = cli.Auth(ctx, pw)
			}
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "redis skipped: %v\n", err)
		} else {
			sources = append(sources, datasource.NewRedisSource("redis", cli))
		}
	} else {
		fmt.Fprintln(os.Stderr, "redis skipped: DEMO_REDIS_ADDR unset")
	}

	if path := os.Getenv("DEMO_KUBECONFIG"); path != "" {
		kc, err := datasource.NewK8sClient(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "k8s skipped: %v\n", err)
		} else {
			sources = append(sources, datasource.NewK8sSource("k8s", kc))
		}
	} else {
		fmt.Fprintln(os.Stderr, "k8s skipped: DEMO_KUBECONFIG unset")
	}

	return sources
}

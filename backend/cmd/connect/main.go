// Command connect 是对已部署的真实数据源做只读联调验证的工具。
//
// 验证目标（凭据由环境变量注入，未设置则跳过对应源）：
//   - MySQL：连通 + SELECT 1 + SHOW DATABASES
//   - Redis：连通 + AUTH + PING + INFO + DBSIZE
//   - PostgreSQL：连通 + SELECT version() + 列出 schema
//   - K8s：mTLS 连通 + /version + list pods
//
// 环境变量：CONNECT_MYSQL_DSN / CONNECT_REDIS_ADDR / CONNECT_REDIS_PASSWORD /
// CONNECT_PGSQL_DSN / CONNECT_KUBECONFIG。
//
// 全部只读，不写任何数据。仅用于验证后端各客户端/连接器与真实目标
// 协议的对接正确性，不作为生产接入路径。
package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"

	"aiops/internal/redisclient"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if dsn := os.Getenv("CONNECT_MYSQL_DSN"); dsn != "" {
		verifyMySQL(ctx, dsn)
	} else {
		fmt.Println("MySQL skipped (CONNECT_MYSQL_DSN 未设置)")
	}

	if addr := os.Getenv("CONNECT_REDIS_ADDR"); addr != "" {
		verifyRedis(ctx, addr, os.Getenv("CONNECT_REDIS_PASSWORD"))
	} else {
		fmt.Println("Redis skipped (CONNECT_REDIS_ADDR 未设置)")
	}

	if dsn := os.Getenv("CONNECT_PGSQL_DSN"); dsn != "" {
		verifyPG(ctx, dsn)
	} else {
		fmt.Println("PostgreSQL skipped (CONNECT_PGSQL_DSN 未设置)")
	}

	if kc := os.Getenv("CONNECT_KUBECONFIG"); kc != "" {
		verifyK8sAt(ctx, kc)
	} else {
		fmt.Println("K8s skipped (CONNECT_KUBECONFIG 未设置)")
	}
}

func verifyMySQL(ctx context.Context, dsn string) {
	fmt.Println("=== MySQL ===")
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		fmt.Printf("  open error: %v\n", err)
		return
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)

	if err := db.PingContext(ctx); err != nil {
		fmt.Printf("  ping FAIL: %v\n", err)
		return
	}
	var v int
	if err := db.QueryRowContext(ctx, "SELECT 1").Scan(&v); err != nil {
		fmt.Printf("  SELECT 1 FAIL: %v\n", err)
		return
	}
	fmt.Printf("  OK: SELECT 1 = %d\n", v)

	rows, err := db.QueryContext(ctx, "SHOW DATABASES")
	if err != nil {
		fmt.Printf("  SHOW DATABASES FAIL: %v\n", err)
		return
	}
	defer rows.Close()
	var dbs []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			fmt.Printf("  scan db FAIL: %v\n", err)
			return
		}
		dbs = append(dbs, name)
	}
	fmt.Printf("  databases(%d): %v\n", len(dbs), dbs)
}

func verifyRedis(ctx context.Context, addr, pwd string) {
	fmt.Println("=== Redis ===")
	c, err := redisclient.Dial(ctx, addr)
	if err != nil {
		fmt.Printf("  dial FAIL: %v\n", err)
		return
	}
	defer c.Close()

	if pwd != "" {
		if err := c.Auth(ctx, pwd); err != nil {
			fmt.Printf("  AUTH FAIL: %v\n", err)
			return
		}
		fmt.Println("  AUTH OK")
	}

	v, err := c.Do(ctx, "PING")
	if err != nil {
		fmt.Printf("  PING FAIL: %v\n", err)
		return
	}
	fmt.Printf("  PING = %v\n", v)

	if dbsize, err := c.Do(ctx, "DBSIZE"); err == nil {
		fmt.Printf("  DBSIZE = %v\n", dbsize)
	} else {
		fmt.Printf("  DBSIZE FAIL: %v\n", err)
	}

	if info, err := c.Do(ctx, "INFO", "server"); err == nil {
		if s, ok := info.(string); ok && len(s) > 80 {
			s = s[:80] + "..."
		}
		fmt.Printf("  INFO server = %v\n", info)
	} else {
		fmt.Printf("  INFO FAIL: %v\n", err)
	}
}

func verifyPG(ctx context.Context, dsn string) {
	fmt.Println("=== PostgreSQL ===")
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		fmt.Printf("  open error: %v\n", err)
		return
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)

	if err := db.PingContext(ctx); err != nil {
		fmt.Printf("  ping FAIL: %v\n", err)
		return
	}
	var version string
	if err := db.QueryRowContext(ctx, "SELECT version()").Scan(&version); err != nil {
		fmt.Printf("  SELECT version() FAIL: %v\n", err)
		return
	}
	fmt.Printf("  OK: %s\n", version)

	rows, err := db.QueryContext(ctx, "SELECT schema_name FROM information_schema.schemata ORDER BY schema_name")
	if err != nil {
		fmt.Printf("  list schemata FAIL: %v\n", err)
		return
	}
	defer rows.Close()
	var schemas []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			fmt.Printf("  scan schema FAIL: %v\n", err)
			return
		}
		schemas = append(schemas, s)
	}
	fmt.Printf("  schemas(%d): %v\n", len(schemas), schemas)
}

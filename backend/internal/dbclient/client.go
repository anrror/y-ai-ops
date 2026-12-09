// Package dbclient 提供 PostgreSQL 只读查询客户端：对 *sql.DB 执行参数化
// 只读查询，返回列名到值的行集。只读语义由账号层 REVOKE DDL/DML 保证
// （方案 2.1.1 / T-05），本包结构上不提供任何写方法，仅暴露 Query。
package dbclient

import (
	"context"
	"database/sql"
)

// Client 是数据库只读查询客户端，持有 *sql.DB。
type Client struct {
	db *sql.DB
}

// New 构造只读查询客户端。
func New(db *sql.DB) *Client { return &Client{db: db} }

// Query 执行参数化只读查询，返回行集（列名 → 值）。
//
// 调用方必须传模板 + 参数（args 独立传参，不做拼接）；本方法只做
// db.QueryContext 与行扫描，不含任何写路径。jsonb 列返回 []byte，
// 由调用方自行 unmarshal；NULL 列值为 nil。
func (c *Client) Query(ctx context.Context, sql string, args ...any) ([]map[string]any, error) {
	rows, err := c.db.QueryContext(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	// 预分配空切片：无结果时返回非 nil 空切片。
	out := make([]map[string]any, 0)
	for rows.Next() {
		values := make([]any, len(columns))
		ptrs := make([]any, len(columns))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(columns))
		for i, col := range columns {
			row[col] = values[i]
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

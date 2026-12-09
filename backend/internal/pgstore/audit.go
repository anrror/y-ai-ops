package pgstore

import (
	"context"

	"aiops/internal/audit"
)

// AuditStore 是 audit.Store 的 PostgreSQL 实现。
type AuditStore struct {
	db *DB
}

var _ audit.Store = (*AuditStore)(nil)

// NewAuditStore 构造 AuditStore。
func NewAuditStore(db *DB) *AuditStore { return &AuditStore{db: db} }

const (
	auditInsertSQL = `INSERT INTO audit_event (id, who, "when", what, target, source, result, exposed_to) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
	auditListSQL   = `SELECT who, "when", what, target, source, result, exposed_to FROM audit_event ORDER BY "when" ASC`
)

// Append 追加一条审计事件。audit_event.id 由本层生成（AuditEvent 模型无 ID 字段）。
func (s *AuditStore) Append(ctx context.Context, ev audit.AuditEvent) error {
	id, err := newID()
	if err != nil {
		return err
	}
	exposed, err := marshalJSON(ev.ExposedTo)
	if err != nil {
		return err
	}
	_, err = s.db.db.ExecContext(ctx, auditInsertSQL,
		id, ev.Who, ev.When, ev.What, ev.Target, ev.Source, ev.Result, exposed)
	return err
}

// List 按发生时间升序返回全部审计事件。
func (s *AuditStore) List(ctx context.Context) []audit.AuditEvent {
	rows, err := s.db.db.QueryContext(ctx, auditListSQL)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []audit.AuditEvent
	for rows.Next() {
		var (
			ev      audit.AuditEvent
			exposed []byte
		)
		if err := rows.Scan(&ev.Who, &ev.When, &ev.What, &ev.Target, &ev.Source, &ev.Result, &exposed); err != nil {
			return nil
		}
		if err := unmarshalJSON(exposed, &ev.ExposedTo); err != nil {
			return nil
		}
		out = append(out, ev)
	}
	return out
}

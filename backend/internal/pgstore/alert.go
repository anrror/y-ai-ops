package pgstore

import (
	"context"
	"database/sql"
	"time"

	"aiops/internal/alert"
)

// AlertStore 是 alert.Store 的 PostgreSQL 实现。
//
// 注意：alert.Store 契约含 12 方法，其中 RecordFeedback/ListFeedback 对应
// alert_feedback 表，该表不在既有 migrations 中，需配套迁移补建
// （见 feedbackInsertSQL 上方 DDL 注释）。
type AlertStore struct {
	db *DB
}

var _ alert.Store = (*AlertStore)(nil)

// NewAlertStore 构造 AlertStore。
func NewAlertStore(db *sql.DB) *AlertStore { return &AlertStore{db: NewDB(db)} }

const (
	alertUpsertSQL = `INSERT INTO alert (source_fingerprint, source_system, status, severity, service_id, labels, first_seen_at, last_change_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (source_fingerprint) DO UPDATE SET source_system = EXCLUDED.source_system, status = EXCLUDED.status, severity = EXCLUDED.severity, service_id = EXCLUDED.service_id, labels = EXCLUDED.labels, first_seen_at = EXCLUDED.first_seen_at, last_change_at = EXCLUDED.last_change_at`
	alertGetSQL    = `SELECT source_fingerprint, source_system, status, severity, service_id, labels, first_seen_at, last_change_at FROM alert WHERE source_fingerprint = $1`

	enrichmentInsertSQL = `INSERT INTO alert_enrichment (id, source_fingerprint, conclusion, provenance, degraded_level, created_at) VALUES ($1, $2, $3, $4, $5, $6)`
	enrichmentGetSQL    = `SELECT id, source_fingerprint, conclusion, provenance, degraded_level, created_at FROM alert_enrichment WHERE id = $1`
	enrichmentListSQL   = `SELECT id, source_fingerprint, conclusion, provenance, degraded_level, created_at FROM alert_enrichment ORDER BY created_at ASC`

	dispatchInsertSQL = `INSERT INTO alert_dispatch (id, source_fingerprint, window_start, status, conclusion_id, severity_level, delivered_at, retry_count) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (source_fingerprint, window_start) DO NOTHING`
	dispatchGetSQL    = `SELECT id, source_fingerprint, window_start, status, conclusion_id, severity_level, delivered_at, retry_count FROM alert_dispatch WHERE id = $1`
	dispatchListSQL   = `SELECT id, source_fingerprint, window_start, status, conclusion_id, severity_level, delivered_at, retry_count FROM alert_dispatch WHERE status = $1 ORDER BY severity_level DESC, window_start ASC, id ASC`
	dispatchUpdateSQL = `UPDATE alert_dispatch SET source_fingerprint = $2, window_start = $3, status = $4, conclusion_id = $5, severity_level = $6, delivered_at = $7, retry_count = $8 WHERE id = $1`
	retrySQL          = `UPDATE alert_dispatch SET retry_count = retry_count + 1, status = 'pending' WHERE id = $1`

	// 反馈表需配套迁移建表：
	// CREATE TABLE alert_feedback (id text PRIMARY KEY, source_fingerprint text NOT NULL,
	//   useful boolean NOT NULL, "at" timestamptz NOT NULL);
	feedbackInsertSQL = `INSERT INTO alert_feedback (id, source_fingerprint, useful, "at") VALUES ($1, $2, $3, $4)`
	feedbackListSQL   = `SELECT source_fingerprint, useful, "at" FROM alert_feedback ORDER BY "at" ASC`

	firingUnenrichedSQL = `SELECT source_fingerprint, source_system, status, severity, service_id, labels, first_seen_at, last_change_at FROM alert WHERE status = $1 AND NOT EXISTS (SELECT 1 FROM alert_enrichment WHERE source_fingerprint = alert.source_fingerprint) ORDER BY first_seen_at ASC`
)

// PutAlert 幂等写入告警（同 fingerprint 覆盖）。
func (s *AlertStore) PutAlert(ctx context.Context, a alert.Alert) error {
	labels, err := marshalJSON(a.Labels)
	if err != nil {
		return err
	}
	_, err = s.db.db.ExecContext(ctx, alertUpsertSQL,
		a.SourceFingerprint, a.SourceSystem, a.Status, a.Severity, nullableText(a.ServiceID), labels, a.FirstSeenAt, a.LastChangeAt)
	return err
}

// GetAlert 按 fingerprint 读取告警；未命中返回 (Alert{}, false)。
func (s *AlertStore) GetAlert(ctx context.Context, fingerprint string) (alert.Alert, bool) {
	row := s.db.db.QueryRowContext(ctx, alertGetSQL, fingerprint)
	var (
		a       alert.Alert
		service sql.NullString
		labels  []byte
	)
	if err := row.Scan(&a.SourceFingerprint, &a.SourceSystem, &a.Status, &a.Severity, &service, &labels, &a.FirstSeenAt, &a.LastChangeAt); err != nil {
		return alert.Alert{}, false
	}
	if service.Valid {
		a.ServiceID = &service.String
	}
	if err := unmarshalJSON(labels, &a.Labels); err != nil {
		return alert.Alert{}, false
	}
	return a, true
}

// PutEnrichment 写入一条富化结论。
func (s *AlertStore) PutEnrichment(ctx context.Context, e alert.Enrichment) error {
	id := e.ID
	if id == "" {
		var err error
		id, err = newID()
		if err != nil {
			return err
		}
	}
	conclusion, err := marshalJSON(e.Conclusion)
	if err != nil {
		return err
	}
	provenance, err := marshalJSON(e.Provenance)
	if err != nil {
		return err
	}
	_, err = s.db.db.ExecContext(ctx, enrichmentInsertSQL, id, e.SourceFingerprint, conclusion, provenance, e.DegradedLevel, e.CreatedAt)
	return err
}

// GetEnrichment 按 ID 读取富化结论；未命中返回 (Enrichment{}, false)。
func (s *AlertStore) GetEnrichment(ctx context.Context, id string) (alert.Enrichment, bool) {
	row := s.db.db.QueryRowContext(ctx, enrichmentGetSQL, id)
	var (
		e          alert.Enrichment
		conclusion []byte
		provenance []byte
	)
	if err := row.Scan(&e.ID, &e.SourceFingerprint, &conclusion, &provenance, &e.DegradedLevel, &e.CreatedAt); err != nil {
		return alert.Enrichment{}, false
	}
	if err := unmarshalJSON(conclusion, &e.Conclusion); err != nil {
		return alert.Enrichment{}, false
	}
	if err := unmarshalJSON(provenance, &e.Provenance); err != nil {
		return alert.Enrichment{}, false
	}
	return e, true
}

// ListEnrichments 按 created_at 升序返回全部富化结论。
func (s *AlertStore) ListEnrichments(ctx context.Context) []alert.Enrichment {
	rows, err := s.db.db.QueryContext(ctx, enrichmentListSQL)
	if err != nil {
		return nil
	}
	defer rows.Close()

	out := make([]alert.Enrichment, 0)
	for rows.Next() {
		var (
			e          alert.Enrichment
			conclusion []byte
			provenance []byte
		)
		if err := rows.Scan(&e.ID, &e.SourceFingerprint, &conclusion, &provenance, &e.DegradedLevel, &e.CreatedAt); err != nil {
			return nil
		}
		if err := unmarshalJSON(conclusion, &e.Conclusion); err != nil {
			return nil
		}
		if err := unmarshalJSON(provenance, &e.Provenance); err != nil {
			return nil
		}
		out = append(out, e)
	}
	return out
}

// PutDispatch 幂等写入 dispatch；(source_fingerprint, window_start) 冲突时返回 ErrConflict。
func (s *AlertStore) PutDispatch(ctx context.Context, d alert.Dispatch) error {
	id := d.ID
	if id == "" {
		var err error
		id, err = newID()
		if err != nil {
			return err
		}
	}
	res, err := s.db.db.ExecContext(ctx, dispatchInsertSQL,
		id, d.SourceFingerprint, d.WindowStart, d.Status, nullableText(d.ConclusionID), d.SeverityLevel, nullableTime(d.DeliveredAt), d.RetryCount)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return alert.ErrConflict
	}
	return nil
}

// GetDispatch 按 ID 读取 dispatch；未命中返回 (Dispatch{}, false)。
func (s *AlertStore) GetDispatch(ctx context.Context, id string) (alert.Dispatch, bool) {
	row := s.db.db.QueryRowContext(ctx, dispatchGetSQL, id)
	d, ok := scanDispatch(row)
	if !ok {
		return alert.Dispatch{}, false
	}
	return d, true
}

// ListPendingDispatch 返回全部 status='pending' 条目
// （按 severity_level 降序、window_start 升序、id 升序）。
// 重试时间门控由应用层调度循环控制，本层不过滤。
func (s *AlertStore) ListPendingDispatch(ctx context.Context) ([]alert.Dispatch, error) {
	rows, err := s.db.db.QueryContext(ctx, dispatchListSQL, alert.DispatchPending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []alert.Dispatch
	for rows.Next() {
		d, ok := scanDispatch(rows)
		if !ok {
			return nil, rows.Err()
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// UpdateDispatch 覆盖写 dispatch；未命中返回 ErrNotFound。
func (s *AlertStore) UpdateDispatch(ctx context.Context, d alert.Dispatch) error {
	res, err := s.db.db.ExecContext(ctx, dispatchUpdateSQL,
		d.ID, d.SourceFingerprint, d.WindowStart, d.Status, nullableText(d.ConclusionID), d.SeverityLevel, nullableTime(d.DeliveredAt), d.RetryCount)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return alert.ErrNotFound
	}
	return nil
}

// ScheduleRetry 记录某 dispatch 的重试计数自增并把状态复位为 pending；
// 未命中返回 ErrNotFound。退避时间由应用层调度循环控制，不在 SQL 层做时间门控。
func (s *AlertStore) ScheduleRetry(ctx context.Context, id string, nextRetry time.Time) error {
	res, err := s.db.db.ExecContext(ctx, retrySQL, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return alert.ErrNotFound
	}
	return nil
}

// CommitEnrichment 在单事务内原子写 enrichment + dispatch；
// dispatch 幂等键冲突（INSERT ... DO NOTHING 影响 0 行）时回滚并返回 alert.ErrConflict。
func (s *AlertStore) CommitEnrichment(ctx context.Context, fingerprint string, e alert.Enrichment, d alert.Dispatch) error {
	tx, err := s.db.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚为 no-op。

	enrichmentID := e.ID
	if enrichmentID == "" {
		var err error
		enrichmentID, err = newID()
		if err != nil {
			return err
		}
	}
	conclusion, err := marshalJSON(e.Conclusion)
	if err != nil {
		return err
	}
	provenance, err := marshalJSON(e.Provenance)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, enrichmentInsertSQL, enrichmentID, e.SourceFingerprint, conclusion, provenance, e.DegradedLevel, e.CreatedAt); err != nil {
		return err
	}

	dispatchID := d.ID
	if dispatchID == "" {
		var err error
		dispatchID, err = newID()
		if err != nil {
			return err
		}
	}
	// 幂等键 (source_fingerprint, window_start) 冲突时 DO NOTHING，RowsAffected == 0。
	res, err := tx.ExecContext(ctx, dispatchInsertSQL,
		dispatchID, d.SourceFingerprint, d.WindowStart, d.Status, nullableText(d.ConclusionID), d.SeverityLevel, nullableTime(d.DeliveredAt), d.RetryCount)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return alert.ErrConflict // defer Rollback 生效，enrichment 插入一并撤销。
	}

	return tx.Commit()
}

// RecordFeedback 追加一条 👍/👎 埋点事件。
func (s *AlertStore) RecordFeedback(ctx context.Context, f alert.Feedback) error {
	id, err := newID()
	if err != nil {
		return err
	}
	_, err = s.db.db.ExecContext(ctx, feedbackInsertSQL, id, f.SourceFingerprint, f.Useful, f.At)
	return err
}

// ListFeedback 返回全部埋点事件（按发生时间升序）。
func (s *AlertStore) ListFeedback(ctx context.Context) []alert.Feedback {
	rows, err := s.db.db.QueryContext(ctx, feedbackListSQL)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []alert.Feedback
	for rows.Next() {
		var f alert.Feedback
		if err := rows.Scan(&f.SourceFingerprint, &f.Useful, &f.At); err != nil {
			return nil
		}
		out = append(out, f)
	}
	return out
}

// ListFiringUnenriched 返回 status='firing' 且尚无富化结论的告警
// （按 first_seen_at 升序）。
func (s *AlertStore) ListFiringUnenriched(ctx context.Context) ([]alert.Alert, error) {
	rows, err := s.db.db.QueryContext(ctx, firingUnenrichedSQL, alert.StatusFiring)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []alert.Alert
	for rows.Next() {
		var (
			a       alert.Alert
			service sql.NullString
			labels  []byte
		)
		if err := rows.Scan(&a.SourceFingerprint, &a.SourceSystem, &a.Status, &a.Severity, &service, &labels, &a.FirstSeenAt, &a.LastChangeAt); err != nil {
			return nil, err
		}
		if service.Valid {
			a.ServiceID = &service.String
		}
		if err := unmarshalJSON(labels, &a.Labels); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// scanDispatch 扫描单行 dispatch（用于 QueryRow 与 Query 迭代）。
func scanDispatch(sc rowScanner) (alert.Dispatch, bool) {
	var (
		d           alert.Dispatch
		conclusion  sql.NullString
		deliveredAt sql.NullTime
	)
	if err := sc.Scan(&d.ID, &d.SourceFingerprint, &d.WindowStart, &d.Status, &conclusion, &d.SeverityLevel, &deliveredAt, &d.RetryCount); err != nil {
		return alert.Dispatch{}, false
	}
	if conclusion.Valid {
		d.ConclusionID = &conclusion.String
	}
	if deliveredAt.Valid {
		v := deliveredAt.Time
		d.DeliveredAt = &v
	}
	return d, true
}

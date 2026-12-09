package pgstore

import (
	"context"
	"database/sql"
	"time"

	"aiops/internal/collector"
)

// CollectorStore 是 collector.Store 的 PostgreSQL 实现。
type CollectorStore struct {
	db *DB
}

var _ collector.Store = (*CollectorStore)(nil)

// NewCollectorStore 构造 CollectorStore。
func NewCollectorStore(db *sql.DB) *CollectorStore { return &CollectorStore{db: NewDB(db)} }

const (
	normalizedInsertSQL = `INSERT INTO normalized_record (id, dedup_key, source_type, asset_id, schema, data, source_time, collected_at, fingerprint) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (dedup_key) DO NOTHING`

	// UpdateFreshness 复用 health_state 表（0002_phase2.sql），
	// dependency 列存 sourceType，last_successful_collect 取 max（GREATEST）。
	freshnessUpsertSQL = `INSERT INTO health_state (dependency, health_state, last_successful_collect) VALUES ($1, $2, $3) ON CONFLICT (dependency) DO UPDATE SET last_successful_collect = GREATEST(health_state.last_successful_collect, EXCLUDED.last_successful_collect)`
)

// Ingest 幂等去重落库。stored=true 表示首次写入（RowsAffected==1），
// false 表示命中去重键（ON CONFLICT DO NOTHING 影响 0 行）。
func (s *CollectorStore) Ingest(ctx context.Context, rec collector.NormalizedRecord) (bool, error) {
	id, err := newID()
	if err != nil {
		return false, err
	}
	schema, err := marshalJSON(rec.Schema)
	if err != nil {
		return false, err
	}
	data, err := marshalJSON(rec.Data)
	if err != nil {
		return false, err
	}
	res, err := s.db.db.ExecContext(ctx, normalizedInsertSQL,
		id, dedupKey(rec), rec.SourceType, rec.AssetID, schema, data, rec.SourceTime, rec.CollectedAt, nullableString(rec.Fingerprint))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

// UpdateFreshness 记录 sourceType 的 last-successful-collect 时刻（取 max）。
func (s *CollectorStore) UpdateFreshness(ctx context.Context, sourceType string, t time.Time) error {
	_, err := s.db.db.ExecContext(ctx, freshnessUpsertSQL, sourceType, "healthy", t)
	return err
}

// dedupKey 与 collector.MemoryStore 的去重键口径一致：
// log/metric/trace 按 (fingerprint, asset_id)，其余源按 asset_id。
func dedupKey(rec collector.NormalizedRecord) string {
	switch rec.SourceType {
	case collector.SourceLog, collector.SourceMetric, collector.SourceTrace:
		return rec.Fingerprint + "\x00" + rec.AssetID
	default:
		return rec.AssetID
	}
}

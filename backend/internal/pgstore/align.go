package pgstore

import (
	"context"
	"database/sql"
	"time"

	"aiops/internal/align"
)

// AlignStore 是 align.Store 的 PostgreSQL 实现。
//
// 注意：align.Store 契约含四张逻辑集合，但 migrations/0001_init.sql 只定义了
// service / service_alias / service_align 三张表。待确认候选（service_align_pending）
// 与漂移观测集（service_observed）在既有迁移中无对应表，本实现按约定命名落 SQL，
// 需配套迁移补建（见下方 DDL 注释），否则运行时这两组方法会报错。
type AlignStore struct {
	db *DB
}

var _ align.Store = (*AlignStore)(nil)

// NewAlignStore 构造 AlignStore。
func NewAlignStore(db *sql.DB) *AlignStore { return &AlignStore{db: NewDB(db)} }

const (
	serviceInsertSQL = `INSERT INTO service (id, name, cluster, namespace, tenant, owner, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (cluster, namespace, tenant, name) DO NOTHING`
	serviceGetSQL    = `SELECT id, name, cluster, namespace, tenant, owner, created_at, updated_at FROM service WHERE id = $1`
	serviceByKeySQL  = `SELECT id, name, cluster, namespace, tenant, owner, created_at, updated_at FROM service WHERE cluster = $1 AND namespace = $2 AND tenant = $3 AND name = $4`

	aliasUpsertSQL = `INSERT INTO service_alias (id, service_id, source, external_id, external_meta) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (source, external_id) DO UPDATE SET service_id = EXCLUDED.service_id, external_meta = EXCLUDED.external_meta`
	aliasGetSQL    = `SELECT id, service_id, source, external_id, external_meta FROM service_alias WHERE source = $1 AND external_id = $2`
	aliasListSQL   = `SELECT id, service_id, source, external_id, external_meta FROM service_alias ORDER BY source ASC, external_id ASC`

	alignInsertSQL = `INSERT INTO service_align (id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
	alignCloseSQL  = `UPDATE service_align SET valid_to = $3 WHERE source = $1 AND external_id = $2 AND valid_to IS NULL`
	alignLatestSQL = `SELECT id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence FROM service_align WHERE source = $1 AND external_id = $2 ORDER BY valid_from DESC LIMIT 1`
	alignListSQL   = `SELECT id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence FROM service_align ORDER BY valid_from ASC`

	// 待确认候选与漂移观测集：需配套迁移建表。
	// CREATE TABLE service_align_pending (id text PRIMARY KEY, service_id text NOT NULL,
	//   source text NOT NULL, external_id text NOT NULL, confidence numeric(3,2) NOT NULL,
	//   match_rule text NOT NULL, valid_from timestamptz NOT NULL, valid_to timestamptz,
	//   aligned_at timestamptz NOT NULL, evidence jsonb);
	// CREATE TABLE service_observed (source text NOT NULL, external_id text NOT NULL,
	//   PRIMARY KEY (source, external_id));
	pendingInsertSQL = `INSERT INTO service_align_pending (id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
	pendingGetSQL    = `SELECT id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence FROM service_align_pending WHERE id = $1`
	pendingListSQL   = `SELECT id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence FROM service_align_pending ORDER BY id ASC`
	pendingDeleteSQL = `DELETE FROM service_align_pending WHERE id = $1`

	observedInsertSQL = `INSERT INTO service_observed (source, external_id) VALUES ($1, $2) ON CONFLICT (source, external_id) DO NOTHING`
	observedGetSQL    = `SELECT 1 FROM service_observed WHERE source = $1 AND external_id = $2`
)

const alignColumns = `id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence`

// CreateService 幂等写入 service；(cluster,namespace,tenant,name) 冲突时忽略并回读既有记录。
func (s *AlignStore) CreateService(ctx context.Context, sr align.ServiceRecord) (align.ServiceRecord, error) {
	id := sr.ID
	if id == "" {
		var err error
		id, err = newID()
		if err != nil {
			return align.ServiceRecord{}, err
		}
	}
	sr.ID = id
	if _, err := s.db.db.ExecContext(ctx, serviceInsertSQL,
		id, sr.Name, sr.Cluster, sr.Namespace, sr.Tenant, nullableString(sr.Owner), sr.CreatedAt, sr.UpdatedAt); err != nil {
		return align.ServiceRecord{}, err
	}
	// 冲突（DO NOTHING 命中唯一键）时按自然键回读既有记录（含其真实 ID），
	// 与 MemoryStore 返回既有记录语义一致；绝不可返回本次生成的幽灵 ID。
	got, ok := s.getServiceByKey(ctx, sr.Cluster, sr.Namespace, sr.Tenant, sr.Name)
	if ok {
		return got, nil
	}
	return sr, nil
}

// getServiceByKey 按自然键 (cluster,namespace,tenant,name) 读取 service。
func (s *AlignStore) getServiceByKey(ctx context.Context, cluster, namespace, tenant, name string) (align.ServiceRecord, bool) {
	row := s.db.db.QueryRowContext(ctx, serviceByKeySQL, cluster, namespace, tenant, name)
	var (
		sr  align.ServiceRecord
		own sql.NullString
	)
	if err := row.Scan(&sr.ID, &sr.Name, &sr.Cluster, &sr.Namespace, &sr.Tenant, &own, &sr.CreatedAt, &sr.UpdatedAt); err != nil {
		return align.ServiceRecord{}, false
	}
	sr.Owner = own.String
	return sr, true
}

// GetService 按 ID 读取 service；未命中返回 (ServiceRecord{}, false)。
func (s *AlignStore) GetService(ctx context.Context, id string) (align.ServiceRecord, bool) {
	row := s.db.db.QueryRowContext(ctx, serviceGetSQL, id)
	var (
		sr    align.ServiceRecord
		owner sql.NullString
	)
	if err := row.Scan(&sr.ID, &sr.Name, &sr.Cluster, &sr.Namespace, &sr.Tenant, &owner, &sr.CreatedAt, &sr.UpdatedAt); err != nil {
		return align.ServiceRecord{}, false
	}
	sr.Owner = owner.String
	return sr, true
}

// UpsertAlias 同 (source,external_id) 旧别名更新指向，否则新建。
func (s *AlignStore) UpsertAlias(ctx context.Context, a align.ServiceAlias) (align.ServiceAlias, error) {
	id := a.ID
	if id == "" {
		var err error
		id, err = newID()
		if err != nil {
			return align.ServiceAlias{}, err
		}
	}
	a.ID = id
	meta, err := marshalJSON(a.ExternalMeta)
	if err != nil {
		return align.ServiceAlias{}, err
	}
	if _, err := s.db.db.ExecContext(ctx, aliasUpsertSQL,
		id, a.ServiceID, a.Source, a.ExternalID, meta); err != nil {
		return align.ServiceAlias{}, err
	}
	return a, nil
}

// GetAlias 按 (source,external_id) 读取别名；未命中返回 (ServiceAlias{}, false)。
func (s *AlignStore) GetAlias(ctx context.Context, source, externalID string) (align.ServiceAlias, bool) {
	row := s.db.db.QueryRowContext(ctx, aliasGetSQL, source, externalID)
	var (
		a    align.ServiceAlias
		meta []byte
	)
	if err := row.Scan(&a.ID, &a.ServiceID, &a.Source, &a.ExternalID, &meta); err != nil {
		return align.ServiceAlias{}, false
	}
	if err := unmarshalJSON(meta, &a.ExternalMeta); err != nil {
		return align.ServiceAlias{}, false
	}
	return a, true
}

// ListAliases 返回全部别名（按 source、external_id 排序保证确定性）。
func (s *AlignStore) ListAliases(ctx context.Context) []align.ServiceAlias {
	rows, err := s.db.db.QueryContext(ctx, aliasListSQL)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []align.ServiceAlias
	for rows.Next() {
		var (
			a    align.ServiceAlias
			meta []byte
		)
		if err := rows.Scan(&a.ID, &a.ServiceID, &a.Source, &a.ExternalID, &meta); err != nil {
			return nil
		}
		if err := unmarshalJSON(meta, &a.ExternalMeta); err != nil {
			return nil
		}
		out = append(out, a)
	}
	return out
}

// AddAlignment 追加一条对齐边并分配 ID。
func (s *AlignStore) AddAlignment(ctx context.Context, a align.Alignment) (align.Alignment, error) {
	id := a.ID
	if id == "" {
		var err error
		id, err = newID()
		if err != nil {
			return align.Alignment{}, err
		}
	}
	a.ID = id
	evidence, err := marshalJSON(a.Evidence)
	if err != nil {
		return align.Alignment{}, err
	}
	if _, err := s.db.db.ExecContext(ctx, alignInsertSQL,
		id, a.ServiceID, a.Source, a.ExternalID, a.Confidence, a.MatchRule, a.ValidFrom, nullableTime(a.ValidTo), a.AlignedAt, evidence); err != nil {
		return align.Alignment{}, err
	}
	return a, nil
}

// CloseAlignment 把 (source,external_id) 当前开放的边（valid_to IS NULL）封口。
func (s *AlignStore) CloseAlignment(ctx context.Context, source, externalID string, at time.Time) error {
	_, err := s.db.db.ExecContext(ctx, alignCloseSQL, source, externalID, at)
	return err
}

// LatestAlignment 返回 (source,external_id) 最新（valid_from 最大）的对齐边。
func (s *AlignStore) LatestAlignment(ctx context.Context, source, externalID string) (align.Alignment, bool) {
	row := s.db.db.QueryRowContext(ctx, alignLatestSQL, source, externalID)
	return scanAlignment(row)
}

// ListAlignments 返回全部已提交对齐边（按 valid_from 升序）。
func (s *AlignStore) ListAlignments(ctx context.Context) []align.Alignment {
	rows, err := s.db.db.QueryContext(ctx, alignListSQL)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []align.Alignment
	for rows.Next() {
		a, ok := scanAlignmentRows(rows)
		if !ok {
			return nil
		}
		out = append(out, a)
	}
	return out
}

// AddPending 入队一条待确认候选并分配 ID。
func (s *AlignStore) AddPending(ctx context.Context, a align.Alignment) (align.Alignment, error) {
	id := a.ID
	if id == "" {
		var err error
		id, err = newID()
		if err != nil {
			return align.Alignment{}, err
		}
	}
	a.ID = id
	evidence, err := marshalJSON(a.Evidence)
	if err != nil {
		return align.Alignment{}, err
	}
	if _, err := s.db.db.ExecContext(ctx, pendingInsertSQL,
		id, a.ServiceID, a.Source, a.ExternalID, a.Confidence, a.MatchRule, a.ValidFrom, nullableTime(a.ValidTo), a.AlignedAt, evidence); err != nil {
		return align.Alignment{}, err
	}
	return a, nil
}

// GetPending 按 ID 读取待确认候选；未命中返回 (Alignment{}, false)。
func (s *AlignStore) GetPending(ctx context.Context, id string) (align.Alignment, bool) {
	row := s.db.db.QueryRowContext(ctx, pendingGetSQL, id)
	return scanAlignment(row)
}

// ListPending 返回全部待确认候选（按 ID 排序保证确定性）。
func (s *AlignStore) ListPending(ctx context.Context) []align.Alignment {
	rows, err := s.db.db.QueryContext(ctx, pendingListSQL)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []align.Alignment
	for rows.Next() {
		a, ok := scanAlignmentRows(rows)
		if !ok {
			return nil
		}
		out = append(out, a)
	}
	return out
}

// RemovePending 出队一条待确认候选（不存在则为 no-op）。
func (s *AlignStore) RemovePending(ctx context.Context, id string) error {
	_, err := s.db.db.ExecContext(ctx, pendingDeleteSQL, id)
	return err
}

// MarkObserved 记录某外部身份在当前观测中被看到。
func (s *AlignStore) MarkObserved(ctx context.Context, source, externalID string) error {
	_, err := s.db.db.ExecContext(ctx, observedInsertSQL, source, externalID)
	return err
}

// IsObserved 判断某外部身份是否在观测集内。
func (s *AlignStore) IsObserved(ctx context.Context, source, externalID string) bool {
	var one int
	err := s.db.db.QueryRowContext(ctx, observedGetSQL, source, externalID).Scan(&one)
	return err == nil
}

// rowScanner 抽象 *sql.Row 与 *sql.Rows 共同的 Scan 接口，供对齐边扫描复用。
type rowScanner interface {
	Scan(dest ...any) error
}

// scanAlignment 扫描单行对齐边（用于 QueryRow）。
func scanAlignment(sc rowScanner) (align.Alignment, bool) {
	var (
		a        align.Alignment
		validTo  sql.NullTime
		evidence []byte
	)
	if err := sc.Scan(&a.ID, &a.ServiceID, &a.Source, &a.ExternalID, &a.Confidence, &a.MatchRule, &a.ValidFrom, &validTo, &a.AlignedAt, &evidence); err != nil {
		return align.Alignment{}, false
	}
	if validTo.Valid {
		v := validTo.Time
		a.ValidTo = &v
	}
	if err := unmarshalJSON(evidence, &a.Evidence); err != nil {
		return align.Alignment{}, false
	}
	return a, true
}

// scanAlignmentRows 扫描单行对齐边（用于 Query 迭代，包装 scanAlignment）。
func scanAlignmentRows(rows *sql.Rows) (align.Alignment, bool) {
	return scanAlignment(rows)
}

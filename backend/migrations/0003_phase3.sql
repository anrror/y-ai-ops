-- 0003_phase3.sql — AI 智能运维平台三期补表
-- 补齐 pgstore 全量持久化所需的 3 张表：实体对齐的待确认候选、漂移观测集、
-- 告警反馈埋点。此前 MemoryStore 内存实现无需这些表；pgstore 落地需它们。

-- ============ 7.1 实体对齐：待确认候选（对齐看板） ============
CREATE TABLE IF NOT EXISTS service_align_pending (
    id           text PRIMARY KEY,
    service_id   text NOT NULL,
    source       text NOT NULL CHECK (source IN ('k8s_deployment','k8s_service','nacos','consul','git_repo','configmap','alert_label')),
    external_id  text NOT NULL,
    confidence   numeric(3,2) NOT NULL CHECK (confidence >= 0.00 AND confidence <= 1.00),
    match_rule   text NOT NULL CHECK (match_rule IN ('explicit','naming','heuristic')),
    valid_from   timestamptz NOT NULL,
    valid_to     timestamptz,
    aligned_at   timestamptz NOT NULL DEFAULT now(),
    evidence     jsonb
);

-- ============ 7.1 实体对齐：漂移观测集 ============
CREATE TABLE IF NOT EXISTS service_observed (
    source      text NOT NULL,
    external_id text NOT NULL,
    PRIMARY KEY (source, external_id)
);

-- ============ 7.2 告警富化：反馈埋点（👍👎，不回写知识库） ============
CREATE TABLE IF NOT EXISTS alert_feedback (
    id                 text PRIMARY KEY,
    source_fingerprint text NOT NULL,
    useful             boolean NOT NULL,
    "at"               timestamptz NOT NULL
);

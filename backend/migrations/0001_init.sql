-- 0001_init.sql — AI 智能运维平台 MVP 一期初始表结构
-- 对应方案第七篇（7.1 实体对齐 / 7.2 告警富化 / 7.3 身份授权）与第八篇（8.2 IM 异步）。
-- PostgreSQL；枚举以 CHECK 约束表达，值集合与方案一致。
--
-- 主键统一为 text：由应用层生成字符串 ID（如 svc-1 / enr-1 / dsp-1），
-- 与一期 Go 实现（各模块 MemoryStore 生成的字符串 ID）严格对齐。
-- 二期 pgstore 持久化直接复用这些表，无需 uuid 转换。

-- ============ 7.1 实体对齐 ============

CREATE TABLE IF NOT EXISTS service (
    id         text PRIMARY KEY,
    name       text NOT NULL,
    cluster    text NOT NULL,
    namespace  text NOT NULL,
    tenant     text NOT NULL DEFAULT 'default',
    owner      text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_service UNIQUE (cluster, namespace, tenant, name)
);

CREATE TABLE IF NOT EXISTS service_alias (
    id            text PRIMARY KEY,
    service_id    text NOT NULL REFERENCES service(id),
    source        text NOT NULL CHECK (source IN ('k8s_deployment','k8s_service','nacos','consul','git_repo','configmap','alert_label')),
    external_id   text NOT NULL,
    external_meta jsonb,
    CONSTRAINT uq_service_alias UNIQUE (source, external_id)
);

CREATE TABLE IF NOT EXISTS service_align (
    id          text PRIMARY KEY,
    service_id  text NOT NULL REFERENCES service(id),
    source      text NOT NULL CHECK (source IN ('k8s_deployment','k8s_service','nacos','consul','git_repo','configmap','alert_label')),
    external_id text NOT NULL,
    confidence  numeric(3,2) NOT NULL CHECK (confidence >= 0.00 AND confidence <= 1.00),
    match_rule  text NOT NULL CHECK (match_rule IN ('explicit','naming','heuristic')),
    valid_from  timestamptz NOT NULL,
    valid_to    timestamptz,                          -- NULL = 当前有效
    aligned_at  timestamptz NOT NULL DEFAULT now(),
    evidence    jsonb
);

-- ============ 7.2 告警富化 ============

CREATE TABLE IF NOT EXISTS alert (
    source_fingerprint text PRIMARY KEY,               -- 上游 Alertmanager fingerprint（唯一告警身份）
    source_system      text,
    status             text NOT NULL CHECK (status IN ('firing','resolved')),
    severity           text,
    service_id         text REFERENCES service(id),    -- 未对齐为 NULL，不参与跨域
    labels             jsonb,
    first_seen_at      timestamptz NOT NULL DEFAULT now(),
    last_change_at     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS alert_enrichment (
    id                text PRIMARY KEY,
    source_fingerprint text NOT NULL,
    conclusion        jsonb,                           -- 根因 + 置信度 + 证据清单 + 反证
    provenance        jsonb,                           -- PromQL 原文 + 脱敏快照 + 数据窗口 + freshness
    degraded_level    text NOT NULL CHECK (degraded_level IN ('normal','partial','severe')),
    created_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS alert_dispatch (
    id                text PRIMARY KEY,
    source_fingerprint text NOT NULL,
    window_start      timestamptz NOT NULL,            -- 对齐到固定时间桶（整点分钟）
    status            text NOT NULL CHECK (status IN ('pending','sent','failed','suppressed')),
    conclusion_id     text REFERENCES alert_enrichment(id),
    severity_level    int NOT NULL DEFAULT 0,
    delivered_at      timestamptz,
    retry_count       int NOT NULL DEFAULT 0,
    CONSTRAINT uq_alert_dispatch UNIQUE (source_fingerprint, window_start)
);

-- ============ 7.3 身份与授权 ============

CREATE TABLE IF NOT EXISTS identity (
    id            text PRIMARY KEY,
    enterprise_id text NOT NULL                      -- 统一企业账号（工号/邮箱）
);

CREATE TABLE IF NOT EXISTS im_binding (
    id          text PRIMARY KEY,
    im_platform text NOT NULL CHECK (im_platform IN ('wecom','dingtalk','qq')),
    im_userid   text NOT NULL,
    identity_id text NOT NULL REFERENCES identity(id),
    CONSTRAINT uq_im_binding UNIQUE (im_platform, im_userid)
);

CREATE TABLE IF NOT EXISTS role_binding (
    id          text PRIMARY KEY,
    identity_id text NOT NULL REFERENCES identity(id),
    role        text NOT NULL CHECK (role IN ('readonly_ops','data_analyst','admin'))
);

CREATE TABLE IF NOT EXISTS data_catalog_acl (
    id         text PRIMARY KEY,
    role       text NOT NULL CHECK (role IN ('readonly_ops','data_analyst','admin')),
    scope_type text NOT NULL CHECK (scope_type IN ('namespace','service','data_asset')),
    scope_ref  text NOT NULL,
    CONSTRAINT uq_data_catalog_acl UNIQUE (role, scope_type, scope_ref)
);

-- ============ 8.2 IM 异步任务 ============

CREATE TABLE IF NOT EXISTS session (
    id             text PRIMARY KEY,
    channel        text NOT NULL CHECK (channel IN ('wecom_dm','wecom_group','dingtalk_stream','qq')),
    channel_ref    text NOT NULL,                     -- chatid / userid / 群号
    identity_id    text REFERENCES identity(id),
    status         text NOT NULL CHECK (status IN ('active','expired')),
    context        jsonb,
    created_at     timestamptz NOT NULL DEFAULT now(),
    last_active_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS task (
    id          text PRIMARY KEY,
    session_id  text NOT NULL REFERENCES session(id),
    intent      text NOT NULL CHECK (intent IN ('query_metric','query_log','query_event','query_status','design_qa')),
    status      text NOT NULL CHECK (status IN ('pending','running','done','failed','rejected')),
    input       jsonb,
    result      jsonb,
    error_reason text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    started_at  timestamptz,
    finished_at timestamptz
);

-- ============ 审计 ============

CREATE TABLE IF NOT EXISTS audit_event (
    id         text PRIMARY KEY,
    who        text NOT NULL,                         -- identity / anonymous@group:{chatid}
    "when"     timestamptz NOT NULL DEFAULT now(),    -- 保留字需引号
    what       text NOT NULL,
    target     text,
    source     text,
    result     text,
    exposed_to jsonb                                   -- 实际可见成员集合
);

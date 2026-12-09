-- 0002_phase2.sql — AI 智能运维平台二期补表
-- 对应方案：8.1 采集归一化（normalized_record）、8.3 降级状态机（health_state）、
-- 缺陷 8 配置裁决器（config_entry 只追加 + effective_config 生效态）。
-- 主键统一 text（与一期字符串 ID 对齐）。

-- ============ 8.1 采集归一化 ============
-- dedup_key 由应用层计算（collector 去重键：log/metric/trace 按 fingerprint+asset_id，
-- 其余按 asset_id），UNIQUE 保证幂等去重在持久层可跨重启生效。
CREATE TABLE IF NOT EXISTS normalized_record (
    id           text PRIMARY KEY,
    dedup_key    text NOT NULL UNIQUE,
    source_type  text NOT NULL,
    asset_id     text NOT NULL,
    schema       jsonb,
    data         jsonb,                                -- 已脱敏的数据
    source_time  timestamptz,
    collected_at timestamptz NOT NULL DEFAULT now(),
    fingerprint  text
);

-- ============ 8.3 降级状态机 ============
CREATE TABLE IF NOT EXISTS health_state (
    dependency                text PRIMARY KEY,
    health_state              text NOT NULL CHECK (health_state IN ('healthy','degraded','down')),
    last_successful_collect   timestamptz
);

-- ============ 7.3 角色绑定唯一约束修正 ============
-- 一期 role_binding 缺 identity_id 唯一约束（单身份单角色语义），pgstore 用
-- DELETE+INSERT 覆盖实现；补唯一约束后可用单语句原子 upsert。
ALTER TABLE role_binding ADD CONSTRAINT uq_role_binding_identity UNIQUE (identity_id);

-- ============ 缺陷 8 配置裁决器 ============
-- config_entry 只追加（append-only），记录每次采集到的源端配置值，可回看可审计。
CREATE TABLE IF NOT EXISTS config_entry (
    id            text PRIMARY KEY,
    source        text NOT NULL CHECK (source IN ('nacos','consul','configmap')),
    service       text NOT NULL,
    key           text NOT NULL,
    source_value  jsonb,                               -- 源端值（原始）
    collected_at  timestamptz NOT NULL DEFAULT now(),
    version       bigint NOT NULL
);

-- effective_config 裁决后的生效态，(service, key) 唯一，version 做乐观并发 CAS。
CREATE TABLE IF NOT EXISTS effective_config (
    service    text NOT NULL,
    key        text NOT NULL,
    value      jsonb,                                  -- 生效值（裁决后）
    source     text NOT NULL CHECK (source IN ('nacos','consul','configmap')),
    version    bigint NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (service, key)
);

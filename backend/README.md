# AI 智能运维平台 — 后端

Go 1.21 工程：九个核心模块 + 数据源/连接器/LLM/Vault/IM/持久化/Dashboard API
等子系统的真实实现。全仓 TDD，335 个测试用例，30 个代码包（含 6 个 proto 生成物）。

## 目录结构

```
backend/
├── go.mod                       module aiops, go 1.21
├── cmd/server/
│   ├── main.go                  入口：wire 式装配 gRPC + HTTP + 全部依赖注入
│   ├── main_test.go             进程级 smoke（gRPC bufconn + HTTP healthz）
│   ├── adapter.go               跨包适配器（align/health/mask/audit/imsender → alert）
│   └── adapter_test.go
├── api/proto/                   契约（.proto + 生成的 .pb.go / _grpc.pb.go）
│   ├── align/ alert/ auth/ collector/ session/ health/
├── internal/
│   ├── align/                   实体对齐：三层流水线 + blocking 键 + 漂移对账
│   ├── alert/                   告警富化：规则前置 + outbox 幂等 + 令牌桶 + P0-P3
│   ├── auth/                    身份授权：三级映射 + 谓词注入 + 群聊最低权限
│   ├── collector/               采集归一化 + 错误指纹(Sentry) + drain3 模板
│   ├── session/                 IM 异步任务：session/task + TTL + 状态机
│   ├── health/                  降级状态机：health_state/degraded_level + 迟滞
│   ├── mask/                    脱敏：内置正则 + fail-safe
│   ├── audit/                   审计：who/when/what/target + fail-closed
│   ├── config/                  平台配置（env 加载 + Redacted 脱敏）
│   ├── llm/                     OpenAI 兼容 LLM 客户端（多供应商路由 + 降级）
│   ├── vault/                   Vault KV v2 只读客户端（fail-closed）
│   ├── credential/              Credential Broker（vault:// 引用解析 + fail-closed）
│   ├── im/                      企微/钉钉/QQ 签名加解密算法（官方向量验证）
│   ├── imsender/                三平台 IM 投递器（webhook）
│   ├── mockim/                  mock IM 适配器（模拟接入，真实 IM 替换点）
│   ├── arbiter/                 配置裁决器（Nacos/Consul/ConfigMap 三源 + CAS）
│   ├── connector/               连接器（K8s/ConfigMap/Nacos/Consul/Git，统一契约）
│   ├── datasource/              数据源抽象（MySQL/PG/Redis/K8s + Manager 动态管理）
│   ├── dbclient/                DB 只读查询客户端
│   ├── redisclient/             Redis RESP 客户端（只读命令白名单硬阻断写）
│   ├── dsquery/                 数据源查询执行器（query_status → Registry.Status）
│   ├── orchestrator/            对齐编排循环（connector Discover → align）
│   ├── queryexec/               查询执行器（intent → blessed SQL 模板 → Task.Result）
│   ├── grpcapi/                 gRPC 服务层（6 proto service 适配 + 错误映射）
│   ├── httphandler/             HTTP 入站（healthz/readyz + 告警 webhook + IM 回调）
│   ├── adminapi/                Web Dashboard 管理 API（REST /api/v1）
│   └── pgstore/                 PostgreSQL 持久化（sqlmock 单测）
├── migrations/
│   ├── 0001_init.sql            一期表结构（text 主键）
│   ├── 0002_phase2.sql          补 normalized_record/health_state/config_entry/
│   │                            effective_config + role_binding 唯一约束
│   └── 0003_phase3.sql          补 service_align_pending/service_observed/alert_feedback
└── .github/workflows/ci.yml     build + vet + test（go module 缓存）
```

## 构建

```bash
cd backend
go build ./...   # 编译验证
go vet ./...     # 静态检查
go test ./...    # 335 个测试用例
```

> Windows 本机注意：若报 `version "go1.24.x" does not match go tool version
> "go1.21.13"`，请先执行 `$env:GOROOT='D:\Program Files\go1.21'` 再跑 go。

## 依赖（已锁定 go1.21 兼容版本）

| 依赖 | 版本 | 用途 |
|---|---|---|
| google.golang.org/grpc | v1.66.0 | gRPC 服务层 |
| google.golang.org/protobuf | v1.35.1 | proto 生成物 |
| github.com/jackc/pgx/v5 | v5.6.0 | PostgreSQL driver（main 层注册） |
| github.com/DATA-DOG/go-sqlmock | v1.5.2 | pgstore 单测 |

## 运行

```bash
# 默认 MemoryStore，gRPC :9090 + HTTP :8080
go run ./cmd/server

# 可选注入（未配置则降级）
AIOPS_LLM_ENDPOINT=https://api.deepseek.com/v1 AIOPS_LLM_API_KEY=sk-xxx \
AIOPS_WECOM_WEBHOOK=https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=xxx \
go run ./cmd/server
```

## 契约要点

- 核心模块契约用纯 Go interface 定义，`.proto` 生成物承载 gRPC 传输契约。
- Store 接口统一：写方法返回 error（SQL 失败可感知，安全底线），读方法加 ctx。
- 幂等键：`alert_dispatch UNIQUE(source_fingerprint, window_start)`、
  `service_alias UNIQUE(source, external_id)`。
- 降级级别：`degraded_level = normal | partial | severe`。

## 二期诚实边界（未擅自实现，独立立项）

以下重型工程在方案 6.2 属二期/三期，但超出本轮交付范围，已点名声明为
独立立项边界，不在本仓库实现：

- **AST 图谱 + 语义检索**（代码级设计问答 R-03/R-09 的完整形态）。
- **语义 RAG**（向量 embedding + 混合检索 + rerank）。
- **语义层报表**（需求 10：NL2SQL 语义层 + 报表模板）。
- **trace / eBPF 采集**（方案 2.2 的 trace 后端）。
- **多专家 Agent / 多集群 / 多租户**（方案 3.5 扩展路径）。
- **真实 IM 接入**（当前用 mockim 模拟，接入时替换适配器）。
- **数据源凭据持久化**（当前内存态，生产需落加密存储 + 只读账号）。

## 本地可验 vs 目标环境后置

| 子系统 | 本地验证方式 | 目标环境后置项 |
|---|---|---|
| 核心模块 + gRPC + HTTP | build/vet/test + bufconn + httptest | — |
| pgstore | sqlmock（SQL 文本 + 映射） | 真实 PG 空库跑迁移 + 启动冒烟 |
| 连接器 K8s/Nacos/Consul | httptest 仿真 | 真实集群 watch/长轮询 |
| LLM / Vault / IM 投递 | httptest + 官方向量 | 真实 API key / Vault 实例 / 机器人送达 |
| DB/Redis/Git 连接器 | 未实现（独立立项） | — |

## 组织红线遵守

本批实际版本须由**测试负责人明确验收通过**，在此之前禁止合入发布/预发布
分支、禁止触发发布/预发布构建与部署。本仓库为本地研发，不执行上述动作。

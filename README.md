# AI 智能运维平台（y-ai-ops）

以 LLM 为中介、**只读优先**的运维助手：接入 KubeSphere/K8s、配置中心、数据库、Redis、缓存与 IM 机器人，采集报错、自动分析、推送富化结论，支持人机会话查询运维信息与系统设计问题，并提供 Web 控制台做数据源录入、审计查看与告警/对齐管理。

> 定位：**不是** KubeSphere/Grafana 替代品，也不是数据库管理工具或通用代码助手；它是读多写少、以 LLM 为中介的运维助手，一切写操作默认禁止。

## 仓库结构

```
y-ai-ops/
├── backend/    Go 后端（30 包 + 6 proto + 3 migrations，335 测试）
├── web/        Vue3 Dashboard 前端（Vite + Element Plus，五模块）
└── .gitignore
```

- 后端详情见 [backend/README.md](backend/README.md)
- 前端详情见 [web/README.md](web/README.md)

> 设计文档（`AI智能运维平台-深度设计方案.md`、`docs/`）按约定**不提交**，仅存本地。

## 快速开始

### 后端

```bash
cd backend
go build ./...   # 编译
go vet ./...     # 静态检查
go test ./...    # 335 个测试用例

# 启动（MemoryStore，gRPC :9090 + HTTP :8080）
go run ./cmd/server
```

> Windows 本机：若报 `version "go1.24.x" does not match go tool version`，
> 先执行 `$env:GOROOT='D:\Program Files\go1.21'`。

### 前端

```bash
cd web
npm install
npm run dev       # http://localhost:5173（Vite 代理 /api → :8080）
```

先启动后端，再启动前端，浏览器打开 http://localhost:5173 即可看到控制台。

## 核心能力

| 能力域 | 实现 |
|---|---|
| 实体对齐 | 三层规则（显式声明/命名约定/启发式）+ blocking 键（禁跨租户/命名空间）+ 漂移对账 |
| 告警富化 | 规则前置 + LLM 分析 + outbox 幂等 + 令牌桶投递 + P0–P3 信息分级 |
| 身份授权 | IM userid → 企业身份 → 权限 三级映射 + tenant 服务端绑定 + 群聊最低权限 |
| 采集归一化 | 错误指纹（Sentry 风格）+ 日志模板（drain 风格）+ 采集端脱敏 |
| 降级状态机 | 依赖健康态 + degraded_level 联动 + 置信度强制降级 |
| 数据源接入 | MySQL / PostgreSQL / Redis / K8s 统一 Source 抽象 + 动态管理 |
| 会话查询 | IM 异步任务模型（5s ack + 异步回推）+ blessed SQL 模板执行器 |
| 配置裁决 | Nacos / Consul / ConfigMap 三源裁决 + 单写者 CAS |
| 审计与脱敏 | 最小字段审计（fail-closed）+ 双端脱敏（fail-safe） |

## 安全底线（贯穿全仓）

- **严格只读**：DB 只读账号 + Redis 命令白名单（写命令发送前硬阻断）+ K8s 只读 GET。
- **凭据不落地**：凭据走环境变量 / Credential Broker（`vault://` 引用），代码不硬编码，日志脱敏。
- **fail-closed / fail-safe**：鉴权材料缺失拒绝、脱敏规则缺失默认最高脱敏、凭据解析失败不 fallback。
- **权限分级**：tenant 服务端绑定，P2/P3 敏感数据仅私聊 + 二次确认。

## 组织红线

本批实际版本须由**测试负责人明确验收通过**，在此之前禁止合入发布/预发布分支、禁止触发发布/预发布构建与部署。

## 诚实边界（未实现，独立立项）

以下重型工程超出当前交付范围，已在方案中列为独立立项边界，不在本仓库实现：

- AST 图谱 + 语义检索 / 语义 RAG（代码级设计问答完整形态）
- 语义层报表（NL2SQL 语义层）
- trace / eBPF 采集
- 多专家 Agent / 多集群 / 多租户
- 真实 IM 接入（当前 mock 模拟，接入时替换适配器即可）
- 数据源凭据持久化（当前内存态，生产需落加密存储 + 只读账号）

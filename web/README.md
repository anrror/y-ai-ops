# AI 智能运维平台 · Web Dashboard

Vue3 + Vite + Element Plus 单页运维控制台，消费后端 REST API（`/api/v1/...`）。

## 技术栈

- Vue 3.4 / Vite 5 / Element Plus 2.7 / @element-plus/icons-vue
- 原生 `fetch` 封装（`src/api.js`），无 axios

## 目录结构

```
web/
├── index.html
├── package.json
├── vite.config.js          # /api → http://localhost:8080 代理
└── src/
    ├── main.js             # 入口，挂载 ElementPlus + 全局样式
    ├── App.vue             # 侧边栏 + header + 模块切换
    ├── api.js              # REST 客户端（统一 {ok,data}/{ok,error} 契约）
    ├── utils.js            # 时间/百分比格式化
    ├── styles/main.css     # 运维主题全局样式
    └── components/
        ├── DataSources.vue # 数据源总览 + 录入 + 删除
        ├── Audit.vue       # 审计查看
        ├── Alignments.vue  # 对齐待确认/已确认 + 确认操作
        ├── Enrichments.vue # 告警富化卡 + 反馈
        └── Sessions.vue    # 会话/任务记录
```

## 安装与运行

```bash
cd web
npm install       # 已安装：52 packages，退出码 0
npm run dev       # 开发服务器 → http://localhost:5173
npm run build     # 生产构建 → dist/，退出码 0
```

## 联调说明

- 前端默认通过 Vite 代理把 `/api` 转发到 `http://localhost:8080`（后端需先启动）。
- 启动 `npm run dev` 后访问 http://localhost:5173，五个模块进入时自动拉取数据；
  顶部「刷新」按钮重新拉取当前模块。
- 若后端未启动，各模块会以 `el-message` 提示加载失败，页面不白屏。

## 后端 API 契约

统一响应 `{"ok":true,"data":...}` 或 `{"ok":false,"error":"..."}`。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/datasources` | 数据源列表 |
| POST | `/api/v1/datasources` | 录入数据源 |
| DELETE | `/api/v1/datasources/{name}` | 删除数据源 |
| GET | `/api/v1/audit` | 审计事件 |
| GET | `/api/v1/alignments?status=pending\|confirmed` | 对齐列表（`{items,total}`） |
| POST | `/api/v1/alignments/confirm` | 确认对齐 |
| GET | `/api/v1/enrichments` | 告警富化卡 |
| POST | `/api/v1/enrichments/feedback` | 富化反馈 |
| GET | `/api/v1/sessions` | 会话列表 |
| GET | `/api/v1/tasks` | 任务列表 |

## 组件级验证说明

无需测试框架即可快速验证：`npm run dev` 后浏览器打开 http://localhost:5173，

1. **数据源**：默认模块，空状态显示 `el-empty`；点「录入数据源」弹窗，切换类型到 Kubernetes
   时字段在「DSN/地址/密码」与「kubeconfigPath/namespace」之间切换。
2. **审计**：切换菜单后表格加载，`result` 为 `allowed` 显示绿色「允许」、`denied` 显示红色「拒绝」。
3. **对齐**：「待确认/已确认」两个 tab，置信度以进度条展示；待确认行点「确认」弹确认人输入框。
4. **告警富化**：卡片列表，`degraded_level` P0-P3 按 红/橙/蓝/灰 tag 着色，👍/👎 触发反馈。
5. **会话**：「会话/任务」两个 tab，任务 `status` 按 pending/running/done/failed/rejected
   映射 灰/蓝/绿/红/橙 tag。

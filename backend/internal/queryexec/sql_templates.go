package queryexec

import "aiops/internal/session"

// defaultTemplates 返回 intent → blessed SQL 模板 的只读白名单。
// 仅参数化只读查询；design_qa 及任何未知 intent 不在白名单内（走 reject）。
func defaultTemplates() map[string]string {
	return map[string]string{
		session.IntentQueryMetric: "SELECT name, value, ts FROM metric WHERE name = $1 ORDER BY ts DESC LIMIT $2",
		session.IntentQueryLog:    "SELECT ts, level, message FROM log WHERE service = $1 ORDER BY ts DESC LIMIT $2",
		session.IntentQueryEvent:  "SELECT ts, type, reason FROM k8s_event WHERE namespace = $1 ORDER BY ts DESC LIMIT $2",
		session.IntentQueryStatus: "SELECT name, status FROM service_status WHERE service = $1",
	}
}

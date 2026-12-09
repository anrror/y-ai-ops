package httphandler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"aiops/internal/alert"
)

// amWebhook 是 Alertmanager webhook 的标准 JSON 顶层结构。
type amWebhook struct {
	Version string    `json:"version"`
	Status  string    `json:"status"`
	Alerts  []amAlert `json:"alerts"`
}

// amAlert 是单条告警（含 status / labels / annotations / fingerprint）。
type amAlert struct {
	Status      string         `json:"status"`
	Labels      map[string]any `json:"labels"`
	Annotations map[string]any `json:"annotations"`
	Fingerprint string         `json:"fingerprint"`
}

// handleAlertmanager 处理 POST /v1/alertmanager：逐条 ingest/resolve，5s 内 Ack。
func (s *Server) handleAlertmanager(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}

	var payload amWebhook
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
		return
	}

	// 5s 超时兜底，保证 Ack 语义。
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	for _, a := range payload.Alerts {
		fp := extractFingerprint(a)
		switch a.Status {
		case alert.StatusResolved:
			if _, err := s.alert.ResolveAlert(ctx, alert.ResolveReq{SourceFingerprint: fp}); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		default:
			req := alert.AlertmanagerWebhook{
				SourceFingerprint: fp,
				SourceSystem:      "alertmanager",
				Status:            a.Status,
				Severity:          stringField(a.Labels["severity"]),
				Labels:            a.Labels,
			}
			if _, err := s.alert.IngestAlert(ctx, req); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// extractFingerprint 取告警指纹：labels → annotations → fingerprint 字段 → labels JSON hash。
func extractFingerprint(a amAlert) string {
	if fp := stringField(a.Labels["fingerprint"]); fp != "" {
		return fp
	}
	if fp := stringField(a.Annotations["fingerprint"]); fp != "" {
		return fp
	}
	if a.Fingerprint != "" {
		return a.Fingerprint
	}
	b, _ := json.Marshal(a.Labels)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// stringField 把 map 值转为字符串（非字符串返回空）。
func stringField(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// Package adminapi 承载 Web Dashboard 的管理 API（REST JSON），聚合数据源/
// 审计/对齐/告警/会话能力（方案 6.2 Web 控制台）。统一响应契约：
// 成功 {"ok":true,"data":...}，失败 {"ok":false,"error":"..."}。
package adminapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"aiops/internal/alert"
	"aiops/internal/align"
	"aiops/internal/audit"
	"aiops/internal/datasource"
	"aiops/internal/session"
)

// Server 汇聚各领域服务，提供管理 API 路由。
type Server struct {
	mgr   *datasource.Manager
	audit audit.Store
	align align.Service
	alert alert.Store

	session session.Store
	tasks   session.TaskService
}

// New 构造管理 API Server。
func New(
	mgr *datasource.Manager,
	auditStore audit.Store,
	alignSvc align.Service,
	alertStore alert.Store,
	sessionStore session.Store,
	tasks session.TaskService,
) *Server {
	return &Server{
		mgr:     mgr,
		audit:   auditStore,
		align:   alignSvc,
		alert:   alertStore,
		session: sessionStore,
		tasks:   tasks,
	}
}

// writeJSON 输出 JSON 响应体。
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// writeOK 输出统一成功响应。
func writeOK(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "data": data})
}

// writeErr 输出统一失败响应。
func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"ok": false, "error": msg})
}

// Handler 返回注册好路由并套上 CORS 中间件的 mux。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/datasources", s.handleDatasources)
	mux.HandleFunc("/api/v1/datasources/", s.handleDatasourceByName)
	mux.HandleFunc("/api/v1/audit", s.handleAudit)
	mux.HandleFunc("/api/v1/alignments", s.handleAlignments)
	mux.HandleFunc("/api/v1/alignments/confirm", s.handleConfirmAlignment)
	mux.HandleFunc("/api/v1/enrichments", s.handleEnrichments)
	mux.HandleFunc("/api/v1/enrichments/feedback", s.handleFeedback)
	mux.HandleFunc("/api/v1/sessions", s.handleSessions)
	mux.HandleFunc("/api/v1/tasks", s.handleTasks)
	return cors(mux)
}

// cors 允许 localhost 前端 dev 跨域；OPTIONS 预检直接返回 204。
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,DELETE,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handleDatasources GET 列出全部源状态；POST 动态建源。
func (s *Server) handleDatasources(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeOK(w, s.mgr.Status(r.Context()))
	case http.MethodPost:
		var cfg datasource.Config
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		if strings.TrimSpace(cfg.Name) == "" {
			writeErr(w, http.StatusBadRequest, "name is required")
			return
		}
		src, err := datasource.BuildSource(cfg)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		s.mgr.Add(src)
		writeOK(w, nil)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleDatasourceByName DELETE 按名删除数据源。
func (s *Server) handleDatasourceByName(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/api/v1/datasources/")
	if !s.mgr.Remove(name) {
		writeErr(w, http.StatusNotFound, "datasource not found")
		return
	}
	writeOK(w, nil)
}

// handleAudit GET 返回全部审计事件。
func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeOK(w, s.audit.List(r.Context()))
}

// handleAlignments GET 返回对齐看板（按 status 过滤）。
func (s *Server) handleAlignments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	page, err := s.align.ListAlignment(r.Context(), align.ListAlignmentReq{
		Status:   r.URL.Query().Get("status"),
		Page:     1,
		PageSize: 100,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, page)
}

// handleConfirmAlignment POST 人工确认对齐边。
func (s *Server) handleConfirmAlignment(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		AlignmentID string `json:"alignment_id"`
		ConfirmedBy string `json:"confirmed_by"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.AlignmentID == "" {
		writeErr(w, http.StatusBadRequest, "alignment_id is required")
		return
	}
	a, err := s.align.ConfirmAlignment(r.Context(), align.ConfirmAlignmentReq{
		AlignmentID: req.AlignmentID,
		ConfirmedBy: req.ConfirmedBy,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, a)
}

// handleEnrichments GET 返回全部富化结论。
func (s *Server) handleEnrichments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeOK(w, s.alert.ListEnrichments(r.Context()))
}

// handleFeedback POST 记录一次 👍/👎 埋点。
func (s *Server) handleFeedback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		SourceFingerprint string `json:"source_fingerprint"`
		Useful            bool   `json:"useful"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.SourceFingerprint == "" {
		writeErr(w, http.StatusBadRequest, "source_fingerprint is required")
		return
	}
	if err := s.alert.RecordFeedback(r.Context(), alert.Feedback{
		SourceFingerprint: req.SourceFingerprint,
		Useful:            req.Useful,
		At:                time.Now(),
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, nil)
}

// handleSessions GET 返回全部会话。
func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeOK(w, s.session.ListSessions(r.Context()))
}

// handleTasks GET 返回全部任务。
func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeOK(w, s.session.ListTasks(r.Context()))
}

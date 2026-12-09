// Package httphandler 承载 HTTP 入站层：健康检查、告警 webhook、IM 三端回调。
package httphandler

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"aiops/internal/alert"
	"aiops/internal/auth"
	"aiops/internal/health"
	"aiops/internal/session"
)

// Pinger 抽象数据库连通性探针（由 pgstore 侧实现 PingContext）。
type Pinger interface {
	PingContext(ctx context.Context) error
}

// MessageHandler 预留 IM 消息处理回调（Wave4 由 session.TaskService 装配）。
type MessageHandler interface {
	Handle(ctx context.Context, platform, userID, content string) error
}

// Server 汇聚各领域服务，提供路由注册。
type Server struct {
	alert          alert.IngestService
	session        session.TaskService
	auth           auth.Service
	health         health.Service
	pinger         Pinger
	wecomToken     string
	dingtalkSecret string
	imMsg          MessageHandler

	// now 可注入时钟（时间戳防重放校验用），缺省 time.Now。
	now func() time.Time
}

// New 构造 HTTP 入站 Server。
func New(
	ingest alert.IngestService,
	tasks session.TaskService,
	authz auth.Service,
	healthSvc health.Service,
	pinger Pinger,
	wecomToken string,
	dingtalkSecret string,
	imMsg MessageHandler,
) *Server {
	return &Server{
		alert:          ingest,
		session:        tasks,
		auth:           authz,
		health:         healthSvc,
		pinger:         pinger,
		wecomToken:     wecomToken,
		dingtalkSecret: dingtalkSecret,
		imMsg:          imMsg,
		now:            time.Now,
	}
}

// freshTimestamp 校验时间戳在 maxSkew 内（防重放）。timestamp 单位秒。
func (s *Server) freshTimestamp(tsSec int64, maxSkew time.Duration) bool {
	nowFn := s.now
	if nowFn == nil {
		nowFn = time.Now
	}
	diff := nowFn().Unix() - tsSec
	if diff < 0 {
		diff = -diff
	}
	return diff <= int64(maxSkew/time.Second)
}

// handleHealthz 进程存活探针，不做依赖检查。
func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleReadyz 就绪探针：仅检查 DB 连通（migrations 版本检查本期简化）。
func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if s.pinger == nil {
		// 未配置 DB 探针：视为未配置，返回 200 但状态标 no-db。
		writeJSON(w, http.StatusOK, map[string]string{"status": "no-db"})
		return
	}
	if err := s.pinger.PingContext(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not-ready"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// writeJSON 输出 JSON 响应体。
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// Handler 返回注册好路由的 mux。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealthz)
	mux.HandleFunc("/readyz", s.handleReadyz)
	mux.HandleFunc("/v1/alertmanager", s.handleAlertmanager)
	mux.HandleFunc("/v1/im/wecom", s.handleWecom)
	mux.HandleFunc("/v1/im/dingtalk", s.handleDingtalk)
	mux.HandleFunc("/v1/im/qq", s.handleQQ)
	return mux
}

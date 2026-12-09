// Command server 是 AI 智能运维平台的装配入口。
//
// 二期：以 MemoryStore 装配全部核心模块（align/alert/auth/collector/
// session/health/mask/audit），启动 gRPC 服务（内部 RPC）与 HTTP 服务
// （健康检查 + 告警 webhook + IM 回调）。LLM 客户端与 IM 投递器按配置
// 条件注入（未配置时降级为规则引擎 + 本地出队）。
//
// PostgreSQL 持久化（pgstore）已实现并单测（sqlmock），生产切换需在
// 目标环境验证后启用；本期默认 MemoryStore 保证可启动、可测试。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"

	"aiops/internal/adminapi"
	"aiops/internal/alert"
	"aiops/internal/align"
	"aiops/internal/audit"
	"aiops/internal/auth"
	"aiops/internal/collector"
	"aiops/internal/config"
	"aiops/internal/datasource"
	"aiops/internal/grpcapi"
	"aiops/internal/health"
	"aiops/internal/httphandler"
	"aiops/internal/imsender"
	"aiops/internal/llm"
	"aiops/internal/mask"
	"aiops/internal/session"
)

// services 是装配结果：核心模块 + 网络服务。
type services struct {
	Align     align.Service
	Alert     *alert.Impl
	Auth      auth.Service
	Collector collector.Service
	Session   *session.Impl
	Health    health.Service
	Degrad    health.DegradationService
	Mask      mask.Masker
	Audit     audit.Service

	GRPC    *grpcapi.Server
	HTTP    *httphandler.Server
	Admin   *adminapi.Server
	Datasrc *datasource.Manager
}

// assemble 手工装配（wire 式注入）全部模块与网络服务。
// cfg 决定可选依赖（LLM/IM 投递器）是否注入。
func assemble(cfg config.Config) services {
	// 叶子模块。
	masker := mask.New()
	auditStore := audit.NewMemoryStore()
	auditSvc := audit.New(auditStore)
	healthSvc := health.New()
	alignSvc := align.New(align.NewMemoryStore())
	authSvc := auth.New(auth.NewMemoryStore())

	// session 用具体 *Impl（queryexec 的 TaskStateMachine 依赖 TransitionTask）。
	sessionStore := session.NewMemoryStore()
	sessionImpl := session.NewImpl(sessionStore)

	// 采集归一化：注入脱敏器（New 强制 masker 非 nil，fail-safe）。
	collectorSvc := collector.New(masker, collector.NewMemoryStore())

	// LLM 客户端（OpenAI 兼容多供应商路由，按配置注入）。
	var llmClient alert.LLMClient
	if cfg.LLMEndpoint != "" {
		llmClient = llm.New(llm.Provider{
			Name:     "primary",
			Endpoint: cfg.LLMEndpoint,
			APIKey:   cfg.LLMAPIKey,
			Model:    cfg.LLMModel,
		})
	}

	// 告警富化：规则前置引擎 + 跨包适配器 + 可选 LLM。
	ruleEngine := alert.NewRuleEngine()
	alertStore := alert.NewMemoryStore()
	alertImpl := alert.NewImpl(
		alertStore,
		ruleEngine,
		llmClient,
		alertAlign{svc: alignSvc},
		alertHealth{svc: healthSvc},
		alertMask{m: masker},
		alertAudit{svc: auditSvc},
	)

	// IM 投递器（按配置注入到 alert.Sender），投递时反查富化结论。
	if cfg.WecomWebhook != "" {
		alertImpl.SetSender(alertSender{inner: imsender.NewWecomSender(cfg.WecomWebhook), store: alertStore})
	} else if cfg.DingtalkWebhook != "" {
		alertImpl.SetSender(alertSender{inner: imsender.NewDingtalkSender(cfg.DingtalkWebhook, cfg.DingtalkSecret), store: alertStore})
	}

	// 网络服务：gRPC（内部 RPC）+ HTTP（探针/告警 webhook/IM 回调 + 管理 API）。
	grpcSrv := grpcapi.New(alignSvc, alertImpl, authSvc, collectorSvc, sessionImpl, healthSvc, healthSvc)
	httpSrv := httphandler.New(
		alertImpl, sessionImpl, authSvc, healthSvc,
		nil, // Pinger：本期 MemoryStore 无 DB 探针，/readyz 返回 no-db
		cfg.WecomToken,
		cfg.DingtalkSecret,
		nil, // MessageHandler：IM 消息处理回调由接入侧装配
	)

	// 数据源管理（Dashboard 录入）+ 管理 API。
	dsMgr := datasource.NewManager()
	adminSrv := adminapi.New(dsMgr, auditStore, alignSvc, alertStore, sessionStore, sessionImpl)

	return services{
		Align:     alignSvc,
		Alert:     alertImpl,
		Auth:      authSvc,
		Collector: collectorSvc,
		Session:   sessionImpl,
		Health:    healthSvc,
		Degrad:    healthSvc,
		Mask:      masker,
		Audit:     auditSvc,
		GRPC:      grpcSrv,
		HTTP:      httpSrv,
		Admin:     adminSrv,
		Datasrc:   dsMgr,
	}
}

func main() {
	cfg := config.Load()
	svc := assemble(cfg)

	// 脱敏打印配置（不落明文密钥）。
	log.Printf("aiops server config: %+v", cfg.Redacted())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// HTTP 服务：合并 httphandler（探针/告警/IM）与 adminapi（管理 API）。
	httpSrv := &http.Server{
		Addr:              cfg.ServerAddr,
		Handler:           mergeHandlers(svc.HTTP.Handler(), svc.Admin.Handler()),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		log.Printf("http listening on %s", cfg.ServerAddr)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("http server error: %v", err)
		}
	}()

	// gRPC 服务。
	lis, err := net.Listen("tcp", cfg.GrpcAddr)
	if err != nil {
		log.Fatalf("grpc listen %s: %v", cfg.GrpcAddr, err)
	}
	gs := grpc.NewServer()
	svc.GRPC.Register(gs)
	go func() {
		log.Printf("grpc listening on %s", cfg.GrpcAddr)
		if err := gs.Serve(lis); err != nil {
			log.Printf("grpc server error: %v", err)
		}
	}()

	// 告警流水线后台调度：周期性 Enrich 待富化告警 + 投递 outbox。
	// 周期 5s（令牌桶 30/min 会自然限流投递速率）。
	stopScheduler := svc.Alert.RunScheduler(ctx, 5*time.Second)
	defer stopScheduler()

	log.Printf("aiops server started (http=%s grpc=%s tenant=%s)", cfg.ServerAddr, cfg.GrpcAddr, cfg.Tenant)

	<-ctx.Done()
	log.Printf("shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	gs.GracefulStop()
	fmt.Println("aiops server stopped")
}

// mergeHandlers 把两个 http.Handler 合并：按路径前缀分发。
// httphandler 处理 /healthz /readyz /v1/...，adminapi 处理 /api/v1/...。
func mergeHandlers(ops, admin http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.Path) >= 4 && r.URL.Path[:4] == "/api" {
			admin.ServeHTTP(w, r)
			return
		}
		ops.ServeHTTP(w, r)
	})
}

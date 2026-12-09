package grpcapi

import (
	"context"
	"errors"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	alertv1 "aiops/api/proto/alert"
	alignv1 "aiops/api/proto/align"
	authv1 "aiops/api/proto/auth"
	collectorv1 "aiops/api/proto/collector"
	healthv1 "aiops/api/proto/health"
	sessionv1 "aiops/api/proto/session"

	"aiops/internal/alert"
	"aiops/internal/align"
	"aiops/internal/auth"
	"aiops/internal/collector"
	"aiops/internal/health"
	"aiops/internal/session"
)

// mapError 把 Go 层哨兵错误映射到 gRPC status code（METIS F8）。
// 用 errors.Is 匹配，保证 wrapped error 也能命中；其余一律 Internal，不吞、不塞进响应字段。
func mapError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, alert.ErrNotFound),
		errors.Is(err, align.ErrAliasNotFound),
		errors.Is(err, session.ErrSessionNotFound),
		errors.Is(err, session.ErrTaskNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, alert.ErrConflict):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, auth.ErrIdentityNotBound),
		errors.Is(err, auth.ErrPermissionDenied):
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.Is(err, collector.ErrInvalidSourceType),
		errors.Is(err, collector.ErrEmptyAssetID),
		errors.Is(err, alert.ErrEmptyFingerprint),
		errors.Is(err, session.ErrInvalidChannel),
		errors.Is(err, session.ErrInvalidIntent),
		errors.Is(err, session.ErrSessionInactive),
		errors.Is(err, session.ErrTaskNotRejectable),
		errors.Is(err, session.ErrReasonRequired),
		errors.Is(err, align.ErrCandidateNotFound):
		return status.Error(codes.InvalidArgument, err.Error())
	default:
		return status.Error(codes.Internal, err.Error())
	}
}

// --- align service adapter ---

type alignServer struct {
	alignv1.UnimplementedAlignServiceServer
	svc align.Service
}

func (s *alignServer) UpsertAlias(ctx context.Context, in *alignv1.UpsertAliasReq) (*alignv1.Alias, error) {
	req, err := alignUpsertReqFromProto(in)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	a, err := s.svc.UpsertAlias(ctx, req)
	if err != nil {
		return nil, mapError(err)
	}
	return aliasToProto(a)
}

func (s *alignServer) ResolveService(ctx context.Context, in *alignv1.ResolveReq) (*alignv1.ServiceRef, error) {
	ref, err := s.svc.ResolveService(ctx, alignResolveReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return serviceRefToProto(ref), nil
}

func (s *alignServer) ListAlignment(ctx context.Context, in *alignv1.ListAlignmentReq) (*alignv1.AlignmentPage, error) {
	page, err := s.svc.ListAlignment(ctx, alignListReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return alignmentPageToProto(page)
}

func (s *alignServer) ConfirmAlignment(ctx context.Context, in *alignv1.ConfirmAlignmentReq) (*alignv1.Alignment, error) {
	a, err := s.svc.ConfirmAlignment(ctx, alignConfirmReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return alignmentToProto(a)
}

func (s *alignServer) Reconcile(ctx context.Context, in *alignv1.ReconcileReq) (*alignv1.ReconcileReport, error) {
	r, err := s.svc.Reconcile(ctx, alignReconcileReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return reconcileReportToProto(r), nil
}

// --- alert service adapters（IngestService / EnrichmentService / DispatchService）---

type ingestServer struct {
	alertv1.UnimplementedIngestServiceServer
	svc alert.IngestService
}

func (s *ingestServer) IngestAlert(ctx context.Context, in *alertv1.AlertmanagerWebhook) (*alertv1.Ack, error) {
	req, err := alertWebhookFromProto(in)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	ack, err := s.svc.IngestAlert(ctx, req)
	if err != nil {
		return nil, mapError(err)
	}
	return &alertv1.Ack{Ok: ack.OK}, nil
}

func (s *ingestServer) ResolveAlert(ctx context.Context, in *alertv1.ResolveReq) (*alertv1.Ack, error) {
	ack, err := s.svc.ResolveAlert(ctx, alertResolveReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return &alertv1.Ack{Ok: ack.OK}, nil
}

type enrichmentServer struct {
	alertv1.UnimplementedEnrichmentServiceServer
	svc alert.EnrichmentService
}

func (s *enrichmentServer) Enrich(ctx context.Context, in *alertv1.EnrichReq) (*alertv1.Enrichment, error) {
	e, err := s.svc.Enrich(ctx, alertEnrichReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return enrichmentToProto(e)
}

type dispatchServer struct {
	alertv1.UnimplementedDispatchServiceServer
	svc alert.DispatchService
}

func (s *dispatchServer) Dispatch(ctx context.Context, in *alertv1.DispatchReq) (*alertv1.DispatchResult, error) {
	r, err := s.svc.Dispatch(ctx, alertDispatchReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return dispatchResultToProto(r), nil
}

func (s *dispatchServer) Feedback(ctx context.Context, in *alertv1.FeedbackReq) (*alertv1.Ack, error) {
	ack, err := s.svc.Feedback(ctx, alertFeedbackReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return &alertv1.Ack{Ok: ack.OK}, nil
}

// --- auth service adapter ---

type authServer struct {
	authv1.UnimplementedAuthServiceServer
	svc auth.Service
}

func (s *authServer) Authorize(ctx context.Context, in *authv1.AuthorizeReq) (*authv1.Authorization, error) {
	authz, err := s.svc.Authorize(ctx, authReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return authorizationToProto(authz), nil
}

// --- collector service adapter ---

type collectorServer struct {
	collectorv1.UnimplementedCollectorServiceServer
	svc collector.Service
}

func (s *collectorServer) Ingest(ctx context.Context, in *collectorv1.NormalizedRecord) (*collectorv1.Ack, error) {
	rec, err := collectorRecordFromProto(in)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	ack, err := s.svc.Ingest(ctx, rec)
	if err != nil {
		return nil, mapError(err)
	}
	return &collectorv1.Ack{Ok: ack.OK}, nil
}

func (s *collectorServer) UpdateFreshness(ctx context.Context, in *collectorv1.FreshnessReq) (*collectorv1.Ack, error) {
	req, err := collectorFreshnessReqFromProto(in)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	ack, err := s.svc.UpdateFreshness(ctx, req)
	if err != nil {
		return nil, mapError(err)
	}
	return &collectorv1.Ack{Ok: ack.OK}, nil
}

// --- session service adapters（SessionService / TaskService）---

type sessionServer struct {
	sessionv1.UnimplementedSessionServiceServer
	svc session.SessionService
}

func (s *sessionServer) OpenSession(ctx context.Context, in *sessionv1.OpenReq) (*sessionv1.Session, error) {
	sess, err := s.svc.OpenSession(ctx, sessionOpenReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return sessionToProto(sess)
}

func (s *sessionServer) CloseSession(ctx context.Context, in *sessionv1.CloseReq) (*sessionv1.Ack, error) {
	ack, err := s.svc.CloseSession(ctx, sessionCloseReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return &sessionv1.Ack{Ok: ack.OK}, nil
}

type taskServer struct {
	sessionv1.UnimplementedTaskServiceServer
	svc session.TaskService
}

func (s *taskServer) SubmitTask(ctx context.Context, in *sessionv1.SubmitReq) (*sessionv1.Task, error) {
	req, err := sessionSubmitReqFromProto(in)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	t, err := s.svc.SubmitTask(ctx, req)
	if err != nil {
		return nil, mapError(err)
	}
	return taskToProto(t)
}

func (s *taskServer) GetTask(ctx context.Context, in *sessionv1.GetTaskReq) (*sessionv1.TaskResult, error) {
	r, err := s.svc.GetTask(ctx, sessionGetTaskReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return taskResultToProto(r)
}

func (s *taskServer) RejectTask(ctx context.Context, in *sessionv1.RejectReq) (*sessionv1.Ack, error) {
	ack, err := s.svc.RejectTask(ctx, sessionRejectReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return &sessionv1.Ack{Ok: ack.OK}, nil
}

// --- health service adapters（HealthService / DegradationService）---

type healthServer struct {
	healthv1.UnimplementedHealthServiceServer
	svc health.Service
}

func (s *healthServer) ReportHealth(ctx context.Context, in *healthv1.HealthReq) (*healthv1.Ack, error) {
	ack, err := s.svc.ReportHealth(ctx, healthReqFromProto(in))
	if err != nil {
		return nil, mapError(err)
	}
	return &healthv1.Ack{Ok: ack.OK}, nil
}

func (s *healthServer) GetPlatformState(ctx context.Context, _ *healthv1.GetStateReq) (*healthv1.State, error) {
	st, err := s.svc.GetPlatformState(ctx, health.GetStateReq{})
	if err != nil {
		return nil, mapError(err)
	}
	return platformStateToProto(st), nil
}

func (s *healthServer) GetDependencyStates(ctx context.Context, _ *healthv1.GetDepsReq) (*healthv1.DepStates, error) {
	deps, err := s.svc.GetDependencyStates(ctx, health.GetDepsReq{})
	if err != nil {
		return nil, mapError(err)
	}
	return depStatesToProto(deps), nil
}

type degradationServer struct {
	healthv1.UnimplementedDegradationServiceServer
	svc health.DegradationService
}

func (s *degradationServer) GetDegradationContext(ctx context.Context, _ *healthv1.GetReq) (*healthv1.DegradationCtx, error) {
	c, err := s.svc.GetDegradationContext(ctx, health.GetReq{})
	if err != nil {
		return nil, mapError(err)
	}
	return degradationCtxToProto(c), nil
}

// Server 聚合全部 6 个 proto 文件生成的 10 个 gRPC service 的 adapter。
type Server struct {
	align       *alignServer
	ingest      *ingestServer
	enrichment  *enrichmentServer
	dispatch    *dispatchServer
	auth        *authServer
	collector   *collectorServer
	session     *sessionServer
	task        *taskServer
	health      *healthServer
	degradation *degradationServer
}

// New 用 6 个现有 Go Service 实现装配 gRPC adapter。
// 允许传入 nil（未接入的子系统不注册对应 handler，仅在误调用时返回 Unimplemented）。
func New(
	alignSvc align.Service,
	alertSvc alert.Service,
	authSvc auth.Service,
	collectorSvc collector.Service,
	sessionSvc session.Service,
	healthSvc health.Service,
	degradationSvc health.DegradationService,
) *Server {
	s := &Server{
		align:       &alignServer{svc: alignSvc},
		ingest:      &ingestServer{svc: alertSvc},
		enrichment:  &enrichmentServer{svc: alertSvc},
		dispatch:    &dispatchServer{svc: alertSvc},
		auth:        &authServer{svc: authSvc},
		collector:   &collectorServer{svc: collectorSvc},
		session:     &sessionServer{svc: sessionSvc},
		task:        &taskServer{svc: sessionSvc},
		health:      &healthServer{svc: healthSvc},
		degradation: &degradationServer{svc: degradationSvc},
	}
	return s
}

// Register 把全部 proto service 注册到 gRPC server。
func (s *Server) Register(gs *grpc.Server) {
	alignv1.RegisterAlignServiceServer(gs, s.align)
	alertv1.RegisterIngestServiceServer(gs, s.ingest)
	alertv1.RegisterEnrichmentServiceServer(gs, s.enrichment)
	alertv1.RegisterDispatchServiceServer(gs, s.dispatch)
	authv1.RegisterAuthServiceServer(gs, s.auth)
	collectorv1.RegisterCollectorServiceServer(gs, s.collector)
	sessionv1.RegisterSessionServiceServer(gs, s.session)
	sessionv1.RegisterTaskServiceServer(gs, s.task)
	healthv1.RegisterHealthServiceServer(gs, s.health)
	healthv1.RegisterDegradationServiceServer(gs, s.degradation)
}

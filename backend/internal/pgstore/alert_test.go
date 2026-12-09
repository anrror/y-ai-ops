package pgstore

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"aiops/internal/alert"
)

func TestAlertStorePutAndGetAlert(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	firstSeen := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lastChange := firstSeen.Add(5 * time.Minute)
	labels := map[string]any{"alertname": "HighCPU", "level": float64(1)}
	labelsJSON, err := json.Marshal(labels)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	mock.ExpectExec(`INSERT INTO alert (source_fingerprint, source_system, status, severity, service_id, labels, first_seen_at, last_change_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (source_fingerprint) DO UPDATE SET source_system = EXCLUDED.source_system, status = EXCLUDED.status, severity = EXCLUDED.severity, service_id = EXCLUDED.service_id, labels = EXCLUDED.labels, first_seen_at = EXCLUDED.first_seen_at, last_change_at = EXCLUDED.last_change_at`).
		WithArgs("fp-1", "alertmanager", alert.StatusFiring, "critical", nil, labelsJSON, firstSeen, lastChange).
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewAlertStore(db)
	if err := store.PutAlert(context.Background(), alert.Alert{
		SourceFingerprint: "fp-1", SourceSystem: "alertmanager", Status: alert.StatusFiring,
		Severity: "critical", ServiceID: nil, Labels: labels, FirstSeenAt: firstSeen, LastChangeAt: lastChange,
	}); err != nil {
		t.Fatalf("PutAlert() error = %v, want nil", err)
	}

	mock.ExpectQuery(`SELECT source_fingerprint, source_system, status, severity, service_id, labels, first_seen_at, last_change_at FROM alert WHERE source_fingerprint = $1`).
		WithArgs("fp-1").
		WillReturnRows(sqlmock.NewRows([]string{"source_fingerprint", "source_system", "status", "severity", "service_id", "labels", "first_seen_at", "last_change_at"}).
			AddRow("fp-1", "alertmanager", alert.StatusFiring, "critical", nil, labelsJSON, firstSeen, lastChange))

	got, ok := store.GetAlert(context.Background(), "fp-1")
	if !ok {
		t.Fatal("GetAlert() ok = false, want true")
	}
	if got.SourceFingerprint != "fp-1" || got.Status != alert.StatusFiring || got.Severity != "critical" {
		t.Fatalf("GetAlert() mismatch: %+v", got)
	}
	if got.ServiceID != nil {
		t.Fatalf("GetAlert() ServiceID = %v, want nil", got.ServiceID)
	}
	if len(got.Labels) != 2 || got.Labels["alertname"] != "HighCPU" {
		t.Fatalf("GetAlert() labels roundtrip mismatch: %v", got.Labels)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAlertStoreCommitEnrichment(t *testing.T) {
	created := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	windowStart := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	conclusion := map[string]any{"root_cause": "cpu-saturation", "confidence": float64(0.9)}
	provenance := map[string]any{"promql": "rate(cpu[5m])", "window": "5m"}
	conclusionJSON, _ := json.Marshal(conclusion)
	provenanceJSON, _ := json.Marshal(provenance)

	t.Run("success", func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		if err != nil {
			t.Fatalf("sqlmock.New() error = %v", err)
		}
		defer db.Close()

		mock.ExpectBegin()
		mock.ExpectExec(`INSERT INTO alert_enrichment (id, source_fingerprint, conclusion, provenance, degraded_level, created_at) VALUES ($1, $2, $3, $4, $5, $6)`).
			WithArgs("enr-1", "fp-1", conclusionJSON, provenanceJSON, alert.DegradedNormal, created).
			WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec(`INSERT INTO alert_dispatch (id, source_fingerprint, window_start, status, conclusion_id, severity_level, delivered_at, retry_count) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (source_fingerprint, window_start) DO NOTHING`).
			WithArgs("dsp-1", "fp-1", windowStart, alert.DispatchPending, "enr-1", 2, nil, 0).
			WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()

		err = NewAlertStore(db).CommitEnrichment(context.Background(), "fp-1",
			alert.Enrichment{ID: "enr-1", SourceFingerprint: "fp-1", Conclusion: conclusion, Provenance: provenance, DegradedLevel: alert.DegradedNormal, CreatedAt: created},
			alert.Dispatch{ID: "dsp-1", SourceFingerprint: "fp-1", WindowStart: windowStart, Status: alert.DispatchPending, ConclusionID: strPtr("enr-1"), SeverityLevel: 2})
		if err != nil {
			t.Fatalf("CommitEnrichment() error = %v, want nil", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})

	t.Run("idempotency-conflict-rollback", func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		if err != nil {
			t.Fatalf("sqlmock.New() error = %v", err)
		}
		defer db.Close()

		mock.ExpectBegin()
		mock.ExpectExec(`INSERT INTO alert_enrichment (id, source_fingerprint, conclusion, provenance, degraded_level, created_at) VALUES ($1, $2, $3, $4, $5, $6)`).
			WithArgs("enr-2", "fp-1", conclusionJSON, provenanceJSON, alert.DegradedNormal, created).
			WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec(`INSERT INTO alert_dispatch (id, source_fingerprint, window_start, status, conclusion_id, severity_level, delivered_at, retry_count) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (source_fingerprint, window_start) DO NOTHING`).
			WithArgs("dsp-2", "fp-1", windowStart, alert.DispatchPending, "enr-2", 2, nil, 0).
			WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectRollback()

		err = NewAlertStore(db).CommitEnrichment(context.Background(), "fp-1",
			alert.Enrichment{ID: "enr-2", SourceFingerprint: "fp-1", Conclusion: conclusion, Provenance: provenance, DegradedLevel: alert.DegradedNormal, CreatedAt: created},
			alert.Dispatch{ID: "dsp-2", SourceFingerprint: "fp-1", WindowStart: windowStart, Status: alert.DispatchPending, ConclusionID: strPtr("enr-2"), SeverityLevel: 2})
		if !errors.Is(err, alert.ErrConflict) {
			t.Fatalf("CommitEnrichment() error = %v, want alert.ErrConflict", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestAlertStoreListPendingDispatch(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	windowStart := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	delivered := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)

	mock.ExpectQuery(`SELECT id, source_fingerprint, window_start, status, conclusion_id, severity_level, delivered_at, retry_count FROM alert_dispatch WHERE status = $1 ORDER BY severity_level DESC, window_start ASC, id ASC`).
		WithArgs(alert.DispatchPending).
		WillReturnRows(sqlmock.NewRows([]string{"id", "source_fingerprint", "window_start", "status", "conclusion_id", "severity_level", "delivered_at", "retry_count"}).
			AddRow("dsp-1", "fp-1", windowStart, alert.DispatchPending, nil, 1, nil, 0).
			AddRow("dsp-2", "fp-2", windowStart, alert.DispatchPending, "enr-1", 3, delivered, 2))

	got, err := NewAlertStore(db).ListPendingDispatch(context.Background())
	if err != nil {
		t.Fatalf("ListPendingDispatch() error = %v, want nil", err)
	}
	if len(got) != 2 {
		t.Fatalf("ListPendingDispatch() len = %d, want 2", len(got))
	}
	if got[0].ID != "dsp-1" || got[0].ConclusionID != nil || got[0].SeverityLevel != 1 {
		t.Fatalf("ListPendingDispatch()[0] = %+v", got[0])
	}
	if got[1].ID != "dsp-2" || got[1].ConclusionID == nil || *got[1].ConclusionID != "enr-1" {
		t.Fatalf("ListPendingDispatch()[1] = %+v", got[1])
	}
	if got[1].DeliveredAt == nil || !got[1].DeliveredAt.Equal(delivered) {
		t.Fatalf("ListPendingDispatch()[1].DeliveredAt = %v, want %v", got[1].DeliveredAt, delivered)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAlertStoreScheduleRetry(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		if err != nil {
			t.Fatalf("sqlmock.New() error = %v", err)
		}
		defer db.Close()

		mock.ExpectExec(`UPDATE alert_dispatch SET retry_count = retry_count + 1, status = 'pending' WHERE id = $1`).
			WithArgs("dsp-1").
			WillReturnResult(sqlmock.NewResult(0, 1))

		if err := NewAlertStore(db).ScheduleRetry(context.Background(), "dsp-1", time.Now()); err != nil {
			t.Fatalf("ScheduleRetry() error = %v, want nil", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})

	t.Run("not-found", func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		if err != nil {
			t.Fatalf("sqlmock.New() error = %v", err)
		}
		defer db.Close()

		mock.ExpectExec(`UPDATE alert_dispatch SET retry_count = retry_count + 1, status = 'pending' WHERE id = $1`).
			WithArgs("dsp-missing").
			WillReturnResult(sqlmock.NewResult(0, 0))

		err = NewAlertStore(db).ScheduleRetry(context.Background(), "dsp-missing", time.Now())
		if !errors.Is(err, alert.ErrNotFound) {
			t.Fatalf("ScheduleRetry() error = %v, want alert.ErrNotFound", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestAlertStoreListFiringUnenriched(t *testing.T) {
	firstSeen := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lastChange := firstSeen.Add(time.Minute)

	t.Run("has-unenriched", func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		if err != nil {
			t.Fatalf("sqlmock.New() error = %v", err)
		}
		defer db.Close()

		mock.ExpectQuery(`SELECT source_fingerprint, source_system, status, severity, service_id, labels, first_seen_at, last_change_at FROM alert WHERE status = $1 AND NOT EXISTS (SELECT 1 FROM alert_enrichment WHERE source_fingerprint = alert.source_fingerprint) ORDER BY first_seen_at ASC`).
			WithArgs(alert.StatusFiring).
			WillReturnRows(sqlmock.NewRows([]string{"source_fingerprint", "source_system", "status", "severity", "service_id", "labels", "first_seen_at", "last_change_at"}).
				AddRow("fp-1", "alertmanager", alert.StatusFiring, "critical", nil, []byte("{}"), firstSeen, lastChange))

		got, err := NewAlertStore(db).ListFiringUnenriched(context.Background())
		if err != nil {
			t.Fatalf("ListFiringUnenriched() error = %v, want nil", err)
		}
		if len(got) != 1 || got[0].SourceFingerprint != "fp-1" {
			t.Fatalf("ListFiringUnenriched() = %+v, want 1 fp-1", got)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})

	t.Run("all-enriched", func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		if err != nil {
			t.Fatalf("sqlmock.New() error = %v", err)
		}
		defer db.Close()

		mock.ExpectQuery(`SELECT source_fingerprint, source_system, status, severity, service_id, labels, first_seen_at, last_change_at FROM alert WHERE status = $1 AND NOT EXISTS (SELECT 1 FROM alert_enrichment WHERE source_fingerprint = alert.source_fingerprint) ORDER BY first_seen_at ASC`).
			WithArgs(alert.StatusFiring).
			WillReturnRows(sqlmock.NewRows([]string{"source_fingerprint", "source_system", "status", "severity", "service_id", "labels", "first_seen_at", "last_change_at"}))

		got, err := NewAlertStore(db).ListFiringUnenriched(context.Background())
		if err != nil {
			t.Fatalf("ListFiringUnenriched() error = %v, want nil", err)
		}
		if len(got) != 0 {
			t.Fatalf("ListFiringUnenriched() len = %d, want 0", len(got))
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestAlertStoreListEnrichments(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	created := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`SELECT id, source_fingerprint, conclusion, provenance, degraded_level, created_at FROM alert_enrichment ORDER BY created_at ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "source_fingerprint", "conclusion", "provenance", "degraded_level", "created_at"}).
			AddRow("enr-1", "fp-1", []byte(`{"root_cause":"cpu"}`), []byte(`{"promql":"x"}`), alert.DegradedNormal, created))

	got := NewAlertStore(db).ListEnrichments(context.Background())
	if len(got) != 1 {
		t.Fatalf("ListEnrichments() len = %d, want 1", len(got))
	}
	if got[0].ID != "enr-1" || got[0].SourceFingerprint != "fp-1" || got[0].Conclusion["root_cause"] != "cpu" {
		t.Fatalf("ListEnrichments() = %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAlertStoreFeedback(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	at := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)
	mock.ExpectExec(`INSERT INTO alert_feedback (id, source_fingerprint, useful, "at") VALUES ($1, $2, $3, $4)`).
		WithArgs(sqlmock.AnyArg(), "fp-1", true, at).
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewAlertStore(db)
	if err := store.RecordFeedback(context.Background(), alert.Feedback{SourceFingerprint: "fp-1", Useful: true, At: at}); err != nil {
		t.Fatalf("RecordFeedback() error = %v, want nil", err)
	}

	mock.ExpectQuery(`SELECT source_fingerprint, useful, "at" FROM alert_feedback ORDER BY "at" ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"source_fingerprint", "useful", "at"}).
			AddRow("fp-1", true, at))

	got := store.ListFeedback(context.Background())
	if len(got) != 1 || got[0].SourceFingerprint != "fp-1" || !got[0].Useful || !got[0].At.Equal(at) {
		t.Fatalf("ListFeedback() = %+v, want 1 fp-1 true", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func strPtr(s string) *string { return &s }

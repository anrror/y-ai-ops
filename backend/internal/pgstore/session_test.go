package pgstore

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"aiops/internal/session"
)

func TestSessionStoreSaveAndGet(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	created := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	last := created.Add(time.Hour)
	ctxMap := map[string]any{"a": float64(1), "b": "x"}
	ctxJSON, err := json.Marshal(ctxMap)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	sess := session.Session{
		ID:           "sess-1",
		Channel:      session.ChannelWecomDM,
		ChannelRef:   "user-9",
		IdentityID:   "id-1",
		Status:       session.SessionActive,
		Context:      ctxMap,
		CreatedAt:    created,
		LastActiveAt: last,
	}

	mock.ExpectExec(`INSERT INTO session (id, channel, channel_ref, identity_id, status, context, created_at, last_active_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (id) DO UPDATE SET channel = EXCLUDED.channel, channel_ref = EXCLUDED.channel_ref, identity_id = EXCLUDED.identity_id, status = EXCLUDED.status, context = EXCLUDED.context, created_at = EXCLUDED.created_at, last_active_at = EXCLUDED.last_active_at`).
		WithArgs("sess-1", "wecom_dm", "user-9", "id-1", "active", ctxJSON, created, last).
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewSessionStore(NewDB(db))
	if err := store.SaveSession(context.Background(), sess); err != nil {
		t.Fatalf("SaveSession() error = %v, want nil", err)
	}

	rows := sqlmock.NewRows([]string{"id", "channel", "channel_ref", "identity_id", "status", "context", "created_at", "last_active_at"}).
		AddRow("sess-1", "wecom_dm", "user-9", "id-1", "active", ctxJSON, created, last)
	mock.ExpectQuery(`SELECT id, channel, channel_ref, identity_id, status, context, created_at, last_active_at FROM session WHERE id = $1`).
		WithArgs("sess-1").
		WillReturnRows(rows)

	got, ok := store.GetSession(context.Background(), "sess-1")
	if !ok {
		t.Fatal("GetSession() ok = false, want true")
	}
	if got.ID != "sess-1" || got.Channel != "wecom_dm" || got.ChannelRef != "user-9" || got.IdentityID != "id-1" || got.Status != "active" {
		t.Fatalf("GetSession() scalar mismatch: %+v", got)
	}
	if !got.CreatedAt.Equal(created) || !got.LastActiveAt.Equal(last) {
		t.Fatalf("GetSession() time mismatch: %v %v", got.CreatedAt, got.LastActiveAt)
	}
	if len(got.Context) != 2 || got.Context["a"] != float64(1) || got.Context["b"] != "x" {
		t.Fatalf("GetSession() context roundtrip mismatch: %v", got.Context)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestSessionStoreListSessions(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	created := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	mock.ExpectQuery(`SELECT id, channel, channel_ref, identity_id, status, context, created_at, last_active_at FROM session ORDER BY id ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "channel", "channel_ref", "identity_id", "status", "context", "created_at", "last_active_at"}).
			AddRow("sess-1", "wecom_dm", "user-1", "id-1", "active", []byte("{}"), created, created).
			AddRow("sess-2", "wecom_group", "g-1", "id-2", "expired", []byte("{}"), created, created))

	got := NewSessionStore(NewDB(db)).ListSessions(context.Background())
	if len(got) != 2 {
		t.Fatalf("ListSessions() len = %d, want 2", len(got))
	}
	if got[0].ID != "sess-1" || got[1].ID != "sess-2" {
		t.Fatalf("ListSessions() = %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestSessionStoreListTasks(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	created := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	mock.ExpectQuery(`SELECT id, session_id, intent, status, input, result, error_reason, created_at, started_at, finished_at FROM task ORDER BY id ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "session_id", "intent", "status", "input", "result", "error_reason", "created_at", "started_at", "finished_at"}).
			AddRow("task-1", "sess-1", "query_metric", "done", []byte("{}"), []byte("{}"), nil, created, nil, nil))

	got := NewSessionStore(NewDB(db)).ListTasks(context.Background())
	if len(got) != 1 {
		t.Fatalf("ListTasks() len = %d, want 1", len(got))
	}
	if got[0].ID != "task-1" || got[0].Intent != "query_metric" {
		t.Fatalf("ListTasks() = %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestSessionStoreFindActiveSession(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		if err != nil {
			t.Fatalf("sqlmock.New() error = %v", err)
		}
		defer db.Close()

		created := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
		mock.ExpectQuery(`SELECT id, channel, channel_ref, identity_id, status, context, created_at, last_active_at FROM session WHERE channel = $1 AND channel_ref = $2 AND status = $3`).
			WithArgs("wecom_group", "g-1", "active").
			WillReturnRows(sqlmock.NewRows([]string{"id", "channel", "channel_ref", "identity_id", "status", "context", "created_at", "last_active_at"}).
				AddRow("sess-2", "wecom_group", "g-1", "id-2", "active", []byte("{}"), created, created))

		got, ok := NewSessionStore(NewDB(db)).FindActiveSession(context.Background(), "wecom_group", "g-1")
		if !ok {
			t.Fatal("FindActiveSession() ok = false, want true")
		}
		if got.ID != "sess-2" {
			t.Fatalf("FindActiveSession() ID = %q, want sess-2", got.ID)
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

		mock.ExpectQuery(`SELECT id, channel, channel_ref, identity_id, status, context, created_at, last_active_at FROM session WHERE channel = $1 AND channel_ref = $2 AND status = $3`).
			WithArgs("wecom_group", "g-1", "active").
			WillReturnRows(sqlmock.NewRows([]string{"id", "channel", "channel_ref", "identity_id", "status", "context", "created_at", "last_active_at"}))

		got, ok := NewSessionStore(NewDB(db)).FindActiveSession(context.Background(), "wecom_group", "g-1")
		if ok {
			t.Fatalf("FindActiveSession() ok = true, want false (got %+v)", got)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestSessionStoreSaveAndGetTask(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	created := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	started := created.Add(time.Minute)
	reason := "out of scope"
	input := map[string]any{"q": "cpu?"}
	result := map[string]any{"level": "P1"}
	inputJSON, _ := json.Marshal(input)
	resultJSON, _ := json.Marshal(result)

	task := session.Task{
		ID:          "task-1",
		SessionID:   "sess-1",
		Intent:      session.IntentQueryMetric,
		Status:      session.TaskRunning,
		Input:       input,
		Result:      result,
		ErrorReason: &reason,
		CreatedAt:   created,
		StartedAt:   &started,
		FinishedAt:  nil,
	}

	mock.ExpectExec(`INSERT INTO task (id, session_id, intent, status, input, result, error_reason, created_at, started_at, finished_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT (id) DO UPDATE SET session_id = EXCLUDED.session_id, intent = EXCLUDED.intent, status = EXCLUDED.status, input = EXCLUDED.input, result = EXCLUDED.result, error_reason = EXCLUDED.error_reason, created_at = EXCLUDED.created_at, started_at = EXCLUDED.started_at, finished_at = EXCLUDED.finished_at`).
		WithArgs("task-1", "sess-1", "query_metric", "running", inputJSON, resultJSON, "out of scope", created, started, nil).
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewSessionStore(NewDB(db))
	if err := store.SaveTask(context.Background(), task); err != nil {
		t.Fatalf("SaveTask() error = %v, want nil", err)
	}

	rows := sqlmock.NewRows([]string{"id", "session_id", "intent", "status", "input", "result", "error_reason", "created_at", "started_at", "finished_at"}).
		AddRow("task-1", "sess-1", "query_metric", "running", inputJSON, resultJSON, "out of scope", created, started, nil)
	mock.ExpectQuery(`SELECT id, session_id, intent, status, input, result, error_reason, created_at, started_at, finished_at FROM task WHERE id = $1`).
		WithArgs("task-1").
		WillReturnRows(rows)

	got, ok := store.GetTask(context.Background(), "task-1")
	if !ok {
		t.Fatal("GetTask() ok = false, want true")
	}
	if got.ID != "task-1" || got.SessionID != "sess-1" || got.Intent != "query_metric" || got.Status != "running" {
		t.Fatalf("GetTask() scalar mismatch: %+v", got)
	}
	if got.ErrorReason == nil || *got.ErrorReason != "out of scope" {
		t.Fatalf("ErrorReason roundtrip mismatch: %v", got.ErrorReason)
	}
	if got.StartedAt == nil || !got.StartedAt.Equal(started) {
		t.Fatalf("StartedAt roundtrip mismatch: %v", got.StartedAt)
	}
	if got.FinishedAt != nil {
		t.Fatalf("FinishedAt = %v, want nil", got.FinishedAt)
	}
	if len(got.Input) != 1 || got.Input["q"] != "cpu?" {
		t.Fatalf("Input roundtrip mismatch: %v", got.Input)
	}
	if len(got.Result) != 1 || got.Result["level"] != "P1" {
		t.Fatalf("Result roundtrip mismatch: %v", got.Result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

package pgstore

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"aiops/internal/audit"
)

func TestAuditStoreAppendAndList(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	ev := audit.AuditEvent{
		Who:       "alice",
		When:      when,
		What:      "read",
		Target:    "doc:1",
		Source:    "api",
		Result:    "allowed",
		ExposedTo: []string{"alice", "bob"},
	}
	exposedJSON, err := json.Marshal(ev.ExposedTo)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	mock.ExpectExec(`INSERT INTO audit_event (id, who, "when", what, target, source, result, exposed_to) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`).
		WithArgs(sqlmock.AnyArg(), "alice", when, "read", "doc:1", "api", "allowed", exposedJSON).
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewAuditStore(NewDB(db))
	if err := store.Append(context.Background(), ev); err != nil {
		t.Fatalf("Append() error = %v, want nil", err)
	}

	rows := sqlmock.NewRows([]string{"who", "when", "what", "target", "source", "result", "exposed_to"}).
		AddRow("alice", when, "read", "doc:1", "api", "allowed", exposedJSON)
	mock.ExpectQuery(`SELECT who, "when", what, target, source, result, exposed_to FROM audit_event ORDER BY "when" ASC`).
		WillReturnRows(rows)

	got := store.List(context.Background())
	if len(got) != 1 {
		t.Fatalf("List() len = %d, want 1", len(got))
	}
	g := got[0]
	if g.Who != ev.Who || g.What != ev.What || g.Target != ev.Target || g.Source != ev.Source || g.Result != ev.Result {
		t.Fatalf("List() scalar mismatch: got %+v, want %+v", g, ev)
	}
	if !g.When.Equal(ev.When) {
		t.Fatalf("When = %v, want %v", g.When, ev.When)
	}
	if len(g.ExposedTo) != 2 || g.ExposedTo[0] != "alice" || g.ExposedTo[1] != "bob" {
		t.Fatalf("ExposedTo roundtrip mismatch: got %v, want [alice bob]", g.ExposedTo)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAuditStoreListEmpty(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(`SELECT who, "when", what, target, source, result, exposed_to FROM audit_event ORDER BY "when" ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"who", "when", "what", "target", "source", "result", "exposed_to"}))

	got := NewAuditStore(NewDB(db)).List(context.Background())
	if len(got) != 0 {
		t.Fatalf("List() len = %d, want 0", len(got))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

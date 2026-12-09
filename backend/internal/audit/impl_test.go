package audit

import (
	"context"
	"testing"
	"time"
)

func TestImplRecordStoresEventsInOrder(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	ev1 := AuditEvent{
		Who:       "alice",
		When:      time.Now(),
		What:      "read",
		Target:    "doc:1",
		Source:    "api",
		Result:    "allowed",
		ExposedTo: []string{"alice", "bob"},
	}
	ev2 := AuditEvent{
		Who:       "bob",
		When:      time.Now(),
		What:      "write",
		Target:    "doc:2",
		Source:    "tool",
		Result:    "denied",
		ExposedTo: []string{"bob"},
	}

	if err := svc.Record(ctx, ev1); err != nil {
		t.Fatalf("Record(ev1) returned error: %v", err)
	}
	if err := svc.Record(ctx, ev2); err != nil {
		t.Fatalf("Record(ev2) returned error: %v", err)
	}

	events := store.List(ctx)
	if len(events) != 2 {
		t.Fatalf("List() len = %d, want 2", len(events))
	}
	if events[0].Who != "alice" || events[1].Who != "bob" {
		t.Fatalf("order not preserved: got [%q, %q], want [alice, bob]", events[0].Who, events[1].Who)
	}
}

func TestImplRecordMissingWhoReturnsError(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	ev := AuditEvent{What: "read", Target: "doc:1", Result: "allowed"}
	if err := svc.Record(ctx, ev); err == nil {
		t.Fatal("Record with empty Who returned nil, want error")
	}
	if got := len(store.List(ctx)); got != 0 {
		t.Fatalf("store not empty after failed Record: %d events, want 0", got)
	}
}

func TestImplRecordMissingWhatReturnsError(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	ev := AuditEvent{Who: "alice", Target: "doc:1", Result: "allowed"}
	if err := svc.Record(ctx, ev); err == nil {
		t.Fatal("Record with empty What returned nil, want error")
	}
	if got := len(store.List(ctx)); got != 0 {
		t.Fatalf("store not empty after failed Record: %d events, want 0", got)
	}
}

func TestImplRecordPreservesExposedTo(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	ev := AuditEvent{
		Who:       "anonymous@group:g-42",
		When:      time.Now(),
		What:      "read",
		Target:    "doc:7",
		Source:    "im",
		Result:    "allowed",
		ExposedTo: []string{"anonymous@group:g-42", "alice"},
	}

	if err := svc.Record(ctx, ev); err != nil {
		t.Fatalf("Record returned error: %v", err)
	}

	got := store.List(ctx)
	if len(got) != 1 {
		t.Fatalf("List() len = %d, want 1", len(got))
	}
	if len(got[0].ExposedTo) != 2 {
		t.Fatalf("ExposedTo len = %d, want 2", len(got[0].ExposedTo))
	}
	if got[0].ExposedTo[0] != "anonymous@group:g-42" {
		t.Fatalf("ExposedTo[0] = %q, want %q", got[0].ExposedTo[0], "anonymous@group:g-42")
	}
	if got[0].ExposedTo[1] != "alice" {
		t.Fatalf("ExposedTo[1] = %q, want %q", got[0].ExposedTo[1], "alice")
	}
}

func TestImplConcurrentRecordIsSafe(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	const n = 100
	done := make(chan struct{}, n)
	for i := 0; i < n; i++ {
		go func() {
			_ = svc.Record(ctx, AuditEvent{
				Who:    "worker",
				When:   time.Now(),
				What:   "write",
				Target: "doc",
				Result: "allowed",
			})
			done <- struct{}{}
		}()
	}
	for i := 0; i < n; i++ {
		<-done
	}

	if got := len(store.List(ctx)); got != n {
		t.Fatalf("List() len = %d, want %d", got, n)
	}
}

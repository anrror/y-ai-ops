package pgstore

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"aiops/internal/collector"
)

func TestCollectorStoreIngest(t *testing.T) {
	sourceTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	collectedAt := sourceTime.Add(time.Minute)
	schema := map[string]any{"level": "string", "msg": "string"}
	data := map[string]any{"level": "error", "msg": "boom"}
	schemaJSON, _ := json.Marshal(schema)
	dataJSON, _ := json.Marshal(data)
	// 与 MemoryStore.dedupKey 一致：log 源按 fingerprint + asset_id 去重。
	dedupKey := "fp-1\x00asset-1"

	t.Run("first-write-stored-true", func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		if err != nil {
			t.Fatalf("sqlmock.New() error = %v", err)
		}
		defer db.Close()

		mock.ExpectExec(`INSERT INTO normalized_record (id, dedup_key, source_type, asset_id, schema, data, source_time, collected_at, fingerprint) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (dedup_key) DO NOTHING`).
			WithArgs(sqlmock.AnyArg(), dedupKey, collector.SourceLog, "asset-1", schemaJSON, dataJSON, sourceTime, collectedAt, "fp-1").
			WillReturnResult(sqlmock.NewResult(1, 1))

		store := NewCollectorStore(db)
		stored, err := store.Ingest(context.Background(), collector.NormalizedRecord{
			SourceType: collector.SourceLog, AssetID: "asset-1", Schema: schema, Data: data,
			SourceTime: sourceTime, CollectedAt: collectedAt, Fingerprint: "fp-1",
		})
		if err != nil {
			t.Fatalf("Ingest() error = %v, want nil", err)
		}
		if !stored {
			t.Fatal("Ingest() stored = false, want true (first write)")
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})

	t.Run("duplicate-stored-false", func(t *testing.T) {
		db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
		if err != nil {
			t.Fatalf("sqlmock.New() error = %v", err)
		}
		defer db.Close()

		mock.ExpectExec(`INSERT INTO normalized_record (id, dedup_key, source_type, asset_id, schema, data, source_time, collected_at, fingerprint) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (dedup_key) DO NOTHING`).
			WithArgs(sqlmock.AnyArg(), dedupKey, collector.SourceLog, "asset-1", schemaJSON, dataJSON, sourceTime, collectedAt, "fp-1").
			WillReturnResult(sqlmock.NewResult(0, 0))

		store := NewCollectorStore(db)
		stored, err := store.Ingest(context.Background(), collector.NormalizedRecord{
			SourceType: collector.SourceLog, AssetID: "asset-1", Schema: schema, Data: data,
			SourceTime: sourceTime, CollectedAt: collectedAt, Fingerprint: "fp-1",
		})
		if err != nil {
			t.Fatalf("Ingest() error = %v, want nil", err)
		}
		if stored {
			t.Fatal("Ingest() stored = true, want false (duplicate)")
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestCollectorStoreUpdateFreshness(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	tm := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mock.ExpectExec(`INSERT INTO health_state (dependency, health_state, last_successful_collect) VALUES ($1, $2, $3) ON CONFLICT (dependency) DO UPDATE SET last_successful_collect = GREATEST(health_state.last_successful_collect, EXCLUDED.last_successful_collect)`).
		WithArgs(collector.SourceLog, "healthy", tm).
		WillReturnResult(sqlmock.NewResult(1, 1))

	if err := NewCollectorStore(db).UpdateFreshness(context.Background(), collector.SourceLog, tm); err != nil {
		t.Fatalf("UpdateFreshness() error = %v, want nil", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

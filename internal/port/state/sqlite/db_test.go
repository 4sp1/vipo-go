package sqlite

import (
	"context"
	"testing"
)

func TestNewOpensDatabase(t *testing.T) {
	db, err := New(":memory:")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer db.Close()

	if err := db.PingContext(context.Background()); err != nil {
		t.Errorf("Ping: %v", err)
	}
}

func TestNoteStoreReturnsImplementor(t *testing.T) {
	db, err := New(":memory:")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer db.Close()

	ns := db.NoteStore()
	if ns == nil {
		t.Error("NoteStore returned nil")
	}
}

func TestEventLogReturnsImplementor(t *testing.T) {
	db, err := New(":memory:")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer db.Close()

	el := db.EventLog()
	if el == nil {
		t.Error("EventLog returned nil")
	}
}

func TestMigrateCreatesPreseededSessionsRow(t *testing.T) {
	db, err := New(t.TempDir() + "/migrate.db")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	var id, status int
	var duration int64
	var pauses string
	err = db.db.QueryRow(
		"SELECT id, status, duration_ms, pauses FROM sessions WHERE id = 1",
	).Scan(&id, &status, &duration, &pauses)
	if err != nil {
		t.Fatalf("query sessions row: %v", err)
	}
	if id != 1 || status != 0 || duration != 0 || pauses != "[]" {
		t.Fatalf("seed = (%d %d %d %q), want (1 0 0 [])", id, status, duration, pauses)
	}
}

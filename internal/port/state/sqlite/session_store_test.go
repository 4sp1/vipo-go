package sqlite

import (
	"context"
	"testing"
	"time"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

func setupSessionTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := New(t.TempDir() + "/sessions.db")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestSessionStoreSnapshotIdleSeed(t *testing.T) {
	db := setupSessionTestDB(t)
	store := db.SessionStore()

	f, err := store.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if f.Status != domtimer.StatusIdle || f.Duration != 0 || len(f.Pauses) != 0 {
		t.Fatalf("facts = %+v, want idle zero facts", f)
	}
	if !f.StartedAt.IsZero() || !f.LastChange.IsZero() {
		t.Fatalf("started/last change = (%v %v), want zero", f.StartedAt, f.LastChange)
	}
}

func TestSessionStoreSnapshotRoundTrip(t *testing.T) {
	db := setupSessionTestDB(t)
	store := db.SessionStore()
	ctx := context.Background()

	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC).Truncate(time.Second)
	resume := start.Add(9 * time.Minute)
	want := domtimer.Facts{
		Status:    domtimer.StatusRunning,
		StartedAt: start,
		Duration:  25 * time.Minute,
		Pauses: []domtimer.PauseInterval{
			{PausedAt: start.Add(2 * time.Minute), ResumedAt: resume},
		},
		LastChange: resume,
	}
	if err := store.Commit(ctx, domtimer.Facts{StartedAt: start}, want, nil); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	got, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if got.Status != want.Status || !got.StartedAt.Equal(want.StartedAt) || got.Duration != want.Duration {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if len(got.Pauses) != 1 || !got.Pauses[0].PausedAt.Equal(want.Pauses[0].PausedAt) ||
		!got.Pauses[0].ResumedAt.Equal(want.Pauses[0].ResumedAt) {
		t.Fatalf("pauses = %+v, want %+v", got.Pauses, want.Pauses)
	}
	if !got.LastChange.Equal(want.LastChange) {
		t.Fatalf("last change = %v, want %v", got.LastChange, want.LastChange)
	}
}

package timer

import (
	"context"
	"errors"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

// Store is the port for the single-row sessions table. Snapshot returns
// the current facts (ErrNotFound when the row is missing). Commit CASes
// the row: the update matches only on the previous facts' status and
// last change; a stale commit fails with ErrCompareFailed instead of
// overwriting newer truth. Every event mirrors into log_entries within
// the same transaction.
type Store interface {
	Snapshot(ctx context.Context) (domtimer.Facts, error)
	Commit(ctx context.Context, prev, next domtimer.Facts, events []domtimer.Event) error
}

var (
	ErrNotFound      = errors.New("adapter: timer session not found")
	ErrCompareFailed = errors.New("adapter: timer session changed under us")
)

package recordings

import (
	fe "FlightStrips/pkg/events/frontend"
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type blockingArchiveStore struct {
	mu      sync.Mutex
	release chan struct{}
	written []string
}

func (s *blockingArchiveStore) recordOperational(_ context.Context, _ int32, kind fe.EventType, event Event) error {
	<-s.release
	s.mu.Lock()
	defer s.mu.Unlock()
	s.written = append(s.written, string(kind)+"@"+time.UnixMilli(event.Time).UTC().Format(time.RFC3339))
	return nil
}

func (s *blockingArchiveStore) RecordBoardAdmission(_ context.Context, _ int32, owner string) error {
	<-s.release
	s.mu.Lock()
	defer s.mu.Unlock()
	s.written = append(s.written, "board:"+owner)
	return nil
}

func (s *blockingArchiveStore) RecordPeriodicSnapshots(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.written = append(s.written, "periodic")
	return nil
}

func TestArchiverTakesPeriodicSnapshots(t *testing.T) {
	store := &blockingArchiveStore{release: make(chan struct{})}
	archiver := newArchiver(store, 1)
	archiver.snapshotEvery = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() { archiver.Run(ctx); close(finished) }()
	require.Eventually(t, func() bool {
		store.mu.Lock()
		defer store.mu.Unlock()
		return len(store.written) >= 2
	}, 2*time.Second, time.Millisecond)
	cancel()
	<-finished
}

func TestArchiverNeverBlocksPublishersAndKeepsOrder(t *testing.T) {
	store := &blockingArchiveStore{release: make(chan struct{})}
	archiver := newArchiver(store, 2)
	archiver.snapshotEvery = 0
	accepted := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	archiver.now = func() time.Time { return accepted }

	done := make(chan struct{})
	go func() {
		// The database is stalled: these calls must still return immediately,
		// and the third job overflows the two-slot queue instead of blocking.
		require.NoError(t, archiver.BoardAdmission(context.Background(), 42, "1234567"))
		require.NoError(t, archiver.Accepted(context.Background(), 42, fe.MarkedEvent{Callsign: "SAS1", Marked: true}))
		require.NoError(t, archiver.Accepted(context.Background(), 42, fe.MarkedEvent{Callsign: "SAS2", Marked: true}))
		// Non-operational messages never reach the queue.
		require.NoError(t, archiver.Accepted(context.Background(), 42, rawMessage{kind: fe.Token, payload: `{"token":"x"}`}))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("publisher blocked on recording archive")
	}
	require.Equal(t, uint64(1), archiver.Dropped())
	// The two queued jobs count as pending from their acceptance time; the
	// dropped one never will be written.
	oldest, queued := archiver.OldestQueued()
	require.True(t, queued)
	require.Equal(t, accepted.UnixMilli(), oldest)

	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() { archiver.Run(ctx); close(finished) }()
	// Accepted time is captured at publish, not when the stalled write runs.
	archiver.now = func() time.Time { return accepted.Add(time.Hour) }
	close(store.release)
	cancel()
	<-finished
	require.Equal(t, []string{"board:1234567", "marked@2026-12-14T18:00:00Z"}, store.written)
	_, queued = archiver.OldestQueued()
	require.False(t, queued, "every queued job was written")
}

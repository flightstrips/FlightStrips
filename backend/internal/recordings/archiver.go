package recordings

import (
	fe "FlightStrips/pkg/events/frontend"
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultArchiveQueue bounds archival work waiting behind a slow database.
const DefaultArchiveQueue = 4096

// PeriodicSnapshotInterval spaces the board snapshots taken while a
// controller is recording, which bound the work of a backward seek.
const PeriodicSnapshotInterval = 10 * time.Minute

type archiveJob struct {
	session int32
	kind    fe.EventType
	event   Event
	owner   string
	board   bool
}

type archiveStore interface {
	recordOperational(context.Context, int32, fe.EventType, Event) error
	RecordBoardAdmission(context.Context, int32, string) error
	RecordPeriodicSnapshots(context.Context) error
}

// Archiver keeps recording writes off the live publish path. Events are
// captured (time, sanitized payload) when the hub accepts them and written in
// order by one worker, so journal rows and board snapshots keep their relative
// order. When the database falls behind and the queue fills, archival work is
// dropped and logged: live strip sync never waits on recordings.
type Archiver struct {
	store   archiveStore
	jobs    chan archiveJob
	now     func() time.Time
	dropped atomic.Uint64
	// queued holds the acceptance times (Unix ms) of jobs in the queue or
	// being written, in queue order. The worker removes the first after each
	// write.
	queueMu sync.Mutex
	queued  []int64
	// snapshotEvery is the periodic snapshot interval; zero disables it.
	snapshotEvery time.Duration
}

func NewArchiver(store *Store, capacity int) *Archiver {
	return newArchiver(store, capacity)
}

func newArchiver(store archiveStore, capacity int) *Archiver {
	if capacity <= 0 {
		capacity = DefaultArchiveQueue
	}
	return &Archiver{store: store, jobs: make(chan archiveJob, capacity), now: time.Now, snapshotEvery: PeriodicSnapshotInterval}
}

// Accepted matches the frontend hub's recording sink. It never blocks.
func (a *Archiver) Accepted(_ context.Context, session int32, message fe.OutgoingMessage) error {
	// enqueue stamps the acceptance time; the event's own time is replaced there.
	event, ok := OperationalEvent(message, time.Time{})
	if !ok {
		return nil
	}
	a.enqueue(archiveJob{session: session, kind: message.GetType(), event: event})
	return nil
}

// BoardAdmission matches the frontend hub's snapshot sink. It never blocks.
func (a *Archiver) BoardAdmission(_ context.Context, session int32, owner string) error {
	a.enqueue(archiveJob{session: session, owner: owner, board: true})
	return nil
}

// enqueue stamps the job's acceptance time while holding queueMu. A live read
// takes its clock reading before it looks at the queue under the same lock, so
// a job that is not queued at that look is either written already or stamped
// at or after that reading.
func (a *Archiver) enqueue(job archiveJob) {
	// The send never blocks, so holding the lock keeps queued in queue order.
	a.queueMu.Lock()
	acceptedAt := a.now().UnixMilli()
	if !job.board {
		job.event.Time = acceptedAt
	}
	select {
	case a.jobs <- job:
		a.queued = append(a.queued, acceptedAt)
		a.queueMu.Unlock()
	default:
		a.queueMu.Unlock()
		// Log outside the lock: a full queue must not serialise every publish
		// behind logging I/O.
		total := a.dropped.Add(1)
		slog.Error("Recording archive queue full; dropped archival work", "session", job.session, "board", job.board, "dropped_total", total)
	}
}

// OldestQueued returns when the oldest job not yet written was accepted.
func (a *Archiver) OldestQueued() (int64, bool) {
	a.queueMu.Lock()
	defer a.queueMu.Unlock()
	if len(a.queued) == 0 {
		return 0, false
	}
	return a.queued[0], true
}

func (a *Archiver) written() {
	a.queueMu.Lock()
	defer a.queueMu.Unlock()
	if len(a.queued) > 0 {
		a.queued = a.queued[1:]
	}
}

// Dropped reports how much archival work was discarded because the queue was full.
func (a *Archiver) Dropped() uint64 { return a.dropped.Load() }

// Run writes queued work until ctx ends, then drains what is already queued.
// Periodic snapshots run on this worker too, so they keep their order relative
// to journal writes and never touch the live publish path.
func (a *Archiver) Run(ctx context.Context) {
	var periodic <-chan time.Time
	if a.snapshotEvery > 0 {
		ticker := time.NewTicker(a.snapshotEvery)
		defer ticker.Stop()
		periodic = ticker.C
	}
	for {
		select {
		case job := <-a.jobs:
			a.write(context.Background(), job)
		case <-periodic:
			if err := a.store.RecordPeriodicSnapshots(ctx); err != nil && ctx.Err() == nil {
				slog.Error("Failed to record periodic board snapshots", "error", err)
			}
		case <-ctx.Done():
			for {
				select {
				case job := <-a.jobs:
					a.write(context.Background(), job)
				default:
					return
				}
			}
		}
	}
}

func (a *Archiver) write(ctx context.Context, job archiveJob) {
	var err error
	if job.board {
		err = a.store.RecordBoardAdmission(ctx, job.session, job.owner)
	} else {
		err = a.store.recordOperational(ctx, job.session, job.kind, job.event)
	}
	a.written()
	if err != nil {
		slog.Error("Failed to archive controller activity", "session", job.session, "board", job.board, "error", err)
	}
}

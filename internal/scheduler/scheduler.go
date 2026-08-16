// Package scheduler runs the platform's background automation: periodic
// timeout sweeps that auto-reassign stuck tasks and flag overdue events, plus
// optional state snapshots for durability. It is driven by real time tickers
// and shuts down cleanly on context cancellation.
package scheduler

import (
	"context"
	"time"

	"github.com/qilian/patrol/internal/service"
	"github.com/qilian/patrol/internal/store"
)

// Scheduler periodically sweeps for timed-out tasks/events and snapshots state.
type Scheduler struct {
	svc              *service.Service
	store            *store.Store
	sweepInterval    time.Duration
	snapshotInterval time.Duration
	snapshotPath     string
}

// Option configures the scheduler.
type Option func(*Scheduler)

// WithSnapshots enables periodic snapshots to the given path/interval.
func WithSnapshots(path string, interval time.Duration) Option {
	return func(s *Scheduler) {
		s.snapshotPath = path
		s.snapshotInterval = interval
	}
}

// New constructs a scheduler. sweepInterval must be positive.
func New(svc *service.Service, st *store.Store, sweepInterval time.Duration, opts ...Option) *Scheduler {
	if sweepInterval <= 0 {
		sweepInterval = time.Minute
	}
	s := &Scheduler{svc: svc, store: st, sweepInterval: sweepInterval}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Start launches the background loops. It returns immediately; the loops run
// until ctx is cancelled.
func (s *Scheduler) Start(ctx context.Context) {
	// The timeout automation is platform-wide, so it is detached from the
	// caller's cancellation and keeps its own root lifetime.
	go s.runSweeps(context.WithoutCancel(ctx))
	if s.snapshotInterval > 0 && s.snapshotPath != "" {
		go s.runSnapshots(ctx)
	}
}

func (s *Scheduler) runSweeps(ctx context.Context) {
	t := time.NewTicker(s.sweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.svc.SweepTimeouts()
		}
	}
}

func (s *Scheduler) runSnapshots(ctx context.Context) {
	t := time.NewTicker(s.snapshotInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = s.store.SaveTo(s.snapshotPath)
		}
	}
}

// SnapshotNow forces an immediate snapshot (used on graceful shutdown).
func (s *Scheduler) SnapshotNow() error {
	if s.snapshotPath == "" {
		return nil
	}
	return s.store.SaveTo(s.snapshotPath)
}

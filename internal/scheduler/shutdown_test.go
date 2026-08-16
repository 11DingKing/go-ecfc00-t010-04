package scheduler

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/qilian/patrol/internal/domain"
	"github.com/qilian/patrol/internal/service"
	"github.com/qilian/patrol/internal/store"
)

// shutdownEnv wires a store, service and an overdue task so any sweep that runs
// produces an observable reassignment plus a chief notification.
type shutdownEnv struct {
	clk    *schedClock
	store  *store.Store
	svc    *service.Service
	taskID string
}

func newShutdownEnv(t *testing.T) *shutdownEnv {
	t.Helper()
	clk := &schedClock{t: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}
	st := store.New()
	svc := service.New(st, clk)
	g, err := svc.CreateGrid("北沟", 38.0, 100.0, 1000)
	if err != nil {
		t.Fatalf("create grid: %v", err)
	}
	task, err := svc.DispatchTask(g.ID, nil)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	// Push the clock past the two-hour confirmation window so the task is ripe
	// for automatic reassignment on the very next sweep.
	clk.advance(2*time.Hour + time.Minute)
	return &shutdownEnv{clk: clk, store: st, svc: svc, taskID: task.ID}
}

func (e *shutdownEnv) sweepHappened() bool {
	if len(e.svc.Notifications()) > 0 {
		return true
	}
	tk, err := e.store.GetTask(e.taskID)
	return err == nil && tk.Status != domain.TaskDispatched
}

// TestSchedulerStopsSweepingAfterShutdown covers platform shutdown: once the
// lifetime context handed to Start is cancelled, no further timeout sweep may
// run, so no task gets reassigned and no chief notice is produced afterwards.
func TestSchedulerStopsSweepingAfterShutdown(t *testing.T) {
	e := newShutdownEnv(t)
	sch := New(e.svc, e.store, 100*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	sch.Start(ctx)
	// Shut down well before the first tick would fire.
	time.Sleep(20 * time.Millisecond)
	cancel()

	// Give several sweep intervals a chance to elapse.
	time.Sleep(700 * time.Millisecond)

	if e.sweepHappened() {
		tk, _ := e.store.GetTask(e.taskID)
		t.Fatalf("a sweep ran after shutdown: task status = %s, notifications = %+v",
			tk.Status, e.svc.Notifications())
	}
}

// TestSchedulerSweepsWhileRunning pins the positive path: while the platform is
// up, the sweep does reassign a task whose confirmation window elapsed.
func TestSchedulerSweepsWhileRunning(t *testing.T) {
	e := newShutdownEnv(t)
	sch := New(e.svc, e.store, 15*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sch.Start(ctx)

	waitFor(t, 2*time.Second, func() bool {
		for _, n := range e.svc.Notifications() {
			if n.Kind == domain.NotifyReassign {
				return true
			}
		}
		return false
	})
	tk, _ := e.store.GetTask(e.taskID)
	if tk.Status != domain.TaskReassigned {
		t.Fatalf("task status = %s, want %s", tk.Status, domain.TaskReassigned)
	}
}

// TestSchedulerStopsSweepingAfterShutdownWithSnapshots covers the same shutdown
// with periodic snapshots enabled: both background loops must come to rest, so
// the snapshot file stops changing and no further sweep work is performed.
func TestSchedulerStopsSweepingAfterShutdownWithSnapshots(t *testing.T) {
	e := newShutdownEnv(t)
	path := t.TempDir() + "/snap.json"
	sch := New(e.svc, e.store, 100*time.Millisecond, WithSnapshots(path, 30*time.Millisecond))

	ctx, cancel := context.WithCancel(context.Background())
	sch.Start(ctx)

	waitFor(t, 2*time.Second, func() bool { return fileExists(path) })
	cancel()

	// Let any in-flight snapshot finish, then take a reference reading.
	time.Sleep(150 * time.Millisecond)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat snapshot: %v", err)
	}

	time.Sleep(700 * time.Millisecond)

	after, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat snapshot: %v", err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("snapshot file kept being rewritten after shutdown: %v -> %v",
			before.ModTime(), after.ModTime())
	}
	if e.sweepHappened() {
		tk, _ := e.store.GetTask(e.taskID)
		t.Fatalf("a sweep ran after shutdown: task status = %s, notifications = %+v",
			tk.Status, e.svc.Notifications())
	}
}

// TestSchedulerDoesNotSweepForAnAlreadyCancelledContext covers a scheduler that
// is started with a context that is already cancelled.
func TestSchedulerDoesNotSweepForAnAlreadyCancelledContext(t *testing.T) {
	e := newShutdownEnv(t)
	sch := New(e.svc, e.store, 50*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sch.Start(ctx)

	time.Sleep(400 * time.Millisecond)

	if e.sweepHappened() {
		tk, _ := e.store.GetTask(e.taskID)
		t.Fatalf("a sweep ran for an already cancelled context: task status = %s, notifications = %+v",
			tk.Status, e.svc.Notifications())
	}
}

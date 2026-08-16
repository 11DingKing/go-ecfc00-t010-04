package scheduler

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/qilian/patrol/internal/domain"
	"github.com/qilian/patrol/internal/service"
	"github.com/qilian/patrol/internal/store"
)

type schedClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *schedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *schedClock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

func (c *schedClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// waitFor repeatedly checks cond until it returns true or the deadline elapses.
func waitFor(t *testing.T, deadline time.Duration, cond func() bool) {
	t.Helper()
	end := time.Now().Add(deadline)
	for time.Now().Before(end) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition not met within %v", deadline)
}

func TestSchedulerAutoReassigns(t *testing.T) {
	clk := &schedClock{t: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}
	st := store.New()
	svc := service.New(st, clk)
	sch := New(svc, st, 15*time.Millisecond)

	g, _ := svc.CreateGrid("北沟", 38.0, 100.0, 1000)
	task, _ := svc.DispatchTask(g.ID, nil)

	ctx, cancel := context.WithCancel(context.Background())
	sch.Start(ctx)
	defer cancel()

	// Advance past the 2h confirm window; the scheduler should reassign.
	clk.advance(2*time.Hour + time.Minute)

	// The notification is added after the task transition, so waiting for it
	// also guarantees the task has been reassigned.
	waitFor(t, time.Second, func() bool {
		for _, n := range svc.Notifications() {
			if n.Kind == domain.NotifyReassign {
				return true
			}
		}
		return false
	})

	tk, _ := st.GetTask(task.ID)
	if tk.Status != domain.TaskReassigned {
		t.Fatalf("expected reassigned task, got %s", tk.Status)
	}
}

func TestSchedulerSnapshotsAndShutdown(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/snap.json"
	clk := &schedClock{t: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}
	st := store.New()
	svc := service.New(st, clk)
	sch := New(svc, st, 15*time.Millisecond, WithSnapshots(path, 20*time.Millisecond))

	g, _ := svc.CreateGrid("北沟", 38.0, 100.0, 1000)

	ctx, cancel := context.WithCancel(context.Background())
	sch.Start(ctx)

	waitFor(t, time.Second, func() bool {
		return fileExists(path)
	})

	cancel()
	// SnapshotNow persists current state on shutdown.
	st.PutTask(domain.Task{ID: "t9", GridID: g.ID, Status: domain.TaskDispatched})
	if err := sch.SnapshotNow(); err != nil {
		t.Fatalf("snapshot now: %v", err)
	}

	// Restoring into a fresh store should recover the grid and task.
	st2 := store.New()
	if err := st2.LoadFrom(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	if got, _ := st2.GetGrid(g.ID); got.Name != "北沟" {
		t.Fatalf("grid not restored: %+v", got)
	}
	if tk, _ := st2.GetTask("t9"); tk.GridID != g.ID {
		t.Fatalf("task not restored: %+v", tk)
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

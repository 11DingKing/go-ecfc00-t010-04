package service

import (
	"sync"
	"testing"
	"time"

	"github.com/qilian/patrol/internal/domain"
	"github.com/qilian/patrol/internal/store"
)

// fakeClock returns a mutable time.
type fakeClock struct{ t time.Time }

func (f *fakeClock) Now() time.Time          { return f.t }
func (f *fakeClock) advance(d time.Duration) { f.t = f.t.Add(d) }

func newSvc(t *testing.T) (*Service, *fakeClock) {
	t.Helper()
	clk := &fakeClock{t: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}
	return New(store.New(), clk), clk
}

func grid(t *testing.T, s *Service) domain.Grid {
	t.Helper()
	g, err := s.CreateGrid("北沟", 38.0, 100.0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestServiceDispatchConfirmComplete(t *testing.T) {
	s, clk := newSvc(t)
	g := grid(t, s)
	route := []domain.RoutePoint{{Lat: 38.0, Lng: 100.0, Seq: 1}, {Lat: 38.001, Lng: 100.001, Seq: 2}}
	task, err := s.DispatchTask(g.ID, route)
	if err != nil {
		t.Fatal(err)
	}
	// Second dispatch on the same active grid must be rejected.
	if _, err := s.DispatchTask(g.ID, route); err != ErrGridBusy {
		t.Fatalf("expected ErrGridBusy, got %v", err)
	}
	// Confirm outside the two-hour window fails.
	clk.advance(2*time.Hour + time.Minute)
	if _, err := s.ConfirmTask(task.ID, "o1"); err != ErrConfirmExpired {
		t.Fatalf("expected ErrConfirmExpired, got %v", err)
	}
}

func TestServiceConfirmClaimRace(t *testing.T) {
	s, _ := newSvc(t)
	g := grid(t, s)
	task, _ := s.DispatchTask(g.ID, nil)
	var wg sync.WaitGroup
	var success, denied int
	var mu sync.Mutex
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.ConfirmTask(task.ID, "officer")
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				success++
			} else {
				// Latecomers are rolled back either because the grid was
				// claimed (ErrGridClaimed) or the task already moved on
				// (ErrInvalidTransition) - both are valid denials.
				denied++
			}
		}(i)
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("expected exactly one claimer, got %d", success)
	}
	if success+denied != 20 {
		t.Fatalf("expected all 20 resolved, got %d", success+denied)
	}
}

func TestServiceTaskLifecycle(t *testing.T) {
	s, _ := newSvc(t)
	g := grid(t, s)
	route := []domain.RoutePoint{{Lat: 38.0, Lng: 100.0, Seq: 1}}
	task, _ := s.DispatchTask(g.ID, route)
	if _, err := s.StartTask(task.ID, "o1"); err == nil {
		t.Fatal("should not start before confirm")
	}
	if _, err := s.ConfirmTask(task.ID, "o1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartTask(task.ID, "o2"); err != ErrNotClaimer {
		t.Fatalf("wrong officer should fail, got %v", err)
	}
	if _, err := s.StartTask(task.ID, "o1"); err != nil {
		t.Fatal(err)
	}
	// Wrong officer cannot complete.
	if _, err := s.CompleteTask(task.ID, "o2"); err != ErrNotClaimer {
		t.Fatalf("expected ErrNotClaimer, got %v", err)
	}
	t2, err := s.CompleteTask(task.ID, "o1")
	if err != nil {
		t.Fatal(err)
	}
	if t2.Status != domain.TaskCompleted {
		t.Fatalf("expected completed, got %s", t2.Status)
	}
	// Grid freed after completion: a new dispatch should succeed.
	if _, err := s.DispatchTask(g.ID, route); err != nil {
		t.Fatalf("grid should be free after completion: %v", err)
	}
}

func TestServiceCheckInAndTrack(t *testing.T) {
	s, _ := newSvc(t)
	g := grid(t, s)
	route := []domain.RoutePoint{{Lat: 38.0, Lng: 100.0, Seq: 1}}
	task, _ := s.DispatchTask(g.ID, route)
	s.ConfirmTask(task.ID, "o1")
	s.StartTask(task.ID, "o1")
	s.RegisterTerminal("ter1", "o1")
	if err := s.CheckIn("ter1", task.ID, 1, 38.0, 100.0); err != nil {
		t.Fatalf("check-in: %v", err)
	}
	if err := s.CheckIn("ter1", task.ID, 99, 38.0, 100.0); err != ErrUnknownPoint {
		t.Fatalf("unknown point should fail, got %v", err)
	}
	// Out-of-grid check-in is rejected.
	if err := s.CheckIn("ter1", task.ID, 1, 39.0, 101.0); err != ErrOutOfGrid {
		t.Fatalf("out of grid should fail, got %v", err)
	}
	// Real-time track; far point flagged pending verification.
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	pts := []domain.TrackPoint{
		{Lat: 38.0, Lng: 100.0, Timestamp: base},
		{Lat: 38.1, Lng: 100.1, Timestamp: base.Add(1 * time.Minute)}, // far
	}
	added, err := s.UploadTrack("ter1", task.ID, pts)
	if err != nil || added != 2 {
		t.Fatalf("upload: added=%d err=%v", added, err)
	}
	tr, _ := s.store.GetTrajectory("ter1", task.ID)
	if !tr.Points[1].PendingVerify {
		t.Fatal("far point should be flagged pending verify")
	}
}

func TestServiceReplayIdempotent(t *testing.T) {
	s, _ := newSvc(t)
	g := grid(t, s)
	route := []domain.RoutePoint{{Lat: 38.0, Lng: 100.0, Seq: 1}}
	task, _ := s.DispatchTask(g.ID, route)
	s.ConfirmTask(task.ID, "o1")
	s.StartTask(task.ID, "o1")
	s.RegisterTerminal("ter1", "o1")
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	offline := []domain.TrackPoint{
		{Lat: 38.0, Lng: 100.0, Timestamp: base},
		{Lat: 38.001, Lng: 100.001, Timestamp: base.Add(10 * time.Minute)},
		{Lat: 38.002, Lng: 100.002, Timestamp: base.Add(20 * time.Minute)},
	}
	n, _ := s.ReplayTrack("ter1", task.ID, offline)
	if n != 3 {
		t.Fatalf("expected 3 replayed, got %d", n)
	}
	// Replaying the same timestamps must not duplicate (first-wins).
	n, _ = s.ReplayTrack("ter1", task.ID, offline)
	if n != 0 {
		t.Fatalf("expected 0 added on re-replay, got %d", n)
	}
	tr, _ := s.store.GetTrajectory("ter1", task.ID)
	if len(tr.Points) != 3 {
		t.Fatalf("expected 3 points, got %d", len(tr.Points))
	}
	for _, p := range tr.Points {
		if !p.Offline {
			t.Fatal("replayed points should be marked offline")
		}
	}
}

func TestServiceEventDedupConcurrent(t *testing.T) {
	s, _ := newSvc(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ids := map[string]bool{}
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ev, err := s.ReportEvent(domain.EventFire, 38.0, 100.0, "photo", "officer")
			if err != nil {
				t.Errorf("report: %v", err)
			}
			mu.Lock()
			ids[ev.ID] = true
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if len(ids) != 1 {
		t.Fatalf("concurrent duplicate reports should merge into 1 event, got %d", len(ids))
	}
	// A distant, different-type report creates its own event.
	ev2, _ := s.ReportEvent(domain.EventPoaching, 39.0, 101.0, "p", "o2")
	if ev2.Type != domain.EventPoaching {
		t.Fatalf("expected separate poaching event, got %s", ev2.Type)
	}
	if got := len(s.ListEvents()); got != 2 {
		t.Fatalf("expected 2 events, got %d", got)
	}
}

func TestServiceEventClosedLoop(t *testing.T) {
	s, clk := newSvc(t)
	ev, _ := s.ReportEvent(domain.EventFire, 38.0, 100.0, "p", "o1")
	// Reviewed within 30 minutes.
	if _, err := s.ReviewEvent(ev.ID, "chief"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AssignEvent(ev.ID, "chief", "handler1"); err != nil {
		t.Fatal(err)
	}
	// Resolve within 4 hours: on time.
	clk.advance(2 * time.Hour)
	res, err := s.ResolveEvent(ev.ID, "handler1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != domain.EventResolved || res.Overdue {
		t.Fatalf("expected resolved on time, got %s overdue=%v", res.Status, res.Overdue)
	}
}

func TestServiceSweepAutoReassignAndOverdue(t *testing.T) {
	s, clk := newSvc(t)
	g := grid(t, s)
	task, _ := s.DispatchTask(g.ID, nil)
	s.RegisterTerminal("ter1", "o1")
	s.ConfirmTask(task.ID, "o1")
	s.StartTask(task.ID, "o1")
	// Terminal goes silent for over an hour.
	clk.advance(90 * time.Minute)
	res := s.SweepTimeouts()
	if res.ReassignedTasks != 1 {
		t.Fatalf("expected 1 reassigned task, got %d", res.ReassignedTasks)
	}
	t2, _ := s.store.GetTask(task.ID)
	if t2.Status != domain.TaskReassigned {
		t.Fatalf("expected reassigned, got %s", t2.Status)
	}
	// Grid should be released.
	gg, _ := s.store.GetGrid(g.ID)
	if gg.ActiveOfficer != "" {
		t.Fatalf("grid should be released, got %q", gg.ActiveOfficer)
	}
	if ns := s.Notifications(); len(ns) != 1 || ns[0].Kind != domain.NotifyLostTerminal {
		t.Fatalf("expected lost-terminal notification, got %+v", ns)
	}
	// An event past review deadline is flagged overdue.
	ev, _ := s.ReportEvent(domain.EventPoaching, 38.0, 100.0, "p", "o1")
	clk.advance(31 * time.Minute)
	res = s.SweepTimeouts()
	if res.OverdueEvents != 1 {
		t.Fatalf("expected 1 overdue event, got %d", res.OverdueEvents)
	}
	got, _ := s.store.GetEvent(ev.ID)
	if !got.Overdue {
		t.Fatal("event should be flagged overdue")
	}
	// Sweeping again is idempotent (no duplicate notifications).
	before := len(s.Notifications())
	s.SweepTimeouts()
	if len(s.Notifications()) != before {
		t.Fatalf("re-sweep should not duplicate notifications: %d vs %d", len(s.Notifications()), before)
	}
}

func TestServiceConfirmTimeoutReassign(t *testing.T) {
	s, clk := newSvc(t)
	g := grid(t, s)
	task, _ := s.DispatchTask(g.ID, nil)
	clk.advance(2*time.Hour + 5*time.Minute)
	res := s.SweepTimeouts()
	if res.ReassignedTasks != 1 {
		t.Fatalf("expected reassign on confirm timeout, got %d", res.ReassignedTasks)
	}
	t2, _ := s.store.GetTask(task.ID)
	if t2.Status != domain.TaskReassigned {
		t.Fatalf("expected reassigned, got %s", t2.Status)
	}
}

func TestServiceAssessmentReport(t *testing.T) {
	s, clk := newSvc(t)
	g := grid(t, s)
	route := []domain.RoutePoint{{Lat: 38.0, Lng: 100.0, Seq: 1}, {Lat: 38.001, Lng: 100.001, Seq: 2}}
	task, _ := s.DispatchTask(g.ID, route)
	s.ConfirmTask(task.ID, "o1")
	s.StartTask(task.ID, "o1")
	s.RegisterTerminal("ter1", "o1")
	s.CheckIn("ter1", task.ID, 1, 38.0, 100.0)
	base := clk.Now()
	s.UploadTrack("ter1", task.ID, []domain.TrackPoint{
		{Lat: 38.0, Lng: 100.0, Timestamp: base},
		{Lat: 38.001, Lng: 100.001, Timestamp: base.Add(5 * time.Minute)},
	})
	s.CompleteTask(task.ID, "o1")
	// Event assigned+resolved on time within the same month.
	ev, _ := s.ReportEvent(domain.EventDamage, 38.0, 100.0, "p", "o1")
	s.ReviewEvent(ev.ID, "chief")
	s.AssignEvent(ev.ID, "chief", "handler")
	clk.advance(1 * time.Hour)
	s.ResolveEvent(ev.ID, "handler")

	rep := s.AssessmentReport(2026, 3)
	if len(rep.Officers) == 0 {
		t.Fatal("expected at least one officer in report")
	}
	var found bool
	for _, a := range rep.Officers {
		if a.OfficerID == "o1" {
			found = true
			if a.TasksCompleted != 1 {
				t.Fatalf("expected 1 completed task, got %d", a.TasksCompleted)
			}
			if a.ArrivalRate != 0.5 {
				t.Fatalf("expected 0.5 arrival rate, got %.2f", a.ArrivalRate)
			}
		}
	}
	if !found {
		t.Fatal("officer o1 missing from report")
	}
	if rep.OverallDisposalOnTime != 1.0 {
		t.Fatalf("expected 1.0 on-time disposal, got %.2f", rep.OverallDisposalOnTime)
	}
}

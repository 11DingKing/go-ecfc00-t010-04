package domain

import (
	"testing"
	"time"
)

func TestHaversineMeters(t *testing.T) {
	// Same point is zero distance.
	if d := HaversineMeters(38.0, 100.0, 38.0, 100.0); d > 0.01 {
		t.Fatalf("expected 0 distance, got %.2f", d)
	}
	// A known reference: ~1 degree of latitude is ~111km.
	d := HaversineMeters(38.0, 100.0, 39.0, 100.0)
	if d < 110000 || d > 112000 {
		t.Fatalf("expected ~111km for 1deg latitude, got %.1f", d)
	}
}

func TestGridContainsAndOutOfBounds(t *testing.T) {
	g := Grid{ID: "g1", CenterLat: 38.0, CenterLng: 100.0, RadiusMeters: 1000}
	if !g.Contains(38.0, 100.0) {
		t.Fatal("center must be contained")
	}
	// ~500m north of center: inside radius, not out of bounds.
	if !g.Contains(38.0045, 100.0) {
		t.Fatal("point within radius should be contained")
	}
	// Far away: out of bounds (beyond radius + 500m tolerance).
	if !g.OutOfBounds(38.05, 100.05) {
		t.Fatal("far point should be out of bounds")
	}
}

func TestTaskTransition(t *testing.T) {
	task := Task{ID: "t1", Status: TaskDispatched}
	if err := task.Transition(TaskConfirmed); err != nil {
		t.Fatalf("dispatched->confirmed: %v", err)
	}
	if err := task.Transition(TaskInProgress); err != nil {
		t.Fatalf("confirmed->in_progress: %v", err)
	}
	if err := task.Transition(TaskCompleted); err != nil {
		t.Fatalf("in_progress->completed: %v", err)
	}
	// Terminal state cannot transition further.
	if err := task.Transition(TaskConfirmed); err != ErrInvalidTransition {
		t.Fatalf("completed should be terminal, got %v", err)
	}
	// Illegal forward jump.
	bad := Task{ID: "t2", Status: TaskDispatched}
	if err := bad.Transition(TaskCompleted); err != ErrInvalidTransition {
		t.Fatalf("dispatched->completed should fail, got %v", err)
	}
}

func TestTaskConfirmOverdue(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	task := Task{ID: "t1", Status: TaskDispatched, DispatchedAt: now}
	if task.ConfirmOverdue(now.Add(1 * time.Hour)) {
		t.Fatal("within window should not be overdue")
	}
	if !task.ConfirmOverdue(now.Add(2*time.Hour + time.Minute)) {
		t.Fatal("past 2h window should be overdue")
	}
	if task.ConfirmDeadline() != now.Add(2*time.Hour) {
		t.Fatalf("unexpected deadline %v", task.ConfirmDeadline())
	}
}

func TestTaskArrivalRate(t *testing.T) {
	task := Task{
		Route: []RoutePoint{{Seq: 1}, {Seq: 2}, {Seq: 3}, {Seq: 4}},
		CheckIns: []CheckIn{
			{PointSeq: 1}, {PointSeq: 1}, {PointSeq: 3},
		},
	}
	if r := task.ArrivalRate(); r != 0.5 {
		t.Fatalf("expected 0.5 arrival rate, got %.2f", r)
	}
}

func TestEventTransition(t *testing.T) {
	e := Event{ID: "e1", Status: EventReported}
	if err := e.Transition(EventReviewed); err != nil {
		t.Fatalf("reported->reviewed: %v", err)
	}
	if err := e.Transition(EventAssigned); err != nil {
		t.Fatalf("reviewed->assigned: %v", err)
	}
	if err := e.Transition(EventResolved); err != nil {
		t.Fatalf("assigned->resolved: %v", err)
	}
	if err := e.Transition(EventReported); err != ErrInvalidTransition {
		t.Fatalf("resolved is terminal, got %v", err)
	}
}

func TestEventOverdue(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	reported := Event{Status: EventReported, ReportedAt: now}
	if reported.ReviewOverdue(now.Add(15 * time.Minute)) {
		t.Fatal("within 30m should not be overdue")
	}
	if !reported.ReviewOverdue(now.Add(31 * time.Minute)) {
		t.Fatal("past 30m should be overdue")
	}
	assigned := Event{Status: EventAssigned, ReportedAt: now, AssignedAt: now}
	if !assigned.DisposeOverdue(now.Add(4*time.Hour + time.Minute)) {
		t.Fatal("past 4h should be overdue")
	}
}

func TestEventDuplicateAndMerge(t *testing.T) {
	a := Event{Type: EventFire, Lat: 38.0, Lng: 100.0, ReportedBy: "o1"}
	b := Event{Type: EventFire, Lat: 38.0001, Lng: 100.0001, ReportedBy: "o2"}
	if !a.IsDuplicate(b) {
		t.Fatal("nearby same-type events should be duplicates")
	}
	c := Event{Type: EventPoaching, Lat: 38.0001, Lng: 100.0001}
	if a.IsDuplicate(c) {
		t.Fatal("different types should not duplicate")
	}
	d := Event{Type: EventFire, Lat: 38.5, Lng: 100.5}
	if a.IsDuplicate(d) {
		t.Fatal("distant events should not duplicate")
	}
	a.Merge(b)
	if len(a.MergedFrom) != 1 || a.MergedFrom[0] != "o2" {
		t.Fatalf("merge should record reporter o2, got %v", a.MergedFrom)
	}
}

func TestTrajectoryOfflineGapAndCompleteness(t *testing.T) {
	grid := Grid{CenterLat: 38.0, CenterLng: 100.0, RadiusMeters: 1000}
	route := []RoutePoint{
		{Lat: 38.0, Lng: 100.0, Seq: 1},
		{Lat: 38.001, Lng: 100.001, Seq: 2},
		{Lat: 38.002, Lng: 100.002, Seq: 3},
	}
	base := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	tr := Trajectory{TaskID: "t1"}
	tr.Append(TrackPoint{Lat: 38.0, Lng: 100.0, Timestamp: base})
	tr.Append(TrackPoint{Lat: 38.001, Lng: 100.001, Timestamp: base.Add(20 * time.Minute)})
	// Gap of 2 hours -> offline violation.
	tr.Append(TrackPoint{Lat: 38.002, Lng: 100.002, Timestamp: base.Add(2*time.Hour + 20*time.Minute)})
	tr.DetectOfflineGap()
	if !tr.OfflineViolation {
		t.Fatal("expected offline violation for >1h gap")
	}
	if c := tr.Completeness(grid, route); c != 1.0 {
		t.Fatalf("expected full completeness, got %.2f", c)
	}
	// Points should be ordered by timestamp regardless of append order.
	tr2 := Trajectory{}
	tr2.Append(TrackPoint{Timestamp: base.Add(20 * time.Minute)})
	tr2.Append(TrackPoint{Timestamp: base})
	if !tr2.Points[0].Timestamp.Equal(base) {
		t.Fatal("append must keep points time-ordered")
	}
}

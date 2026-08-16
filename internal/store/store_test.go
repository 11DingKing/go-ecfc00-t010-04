package store

import (
	"sync"
	"testing"
	"time"

	"github.com/qilian/patrol/internal/domain"
)

func TestStoreGridClaim(t *testing.T) {
	s := New()
	s.PutGrid(domain.Grid{ID: "g1", RadiusMeters: 1000})
	ok, err := s.ClaimGrid("g1", "o1", "t1")
	if err != nil || !ok {
		t.Fatalf("first claim should succeed: ok=%v err=%v", ok, err)
	}
	// Second claim on the same grid must fail (first-come-first-served).
	ok, err = s.ClaimGrid("g1", "o2", "t2")
	if err != nil || ok {
		t.Fatalf("second claim should be rejected: ok=%v err=%v", ok, err)
	}
	g, _ := s.GetGrid("g1")
	if g.ActiveOfficer != "o1" {
		t.Fatalf("grid should still be held by o1, got %q", g.ActiveOfficer)
	}
	s.ReleaseGrid("g1")
	ok, _ = s.ClaimGrid("g1", "o3", "t3")
	if !ok {
		t.Fatal("claim after release should succeed")
	}
}

func TestStoreConcurrentClaim(t *testing.T) {
	s := New()
	s.PutGrid(domain.Grid{ID: "g1", RadiusMeters: 1000})
	var wg sync.WaitGroup
	var successes, failures int
	var mu sync.Mutex
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ok, _ := s.ClaimGrid("g1", "officer", "t")
			mu.Lock()
			defer mu.Unlock()
			if ok {
				successes++
			} else {
				failures++
			}
		}(i)
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("expected exactly 1 successful claim, got %d", successes)
	}
	if failures != 49 {
		t.Fatalf("expected 49 failures, got %d", failures)
	}
}

func TestStoreUpdateTask(t *testing.T) {
	s := New()
	s.PutTask(domain.Task{ID: "t1", Status: domain.TaskDispatched})
	err := s.UpdateTask("t1", func(t *domain.Task) error {
		return t.Transition(domain.TaskConfirmed)
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	got, _ := s.GetTask("t1")
	if got.Status != domain.TaskConfirmed {
		t.Fatalf("status not updated, got %s", got.Status)
	}
	if got.Version != 1 {
		t.Fatalf("expected version 1, got %d", got.Version)
	}
	if err := s.UpdateTask("missing", func(t *domain.Task) error { return nil }); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestStoreEventDedup(t *testing.T) {
	s := New()
	s.PutEvent(domain.Event{
		ID: "e1", Type: domain.EventFire, Lat: 38.0, Lng: 100.0,
		ReportedBy: "o1", Status: domain.EventReported,
	})
	dup, ok := s.FindDuplicateEvent(domain.EventFire, 38.0001, 100.0001)
	if !ok {
		t.Fatal("should find duplicate event")
	}
	if dup.ID != "e1" {
		t.Fatalf("wrong duplicate %s", dup.ID)
	}
	if _, ok := s.FindDuplicateEvent(domain.EventPoaching, 38.0, 100.0); ok {
		t.Fatal("different type should not be a duplicate")
	}
}

func TestStoreTrackIdempotentReplay(t *testing.T) {
	s := New()
	base := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	p := domain.TrackPoint{Lat: 38.0, Lng: 100.0, Timestamp: base}
	added, _ := s.AppendTrack("ter1", "t1", p)
	if !added {
		t.Fatal("first append should add")
	}
	// Replay of the same timestamp must be ignored (first-wins).
	added, _ = s.AppendTrack("ter1", "t1", p)
	if added {
		t.Fatal("duplicate timestamp should be ignored")
	}
	tr, _ := s.GetTrajectory("ter1", "t1")
	if len(tr.Points) != 1 {
		t.Fatalf("expected 1 point, got %d", len(tr.Points))
	}
	// A later point appends and re-sorts.
	added, _ = s.AppendTrack("ter1", "t1", domain.TrackPoint{
		Lat: 38.001, Lng: 100.001, Timestamp: base.Add(-10 * time.Minute),
	})
	if !added {
		t.Fatal("earlier point should append")
	}
	tr, _ = s.GetTrajectory("ter1", "t1")
	if !tr.Points[0].Timestamp.Before(tr.Points[1].Timestamp) {
		t.Fatal("points must be time-ordered")
	}
}

func TestStoreSnapshotRestore(t *testing.T) {
	s := New()
	s.PutGrid(domain.Grid{ID: "g1", RadiusMeters: 1000})
	s.PutTask(domain.Task{ID: "t1", GridID: "g1", Status: domain.TaskDispatched})
	s.PutEvent(domain.Event{ID: "e1", Type: domain.EventFire, Status: domain.EventReported})
	s.AppendTrack("ter1", "t1", domain.TrackPoint{Lat: 38, Lng: 100, Timestamp: time.Now()})
	s.AddNotification(domain.Notification{ID: "n1", Kind: domain.NotifyReassign})

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	s2 := New()
	if err := s2.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if g, _ := s2.GetGrid("g1"); g.RadiusMeters != 1000 {
		t.Fatalf("grid not restored: %+v", g)
	}
	if tk, _ := s2.GetTask("t1"); tk.GridID != "g1" {
		t.Fatalf("task not restored: %+v", tk)
	}
	if e, _ := s2.GetEvent("e1"); e.Type != domain.EventFire {
		t.Fatalf("event not restored: %+v", e)
	}
	if tr, _ := s2.GetTrajectory("ter1", "t1"); len(tr.Points) != 1 {
		t.Fatalf("trajectory not restored: %d points", len(tr.Points))
	}
	if ns := s2.ListNotifications(); len(ns) != 1 || ns[0].ID != "n1" {
		t.Fatalf("notification not restored: %+v", ns)
	}
}

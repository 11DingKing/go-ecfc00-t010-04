// Package service implements the application layer of the patrol platform: it
// orchestrates domain state transitions, enforces business rules and concurrency
// boundaries, and drives the failure-recovery automation that the scheduler
// invokes periodically.
package service

import (
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/qilian/patrol/internal/domain"
	"github.com/qilian/patrol/internal/store"
)

// Clock abstracts time so tests can drive timeouts deterministically.
type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// Sentinel business errors.
var (
	ErrGridBusy       = errors.New("grid already has an active task this slot")
	ErrConfirmExpired = errors.New("task confirmation window expired")
	ErrGridClaimed    = errors.New("grid already claimed by another officer")
	ErrOutOfGrid      = errors.New("location outside grid")
	ErrUnknownPoint   = errors.New("unknown route point")
	ErrNotClaimer     = errors.New("officer is not the task claimer")
)

// Service wires a store with a clock and an ID generator.
type Service struct {
	store *store.Store
	clock Clock
	id    uint64
}

// New creates a service backed by the given store. A nil clock uses wall time.
func New(s *store.Store, clock Clock) *Service {
	if clock == nil {
		clock = realClock{}
	}
	return &Service{store: s, clock: clock}
}

func (s *Service) now() time.Time { return s.clock.Now() }

// ClockNow exposes the service clock for callers that need the current time.
func (s *Service) ClockNow() time.Time { return s.clock.Now() }

func (s *Service) nextID(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, atomic.AddUint64(&s.id, 1))
}

// --- Grids ---

// CreateGrid registers a new patrol grid.
func (s *Service) CreateGrid(name string, lat, lng, radius float64) (domain.Grid, error) {
	if radius <= 0 {
		return domain.Grid{}, errors.New("radius must be positive")
	}
	g := domain.Grid{ID: s.nextID("grid"), Name: name, CenterLat: lat, CenterLng: lng, RadiusMeters: radius}
	s.store.PutGrid(g)
	return g, nil
}

// ListGrids returns all grids.
func (s *Service) ListGrids() []domain.Grid { return s.store.ListGrids() }

// --- Tasks ---

// DispatchTask creates a task order for a grid. A grid may hold at most one
// active task per time slot, so a second dispatch is rejected.
func (s *Service) DispatchTask(gridID string, route []domain.RoutePoint) (domain.Task, error) {
	g, err := s.store.GetGrid(gridID)
	if err != nil {
		return domain.Task{}, err
	}
	for _, t := range s.store.TasksByGrid(gridID) {
		if isActive(t.Status) {
			return domain.Task{}, ErrGridBusy
		}
	}
	_ = g
	task := domain.Task{
		ID:           s.nextID("task"),
		GridID:       gridID,
		Status:       domain.TaskDispatched,
		DispatchedAt: s.now(),
		Route:        route,
	}
	s.store.PutTask(task)
	return task, nil
}

// ConfirmTask is the claim step: an officer confirms a dispatched task within the
// two-hour window. The grid is locked first-come-first-served; a latecomer whose
// grid was already claimed is rolled back with ErrGridClaimed.
func (s *Service) ConfirmTask(taskID, officerID string) (domain.Task, error) {
	task, err := s.store.GetTask(taskID)
	if err != nil {
		return domain.Task{}, err
	}
	if task.Status != domain.TaskDispatched {
		return domain.Task{}, domain.ErrInvalidTransition
	}
	if task.ConfirmOverdue(s.now()) {
		return domain.Task{}, ErrConfirmExpired
	}
	ok, err := s.store.ClaimGrid(task.GridID, officerID, taskID)
	if err != nil {
		return domain.Task{}, err
	}
	if !ok {
		return domain.Task{}, ErrGridClaimed
	}
	if err := s.store.UpdateTask(taskID, func(t *domain.Task) error {
		if err := t.Transition(domain.TaskConfirmed); err != nil {
			return err
		}
		t.OfficerID = officerID
		t.ConfirmedAt = s.now()
		return nil
	}); err != nil {
		s.store.ReleaseGrid(task.GridID)
		return domain.Task{}, err
	}
	return s.store.GetTask(taskID)
}

// StartTask begins patrol on a confirmed task.
func (s *Service) StartTask(taskID, officerID string) (domain.Task, error) {
	return s.mutateTask(taskID, officerID, func(t *domain.Task) error {
		if err := t.Transition(domain.TaskInProgress); err != nil {
			return err
		}
		t.StartedAt = s.now()
		return nil
	})
}

// CompleteTask closes out a task in progress.
func (s *Service) CompleteTask(taskID, officerID string) (domain.Task, error) {
	t, err := s.mutateTask(taskID, officerID, func(t *domain.Task) error {
		if err := t.Transition(domain.TaskCompleted); err != nil {
			return err
		}
		t.CompletedAt = s.now()
		return nil
	})
	if err != nil {
		return domain.Task{}, err
	}
	// Completing the task frees the grid for the next slot.
	s.store.ReleaseGrid(t.GridID)
	return t, nil
}

func (s *Service) mutateTask(taskID, officerID string, fn func(*domain.Task) error) (domain.Task, error) {
	var out domain.Task
	err := s.store.UpdateTask(taskID, func(t *domain.Task) error {
		if t.OfficerID != "" && t.OfficerID != officerID {
			return ErrNotClaimer
		}
		if err := fn(t); err != nil {
			return err
		}
		out = *t
		return nil
	})
	return out, err
}

func isActive(st domain.TaskStatus) bool {
	switch st {
	case domain.TaskDispatched, domain.TaskConfirmed, domain.TaskInProgress:
		return true
	}
	return false
}

// --- Terminals ---

// RegisterTerminal binds a device to an officer.
func (s *Service) RegisterTerminal(terminalID, officerID string) (domain.Terminal, error) {
	term := domain.Terminal{ID: terminalID, OfficerID: officerID, Online: true, LastSeenAt: s.now()}
	s.store.PutTerminal(term)
	return term, nil
}

// Heartbeat marks a terminal live at the current time.
func (s *Service) Heartbeat(terminalID string) (domain.Terminal, error) {
	now := s.now()
	if err := s.store.UpdateTerminal(terminalID, func(t *domain.Terminal) error {
		t.Online = true
		t.LastSeenAt = now
		return nil
	}); err != nil {
		return domain.Terminal{}, err
	}
	return s.store.GetTerminal(terminalID)
}

func (s *Service) touchTerminal(terminalID string) {
	now := s.now()
	_ = s.store.UpdateTerminal(terminalID, func(t *domain.Terminal) error {
		t.Online = true
		t.LastSeenAt = now
		return nil
	})
}

// --- Patrol: check-in, track, replay ---

// CheckIn records an officer arriving at a route vertex.
func (s *Service) CheckIn(terminalID, taskID string, pointSeq int, lat, lng float64) error {
	task, err := s.store.GetTask(taskID)
	if err != nil {
		return err
	}
	if task.OfficerID == "" {
		return ErrNotClaimer
	}
	grid, err := s.store.GetGrid(task.GridID)
	if err != nil {
		return err
	}
	if !grid.Contains(lat, lng) {
		return ErrOutOfGrid
	}
	found := false
	for _, rp := range task.Route {
		if rp.Seq == pointSeq {
			found = true
			break
		}
	}
	if !found {
		return ErrUnknownPoint
	}
	s.touchTerminal(terminalID)
	return s.store.UpdateTask(taskID, func(t *domain.Task) error {
		t.CheckIns = append(t.CheckIns, domain.CheckIn{PointSeq: pointSeq, Lat: lat, Lng: lng, At: s.now()})
		return nil
	})
}

// UploadTrack ingests real-time position samples. Samples beyond the grid plus
// 500m tolerance are flagged pending verification.
func (s *Service) UploadTrack(terminalID, taskID string, points []domain.TrackPoint) (int, error) {
	task, err := s.store.GetTask(taskID)
	if err != nil {
		return 0, err
	}
	grid, _ := s.store.GetGrid(task.GridID)
	added := 0
	for i := range points {
		p := points[i]
		p.Offline = false
		if (grid != domain.Grid{}) && grid.OutOfBounds(p.Lat, p.Lng) {
			p.PendingVerify = true
		}
		ok, _ := s.store.AppendTrack(terminalID, taskID, p)
		if ok {
			added++
		}
	}
	s.touchTerminal(terminalID)
	return added, nil
}

// ReplayTrack ingests points buffered while the terminal was offline. Points
// are inserted in timestamp order and duplicates (same timestamp) are dropped
// so the first successful server record wins, as required for recovery.
func (s *Service) ReplayTrack(terminalID, taskID string, points []domain.TrackPoint) (int, error) {
	task, err := s.store.GetTask(taskID)
	if err != nil {
		return 0, err
	}
	if task.Status == domain.TaskCancelled {
		return 0, errors.New("cannot replay a cancelled task")
	}
	added := 0
	for i := range points {
		p := points[i]
		p.Offline = true
		ok, _ := s.store.AppendTrack(terminalID, taskID, p)
		if ok {
			added++
		}
	}
	// Recovery restores connectivity.
	s.touchTerminal(terminalID)
	return added, nil
}

// --- Events ---

// ReportEvent creates an abnormal event or merges a simultaneous duplicate.
func (s *Service) ReportEvent(typ domain.EventType, lat, lng float64, photoRef, officerID string) (domain.Event, error) {
	candidate := domain.Event{
		ID:         s.nextID("evt"),
		Type:       typ,
		Lat:        lat,
		Lng:        lng,
		PhotoRef:   photoRef,
		ReportedBy: officerID,
		ReportedAt: s.now(),
		Status:     domain.EventReported,
	}
	ev, _ := s.store.CreateOrMergeEvent(candidate)
	return ev, nil
}

// ReviewEvent advances a reported event to reviewed. Past the 30-minute window
// the event is still reviewed but flagged overdue and the chief is notified.
func (s *Service) ReviewEvent(eventID, chiefID string) (domain.Event, error) {
	now := s.now()
	if err := s.store.UpdateEvent(eventID, func(e *domain.Event) error {
		if err := e.Transition(domain.EventReviewed); err != nil {
			return err
		}
		e.ReviewedAt = now
		e.ReviewedBy = chiefID
		if e.ReviewOverdue(now) {
			e.Overdue = true
		}
		return nil
	}); err != nil {
		return domain.Event{}, err
	}
	return s.store.GetEvent(eventID)
}

// AssignEvent designates a handler for a reviewed event.
func (s *Service) AssignEvent(eventID, chiefID, handlerID string) (domain.Event, error) {
	now := s.now()
	if err := s.store.UpdateEvent(eventID, func(e *domain.Event) error {
		if err := e.Transition(domain.EventAssigned); err != nil {
			return err
		}
		e.AssignedTo = handlerID
		e.AssignedAt = now
		return nil
	}); err != nil {
		return domain.Event{}, err
	}
	return s.store.GetEvent(eventID)
}

// ResolveEvent closes an assigned event. Past the 4-hour window it is still
// resolved but flagged overdue.
func (s *Service) ResolveEvent(eventID, handlerID string) (domain.Event, error) {
	now := s.now()
	if err := s.store.UpdateEvent(eventID, func(e *domain.Event) error {
		if err := e.Transition(domain.EventResolved); err != nil {
			return err
		}
		e.ResolvedAt = now
		if e.DisposeOverdue(now) {
			e.Overdue = true
		}
		return nil
	}); err != nil {
		return domain.Event{}, err
	}
	_ = handlerID
	return s.store.GetEvent(eventID)
}

// ListEvents returns all events ordered by report time.
func (s *Service) ListEvents() []domain.Event { return s.store.ListEvents() }

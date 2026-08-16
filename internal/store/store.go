// Package store is the persistence layer for the patrol platform. It is a
// thread-safe in-memory repository with atomic compare-and-update helpers and
// JSON snapshot/restore so state can survive a process restart.
package store

import (
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/qilian/patrol/internal/domain"
)

// ErrNotFound is returned when an entity does not exist.
var ErrNotFound = errors.New("entity not found")

// Store holds all aggregate roots. All access is guarded by a single RWMutex;
// mutation helpers perform read-modify-write under the write lock so that
// concurrent claim/dispatch/dedup operations remain consistent.
type Store struct {
	mu            sync.RWMutex
	grids         map[string]*domain.Grid
	tasks         map[string]*domain.Task
	events        map[string]*domain.Event
	terminals     map[string]*domain.Terminal
	trajectories  map[string]*domain.Trajectory
	notifications []*domain.Notification
}

// New constructs an empty store.
func New() *Store {
	return &Store{
		grids:        make(map[string]*domain.Grid),
		tasks:        make(map[string]*domain.Task),
		events:       make(map[string]*domain.Event),
		terminals:    make(map[string]*domain.Terminal),
		trajectories: make(map[string]*domain.Trajectory),
	}
}

// --- Grids ---

func (s *Store) PutGrid(g domain.Grid) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.grids[g.ID] = &g
}

func (s *Store) GetGrid(id string) (domain.Grid, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	g, ok := s.grids[id]
	if !ok {
		return domain.Grid{}, ErrNotFound
	}
	return *g, nil
}

func (s *Store) ListGrids() []domain.Grid {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Grid, 0, len(s.grids))
	for _, g := range s.grids {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ClaimGrid atomically assigns a grid to an officer for the current time slot.
// It returns true when the claim succeeds (grid was free) and false when the
// grid was already held by another officer, implementing first-come-first-served.
func (s *Store) ClaimGrid(gridID, officerID, taskID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.grids[gridID]
	if !ok {
		return false, ErrNotFound
	}
	if g.ActiveOfficer != "" {
		return false, nil
	}
	g.ActiveOfficer = officerID
	g.ActiveTaskID = taskID
	return true, nil
}

// ReleaseGrid clears the active officer for a grid.
func (s *Store) ReleaseGrid(gridID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if g, ok := s.grids[gridID]; ok {
		g.ActiveOfficer = ""
		g.ActiveTaskID = ""
	}
}

// --- Tasks ---

func (s *Store) PutTask(t domain.Task) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[t.ID] = &t
}

func (s *Store) GetTask(id string) (domain.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tasks[id]
	if !ok {
		return domain.Task{}, ErrNotFound
	}
	return *t, nil
}

// UpdateTask performs an atomic read-modify-write on a task. fn receives a
// mutable copy; if it returns nil the copy (with bumped version) is stored.
func (s *Store) UpdateTask(id string, fn func(*domain.Task) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return ErrNotFound
	}
	clone := *t
	if err := fn(&clone); err != nil {
		return err
	}
	clone.Version = t.Version + 1
	s.tasks[id] = &clone
	return nil
}

func (s *Store) ListTasks() []domain.Task {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Store) TasksByGrid(gridID string) []domain.Task {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []domain.Task
	for _, t := range s.tasks {
		if t.GridID == gridID {
			out = append(out, *t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DispatchedAt.Before(out[j].DispatchedAt) })
	return out
}

// --- Events ---

func (s *Store) PutEvent(e domain.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events[e.ID] = &e
}

func (s *Store) GetEvent(id string) (domain.Event, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.events[id]
	if !ok {
		return domain.Event{}, ErrNotFound
	}
	return *e, nil
}

func (s *Store) UpdateEvent(id string, fn func(*domain.Event) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.events[id]
	if !ok {
		return ErrNotFound
	}
	clone := *e
	if err := fn(&clone); err != nil {
		return err
	}
	s.events[id] = &clone
	return nil
}

func (s *Store) ListEvents() []domain.Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Event, 0, len(s.events))
	for _, e := range s.events {
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ReportedAt.Before(out[j].ReportedAt) })
	return out
}

// FindDuplicateEvent returns an existing reported event that matches the given
// type and is within the de-duplication radius, so simultaneous reports can be
// merged. The scan is performed under the read lock.
func (s *Store) FindDuplicateEvent(typ domain.EventType, lat, lng float64) (*domain.Event, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, e := range s.events {
		if e.Status == domain.EventReported && e.IsDuplicate(domain.Event{Type: typ, Lat: lat, Lng: lng}) {
			c := *e
			return &c, true
		}
	}
	return nil, false
}

// --- Terminals ---

func (s *Store) PutTerminal(t domain.Terminal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.terminals[t.ID] = &t
}

func (s *Store) GetTerminal(id string) (domain.Terminal, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.terminals[id]
	if !ok {
		return domain.Terminal{}, ErrNotFound
	}
	return *t, nil
}

func (s *Store) UpdateTerminal(id string, fn func(*domain.Terminal) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.terminals[id]
	if !ok {
		return ErrNotFound
	}
	clone := *t
	if err := fn(&clone); err != nil {
		return err
	}
	s.terminals[id] = &clone
	return nil
}

func (s *Store) ListTerminals() []domain.Terminal {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Terminal, 0, len(s.terminals))
	for _, t := range s.terminals {
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// --- Trajectories ---

// TrajectoryKey is the storage key for a terminal/task trajectory.
func TrajectoryKey(terminalID, taskID string) string {
	return terminalID + ":" + taskID
}

// AppendTrack adds a point to a trajectory, creating it if necessary. It
// returns whether the point's timestamp collided with an existing point; on
// collision the existing record wins (idempotent replay).
func (s *Store) AppendTrack(terminalID, taskID string, p domain.TrackPoint) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := TrajectoryKey(terminalID, taskID)
	tr, ok := s.trajectories[key]
	if !ok {
		tr = &domain.Trajectory{TerminalID: terminalID, TaskID: taskID}
		s.trajectories[key] = tr
	}
	// Idempotency: a point with the same timestamp is the first-wins conflict
	// case for offline replay, so it is silently dropped.
	for _, ex := range tr.Points {
		if ex.Timestamp.Equal(p.Timestamp) {
			return false, nil
		}
	}
	tr.Points = append(tr.Points, p)
	sort.Slice(tr.Points, func(i, j int) bool {
		return tr.Points[i].Timestamp.Before(tr.Points[j].Timestamp)
	})
	tr.DetectOfflineGap()
	return true, nil
}

func (s *Store) GetTrajectory(terminalID, taskID string) (domain.Trajectory, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tr, ok := s.trajectories[TrajectoryKey(terminalID, taskID)]
	if !ok {
		return domain.Trajectory{}, ErrNotFound
	}
	return *tr, nil
}

// --- Notifications ---

func (s *Store) AddNotification(n domain.Notification) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notifications = append(s.notifications, &n)
}

func (s *Store) ListNotifications() []domain.Notification {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Notification, 0, len(s.notifications))
	for _, n := range s.notifications {
		out = append(out, *n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// Stamp returns a timestamp helper, kept on the store so tests can share it.
func (s *Store) Stamp(t time.Time) time.Time { return t }

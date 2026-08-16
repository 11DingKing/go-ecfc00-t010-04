package store

import (
	"encoding/json"
	"os"
	"sort"

	"github.com/qilian/patrol/internal/domain"
)

// snapshot is the JSON representation of the whole store. Maps do not survive
// JSON round-trip for non-stringless keys reliably, so we marshal ordered
// slices and rebuild the maps on restore.
type snapshot struct {
	Grids         []domain.Grid         `json:"grids"`
	Tasks         []domain.Task         `json:"tasks"`
	Events        []domain.Event        `json:"events"`
	Terminals     []domain.Terminal     `json:"terminals"`
	Trajectories  []domain.Trajectory   `json:"trajectories"`
	Notifications []domain.Notification `json:"notifications"`
}

// Snapshot serializes the entire store state to JSON bytes.
func (s *Store) Snapshot() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snap := snapshot{
		Grids:         make([]domain.Grid, 0, len(s.grids)),
		Tasks:         make([]domain.Task, 0, len(s.tasks)),
		Events:        make([]domain.Event, 0, len(s.events)),
		Terminals:     make([]domain.Terminal, 0, len(s.terminals)),
		Trajectories:  make([]domain.Trajectory, 0, len(s.trajectories)),
		Notifications: make([]domain.Notification, 0, len(s.notifications)),
	}
	for _, g := range s.grids {
		snap.Grids = append(snap.Grids, *g)
	}
	for _, t := range s.tasks {
		snap.Tasks = append(snap.Tasks, *t)
	}
	for _, e := range s.events {
		snap.Events = append(snap.Events, *e)
	}
	for _, tr := range s.terminals {
		snap.Terminals = append(snap.Terminals, *tr)
	}
	for _, tr := range s.trajectories {
		snap.Trajectories = append(snap.Trajectories, *tr)
	}
	for _, n := range s.notifications {
		snap.Notifications = append(snap.Notifications, *n)
	}
	return json.MarshalIndent(snap, "", "  ")
}

// Restore replaces the store state from JSON bytes produced by Snapshot.
func (s *Store) Restore(data []byte) error {
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.grids = make(map[string]*domain.Grid, len(snap.Grids))
	for i := range snap.Grids {
		g := snap.Grids[i]
		s.grids[g.ID] = &g
	}
	s.tasks = make(map[string]*domain.Task, len(snap.Tasks))
	for i := range snap.Tasks {
		t := snap.Tasks[i]
		s.tasks[t.ID] = &t
	}
	s.events = make(map[string]*domain.Event, len(snap.Events))
	for i := range snap.Events {
		e := snap.Events[i]
		s.events[e.ID] = &e
	}
	s.terminals = make(map[string]*domain.Terminal, len(snap.Terminals))
	for i := range snap.Terminals {
		t := snap.Terminals[i]
		s.terminals[t.ID] = &t
	}
	s.trajectories = make(map[string]*domain.Trajectory, len(snap.Trajectories))
	for i := range snap.Trajectories {
		tr := snap.Trajectories[i]
		sort.Slice(tr.Points, func(a, b int) bool {
			return tr.Points[a].Timestamp.Before(tr.Points[b].Timestamp)
		})
		s.trajectories[TrajectoryKey(tr.TerminalID, tr.TaskID)] = &tr
	}
	s.notifications = make([]*domain.Notification, 0, len(snap.Notifications))
	for i := range snap.Notifications {
		n := snap.Notifications[i]
		s.notifications = append(s.notifications, &n)
	}
	return nil
}

// SaveTo writes a snapshot to a file path, creating or truncating it.
func (s *Store) SaveTo(path string) error {
	data, err := s.Snapshot()
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// LoadFrom reads a snapshot from a file path and restores state. A missing
// file is treated as an empty store so the service boots cleanly on first run.
func (s *Store) LoadFrom(path string) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.Restore(data)
}

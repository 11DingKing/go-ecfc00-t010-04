package domain

import (
	"errors"
	"time"
)

// TaskStatus enumerates the life-cycle of a patrol task order.
type TaskStatus string

const (
	TaskDispatched TaskStatus = "dispatched"
	TaskConfirmed  TaskStatus = "confirmed"
	TaskInProgress TaskStatus = "in_progress"
	TaskCompleted  TaskStatus = "completed"
	TaskReassigned TaskStatus = "reassigned"
	TaskCancelled  TaskStatus = "cancelled"
)

// Business time limits.
const (
	TaskConfirmTimeout    = 2 * time.Hour
	TerminalLostThreshold = 1 * time.Hour
)

// ErrInvalidTransition is returned when a state move is not permitted.
var ErrInvalidTransition = errors.New("invalid state transition")

// RoutePoint is a vertex of a preset patrol route.
type RoutePoint struct {
	Lat float64
	Lng float64
	Seq int
}

// CheckIn records that an officer arrived at a route vertex.
type CheckIn struct {
	PointSeq int
	Lat      float64
	Lng      float64
	At       time.Time
}

// Task is a patrol task order dispatched for a grid.
type Task struct {
	ID           string
	GridID       string
	OfficerID    string
	Status       TaskStatus
	DispatchedAt time.Time
	ConfirmedAt  time.Time
	StartedAt    time.Time
	CompletedAt  time.Time
	Route        []RoutePoint
	CheckIns     []CheckIn
	Version      int
}

// terminal returns true for terminal statuses that no longer transition.
func (Task) terminal(s TaskStatus) bool {
	return s == TaskCompleted || s == TaskReassigned || s == TaskCancelled
}

// Transition validates and applies a status change.
func (t *Task) Transition(next TaskStatus) error {
	if t.terminal(t.Status) {
		return ErrInvalidTransition
	}
	allowed := map[TaskStatus][]TaskStatus{
		TaskDispatched: {TaskConfirmed, TaskReassigned, TaskCancelled},
		TaskConfirmed:  {TaskInProgress, TaskReassigned, TaskCancelled},
		TaskInProgress: {TaskCompleted, TaskReassigned, TaskCancelled},
	}
	for _, s := range allowed[t.Status] {
		if s == next {
			t.Status = next
			return nil
		}
	}
	return ErrInvalidTransition
}

// ConfirmDeadline is the latest moment a dispatched task may be confirmed.
func (t Task) ConfirmDeadline() time.Time {
	return t.DispatchedAt.Add(TaskConfirmTimeout)
}

// ConfirmOverdue reports whether the confirmation window has elapsed.
func (t Task) ConfirmOverdue(now time.Time) bool {
	return t.Status == TaskDispatched && now.After(t.ConfirmDeadline())
}

// ArrivalRate is the fraction of route vertices the officer checked in at.
func (t Task) ArrivalRate() float64 {
	if len(t.Route) == 0 {
		return 0
	}
	seen := make(map[int]bool, len(t.Route))
	for _, c := range t.CheckIns {
		seen[c.PointSeq] = true
	}
	return float64(len(seen)) / float64(len(t.Route))
}

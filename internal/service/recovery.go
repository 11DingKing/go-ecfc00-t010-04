package service

import (
	"fmt"
	"time"

	"github.com/qilian/patrol/internal/domain"
)

// SweepResult tallies the work performed by a single timeout sweep.
type SweepResult struct {
	ReassignedTasks int
	OverdueEvents   int
	Notifications   int
}

// SweepTimeouts is the recovery pass run by the scheduler. It auto-reassigns
// tasks whose confirmation window elapsed or whose terminal went silent, and
// flags events past their review/disposal deadlines, notifying the chief.
func (s *Service) SweepTimeouts() SweepResult {
	now := s.now()
	var res SweepResult

	for _, t := range s.store.ListTasks() {
		switch {
		case t.Status == domain.TaskDispatched && t.ConfirmOverdue(now):
			s.autoReassign(t, "task confirm timeout", domain.NotifyReassign)
			res.ReassignedTasks++
			res.Notifications++
		case isActive(t.Status) && s.officerLost(t.OfficerID, now):
			s.autoReassign(t, "terminal lost contact", domain.NotifyLostTerminal)
			res.ReassignedTasks++
			res.Notifications++
		}
	}

	for _, e := range s.store.ListEvents() {
		switch {
		case e.Status == domain.EventReported && e.ReviewOverdue(now) && !e.Overdue:
			s.flagOverdue(e, domain.NotifyReviewOverdue, "event review overdue")
			res.OverdueEvents++
			res.Notifications++
		case (e.Status == domain.EventAssigned || e.Status == domain.EventReviewed) && e.DisposeOverdue(now) && !e.Overdue:
			s.flagOverdue(e, domain.NotifyDisposeOverdue, "event disposal overdue")
			res.OverdueEvents++
			res.Notifications++
		}
	}
	return res
}

// autoReassign releases the grid and transitions the task to reassigned, then
// notifies the chief so the task can be re-dispatched.
func (s *Service) autoReassign(t domain.Task, reason string, kind domain.NotificationKind) {
	grid, _ := s.store.GetGrid(t.GridID)
	if grid.ActiveTaskID == t.ID {
		s.store.ReleaseGrid(t.GridID)
	}
	_ = s.store.UpdateTask(t.ID, func(tk *domain.Task) error {
		// Transition is a no-op for already-terminal tasks.
		_ = tk.Transition(domain.TaskReassigned)
		return nil
	})
	s.store.AddNotification(domain.Notification{
		ID:      s.nextID("note"),
		Kind:    kind,
		Subject: fmt.Sprintf("task %s grid %s", t.ID, t.GridID),
		Detail:  reason,
		At:      s.now(),
	})
}

func (s *Service) flagOverdue(e domain.Event, kind domain.NotificationKind, reason string) {
	_ = s.store.UpdateEvent(e.ID, func(ev *domain.Event) error {
		ev.Overdue = true
		return nil
	})
	s.store.AddNotification(domain.Notification{
		ID:      s.nextID("note"),
		Kind:    kind,
		Subject: fmt.Sprintf("event %s", e.ID),
		Detail:  reason,
		At:      s.now(),
	})
}

// officerLost reports whether the officer's terminal has been unreachable past
// the one-hour threshold.
func (s *Service) officerLost(officerID string, now time.Time) bool {
	if officerID == "" {
		return false
	}
	for _, term := range s.store.ListTerminals() {
		if term.OfficerID == officerID {
			return term.Lost(now)
		}
	}
	return false
}

// Notifications returns chief-facing notices.
func (s *Service) Notifications() []domain.Notification { return s.store.ListNotifications() }

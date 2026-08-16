package domain

import "time"

// EventType classifies an abnormal event.
type EventType string

const (
	EventFire     EventType = "fire"
	EventPoaching EventType = "poaching"
	EventDamage   EventType = "damage"
)

// EventStatus enumerates the closed-loop life-cycle of an abnormal event.
type EventStatus string

const (
	EventReported EventStatus = "reported"
	EventReviewed EventStatus = "reviewed"
	EventAssigned EventStatus = "assigned"
	EventResolved EventStatus = "resolved"
)

// Business time limits for the event closed loop.
const (
	EventReviewTimeout  = 30 * time.Minute
	EventDisposeTimeout = 4 * time.Hour
	// EventDedupMeters is the radius within which two simultaneous reports of
	// the same type are considered duplicates and merged.
	EventDedupMeters = 200.0
)

// Event is an abnormal occurrence (fire, poaching, damage) reported by an
// officer and closed through chief review, assignment and resolution.
type Event struct {
	ID         string
	Type       EventType
	Lat        float64
	Lng        float64
	PhotoRef   string
	ReportedBy string
	ReportedAt time.Time
	Status     EventStatus
	ReviewedAt time.Time
	ReviewedBy string
	AssignedTo string
	AssignedAt time.Time
	ResolvedAt time.Time
	Overdue    bool
	MergedFrom []string
}

// Transition validates and applies a status change.
func (e *Event) Transition(next EventStatus) error {
	allowed := map[EventStatus][]EventStatus{
		EventReported: {EventReviewed},
		EventReviewed: {EventAssigned},
		EventAssigned: {EventResolved},
	}
	for _, s := range allowed[e.Status] {
		if s == next {
			e.Status = next
			return nil
		}
	}
	return ErrInvalidTransition
}

// ReviewDeadline is the latest moment a reported event may be reviewed.
func (e Event) ReviewDeadline() time.Time {
	return e.ReportedAt.Add(EventReviewTimeout)
}

// DisposeDeadline is the latest moment an assigned event may be resolved.
func (e Event) DisposeDeadline() time.Time {
	base := e.AssignedAt
	if base.IsZero() {
		base = e.ReportedAt
	}
	return base.Add(EventDisposeTimeout)
}

// ReviewOverdue reports whether the 30-minute review window has elapsed.
func (e Event) ReviewOverdue(now time.Time) bool {
	return e.Status == EventReported && now.After(e.ReviewDeadline())
}

// DisposeOverdue reports whether the 4-hour disposal window has elapsed.
func (e Event) DisposeOverdue(now time.Time) bool {
	return (e.Status == EventAssigned || e.Status == EventReviewed) &&
		now.After(e.DisposeDeadline())
}

// IsDuplicate reports whether two events of the same type are close enough in
// space to be merged into a single record.
func (e Event) IsDuplicate(other Event) bool {
	if e.Type != other.Type {
		return false
	}
	return HaversineMeters(e.Lat, e.Lng, other.Lat, other.Lng) <= EventDedupMeters
}

// Merge folds another report into this event, recording its reporter.
func (e *Event) Merge(other Event) {
	if other.ReportedBy != "" && other.ReportedBy != e.ReportedBy {
		e.MergedFrom = append(e.MergedFrom, other.ReportedBy)
	}
}

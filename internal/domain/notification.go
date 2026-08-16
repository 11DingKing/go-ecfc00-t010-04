package domain

import "time"

// NotificationKind classifies a notice sent to the station chief.
type NotificationKind string

const (
	NotifyReassign       NotificationKind = "reassign"
	NotifyReviewOverdue  NotificationKind = "review_overdue"
	NotifyDisposeOverdue NotificationKind = "dispose_overdue"
	NotifyLostTerminal   NotificationKind = "lost_terminal"
)

// Notification is a chief-facing notice produced by the automation rules.
type Notification struct {
	ID           string
	Kind         NotificationKind
	Subject      string
	Detail       string
	At           time.Time
	Acknowledged bool
}

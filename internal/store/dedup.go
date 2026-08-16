package store

import "github.com/qilian/patrol/internal/domain"

// CreateOrMergeEvent atomically inserts an event or merges it into an existing
// reported duplicate. It returns the canonical event and true when a new event
// was created, or false when the report was merged into an existing record.
// Performing the lookup-and-insert under the write lock guarantees that two
// officers reporting the same incident simultaneously collapse to one event.
func (s *Store) CreateOrMergeEvent(candidate domain.Event) (domain.Event, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ex := range s.events {
		if ex.Status == domain.EventReported && ex.IsDuplicate(candidate) {
			ex.Merge(candidate)
			return *ex, false
		}
	}
	cp := candidate
	s.events[candidate.ID] = &cp
	return cp, true
}

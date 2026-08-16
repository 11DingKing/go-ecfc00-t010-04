package domain

import (
	"sort"
	"time"
)

// Terminal is a patrol officer's device; it tracks liveness and buffers an
// offline cache of trajectory points until connectivity is restored.
type Terminal struct {
	ID         string
	OfficerID  string
	Online     bool
	LastSeenAt time.Time
}

// Lost reports whether the terminal has been unreachable past the threshold.
func (t Terminal) Lost(now time.Time) bool {
	if t.LastSeenAt.IsZero() {
		return false
	}
	return now.Sub(t.LastSeenAt) > TerminalLostThreshold
}

// TrackPoint is a single position sample.
type TrackPoint struct {
	Lat           float64
	Lng           float64
	Timestamp     time.Time
	Offline       bool // recorded while disconnected
	PendingVerify bool // beyond grid bounds, pending verification
}

// Trajectory is the ordered set of points recorded for a terminal/task pair.
type Trajectory struct {
	TerminalID       string
	TaskID           string
	Points           []TrackPoint
	OfflineViolation bool // a continuous offline gap exceeded one hour
}

// Append inserts a point, keeping the slice ordered by timestamp.
func (tr *Trajectory) Append(p TrackPoint) {
	tr.Points = append(tr.Points, p)
	sort.Slice(tr.Points, func(i, j int) bool {
		return tr.Points[i].Timestamp.Before(tr.Points[j].Timestamp)
	})
}

// DetectOfflineGap flags the trajectory if any two consecutive points span more
// than one hour, indicating a continuous offline period.
func (tr *Trajectory) DetectOfflineGap() {
	if len(tr.Points) < 2 {
		return
	}
	for i := 1; i < len(tr.Points); i++ {
		if tr.Points[i].Timestamp.Sub(tr.Points[i-1].Timestamp) > TerminalLostThreshold {
			tr.OfflineViolation = true
			return
		}
	}
}

// Completeness is the fraction of route vertices that received a track point
// within the grid radius. It is the basis for the trajectory-complete metric.
func (tr Trajectory) Completeness(grid Grid, route []RoutePoint) float64 {
	if len(route) == 0 {
		return 0
	}
	covered := make(map[int]bool, len(route))
	for _, p := range tr.Points {
		for _, rp := range route {
			if covered[rp.Seq] {
				continue
			}
			if HaversineMeters(rp.Lat, rp.Lng, p.Lat, p.Lng) <= grid.RadiusMeters {
				covered[rp.Seq] = true
			}
		}
	}
	return float64(len(covered)) / float64(len(route))
}

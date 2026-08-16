package domain

// Grid is a patrol grid: a circular area centered on a geographic coordinate.
// At most one officer may hold a grid active during a given time slot.
type Grid struct {
	ID            string
	Name          string
	CenterLat     float64
	CenterLng     float64
	RadiusMeters  float64
	ActiveOfficer string // officer currently holding the grid; empty when free
	ActiveTaskID  string
}

// Contains reports whether a point falls inside the grid radius.
func (g Grid) Contains(lat, lng float64) bool {
	return HaversineMeters(g.CenterLat, g.CenterLng, lat, lng) <= g.RadiusMeters
}

// OutOfBounds reports whether a point exceeds the grid radius by more than the
// 500 meter tolerance, in which case the location must be flagged for review.
func (g Grid) OutOfBounds(lat, lng float64) bool {
	return HaversineMeters(g.CenterLat, g.CenterLng, lat, lng) > g.RadiusMeters+GridVerifyTolerance
}

// GridVerifyTolerance is the out-of-grid tolerance before a location is marked
// pending verification.
const GridVerifyTolerance = 500.0

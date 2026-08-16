package service

import (
	"sort"
	"time"

	"github.com/qilian/patrol/internal/domain"
)

// OfficerAssessment is the monthly scorecard for one officer.
type OfficerAssessment struct {
	OfficerID              string  `json:"officer_id"`
	TasksCompleted         int     `json:"tasks_completed"`
	ArrivalRate            float64 `json:"arrival_rate"`
	TrajectoryCompleteness float64 `json:"trajectory_completeness"`
	EventsHandled          int     `json:"events_handled"`
	DisposalOnTimeRate     float64 `json:"disposal_on_time_rate"`

	onTime int // unexported: resolved-within-deadline count
}

// Report is the monthly assessment rollup.
type Report struct {
	Year                  int                 `json:"year"`
	Month                 int                 `json:"month"`
	Officers              []OfficerAssessment `json:"officers"`
	OverallArrivalRate    float64             `json:"overall_arrival_rate"`
	OverallCompleteness   float64             `json:"overall_completeness"`
	OverallDisposalOnTime float64             `json:"overall_disposal_on_time"`
}

// AssessmentReport aggregates trajectory completeness, point-arrival rate and
// disposal timeliness for all activity completed in the given month.
func (s *Service) AssessmentReport(year, month int) Report {
	rep := Report{Year: year, Month: month}
	byOfficer := map[string]*OfficerAssessment{}
	ensure := func(id string) *OfficerAssessment {
		if id == "" {
			id = "unassigned"
		}
		a, ok := byOfficer[id]
		if !ok {
			a = &OfficerAssessment{OfficerID: id}
			byOfficer[id] = a
		}
		return a
	}

	var sumArrival, sumComplete float64
	var completedCount int
	for _, t := range s.store.ListTasks() {
		if t.Status != domain.TaskCompleted || !inMonth(t.CompletedAt, year, month) {
			continue
		}
		completedCount++
		a := ensure(t.OfficerID)
		a.TasksCompleted++
		arr := t.ArrivalRate()
		a.ArrivalRate += arr
		sumArrival += arr
		grid, _ := s.store.GetGrid(t.GridID)
		if tr, err := s.store.GetTrajectory(t.OfficerID, t.ID); err == nil {
			c := tr.Completeness(grid, t.Route)
			a.TrajectoryCompleteness += c
			sumComplete += c
		}
	}

	var totalDisposal, totalOnTime float64
	for _, e := range s.store.ListEvents() {
		if e.Status != domain.EventResolved || !inMonth(e.ResolvedAt, year, month) {
			continue
		}
		a := ensure(e.AssignedTo)
		a.EventsHandled++
		totalDisposal++
		base := e.AssignedAt
		if base.IsZero() {
			base = e.ReportedAt
		}
		if e.ResolvedAt.Sub(base) <= domain.EventDisposeTimeout {
			a.onTime++
			totalOnTime++
		}
	}

	for _, a := range byOfficer {
		if a.TasksCompleted > 0 {
			a.ArrivalRate /= float64(a.TasksCompleted)
			a.TrajectoryCompleteness /= float64(a.TasksCompleted)
		}
		if a.EventsHandled > 0 {
			a.DisposalOnTimeRate = float64(a.onTime) / float64(a.EventsHandled)
		}
		rep.Officers = append(rep.Officers, *a)
	}
	sort.Slice(rep.Officers, func(i, j int) bool {
		return rep.Officers[i].OfficerID < rep.Officers[j].OfficerID
	})

	if completedCount > 0 {
		rep.OverallArrivalRate = sumArrival / float64(completedCount)
		rep.OverallCompleteness = sumComplete / float64(completedCount)
	}
	if totalDisposal > 0 {
		rep.OverallDisposalOnTime = totalOnTime / totalDisposal
	}
	return rep
}

func inMonth(t time.Time, year, month int) bool {
	if t.IsZero() {
		return false
	}
	return t.Year() == year && int(t.Month()) == month
}

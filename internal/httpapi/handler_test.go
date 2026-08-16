package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/qilian/patrol/internal/domain"
	"github.com/qilian/patrol/internal/service"
	"github.com/qilian/patrol/internal/store"
)

type testClock struct{ t time.Time }

func (c *testClock) Now() time.Time          { return c.t }
func (c *testClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func setup(t *testing.T) (*Handler, *testClock) {
	t.Helper()
	clk := &testClock{t: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}
	svc := service.New(store.New(), clk)
	return New(svc), clk
}

func do(t *testing.T, h *Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.NewDecoder(rec.Body).Decode(dst); err != nil {
		t.Fatalf("decode body: %v (body=%s)", err, rec.Body.String())
	}
}

func TestHealth(t *testing.T) {
	h, _ := setup(t)
	rec := do(t, h, "GET", "/api/health", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestHTTPTaskFlow(t *testing.T) {
	h, clk := setup(t)
	// Create grid.
	rec := do(t, h, "POST", "/api/grids", map[string]any{
		"name": "北沟", "center_lat": 38.0, "center_lng": 100.0, "radius_meters": 1000.0,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create grid: %d %s", rec.Code, rec.Body.String())
	}
	var g domain.Grid
	decodeBody(t, rec, &g)
	// Dispatch.
	rec = do(t, h, "POST", "/api/tasks", map[string]any{
		"grid_id": g.ID,
		"route":   []domain.RoutePoint{{Lat: 38.0, Lng: 100.0, Seq: 1}},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("dispatch: %d %s", rec.Code, rec.Body.String())
	}
	var task domain.Task
	decodeBody(t, rec, &task)
	// Second dispatch on the busy grid is a conflict.
	rec = do(t, h, "POST", "/api/tasks", map[string]any{"grid_id": g.ID})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 busy, got %d", rec.Code)
	}
	// Confirm.
	rec = do(t, h, "POST", "/api/tasks/"+task.ID+"/confirm", map[string]any{"officer_id": "o1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}
	// Confirm after the 2h window fails.
	clk.advance(2*time.Hour + time.Minute)
	rec = do(t, h, "POST", "/api/tasks/"+task.ID+"/confirm", map[string]any{"officer_id": "o2"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 expired/claimed, got %d", rec.Code)
	}
}

func TestHTTPEventFlow(t *testing.T) {
	h, clk := setup(t)
	rec := do(t, h, "POST", "/api/events", map[string]any{
		"type": "fire", "lat": 38.0, "lng": 100.0, "photo_ref": "p1", "reported_by": "o1",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("report event: %d %s", rec.Code, rec.Body.String())
	}
	var ev domain.Event
	decodeBody(t, rec, &ev)
	// Review.
	rec = do(t, h, "POST", "/api/events/"+ev.ID+"/review", map[string]any{"chief_id": "chief"})
	if rec.Code != http.StatusOK {
		t.Fatalf("review: %d %s", rec.Code, rec.Body.String())
	}
	// Assign.
	rec = do(t, h, "POST", "/api/events/"+ev.ID+"/assign", map[string]any{"chief_id": "chief", "handler_id": "h1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", rec.Code, rec.Body.String())
	}
	// Resolve on time.
	clk.advance(1 * time.Hour)
	rec = do(t, h, "POST", "/api/events/"+ev.ID+"/resolve", map[string]any{"handler_id": "h1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve: %d %s", rec.Code, rec.Body.String())
	}
	// Resolving again is a conflict (terminal).
	rec = do(t, h, "POST", "/api/events/"+ev.ID+"/resolve", map[string]any{"handler_id": "h1"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on double resolve, got %d", rec.Code)
	}
}

func TestHTTPDuplicateReportsMerge(t *testing.T) {
	h, _ := setup(t)
	rec1 := do(t, h, "POST", "/api/events", map[string]any{
		"type": "poaching", "lat": 38.0, "lng": 100.0, "reported_by": "o1",
	})
	rec2 := do(t, h, "POST", "/api/events", map[string]any{
		"type": "poaching", "lat": 38.0001, "lng": 100.0001, "reported_by": "o2",
	})
	var e1, e2 domain.Event
	decodeBody(t, rec1, &e1)
	decodeBody(t, rec2, &e2)
	if e1.ID != e2.ID {
		t.Fatalf("nearby reports should merge; got %s and %s", e1.ID, e2.ID)
	}
	// List should show one event.
	rec := do(t, h, "GET", "/api/events", nil)
	var list []domain.Event
	decodeBody(t, rec, &list)
	if len(list) != 1 {
		t.Fatalf("expected 1 event, got %d", len(list))
	}
}

func TestHTTPTerminalTrackAndCheckIn(t *testing.T) {
	h, _ := setup(t)
	do(t, h, "POST", "/api/grids", map[string]any{
		"name": "g", "center_lat": 38.0, "center_lng": 100.0, "radius_meters": 1000.0,
	})
	var grids []domain.Grid
	decodeBody(t, do(t, h, "GET", "/api/grids", nil), &grids)
	g := grids[0]
	// Terminal registration via query id.
	rec := do(t, h, "POST", "/api/terminals?id=ter1", map[string]any{"officer_id": "o1"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register terminal: %d %s", rec.Code, rec.Body.String())
	}
	// Dispatch + confirm + start.
	rec = do(t, h, "POST", "/api/tasks", map[string]any{
		"grid_id": g.ID, "route": []domain.RoutePoint{{Lat: 38.0, Lng: 100.0, Seq: 1}},
	})
	var task domain.Task
	decodeBody(t, rec, &task)
	do(t, h, "POST", "/api/tasks/"+task.ID+"/confirm", map[string]any{"officer_id": "o1"})
	do(t, h, "POST", "/api/tasks/"+task.ID+"/start", map[string]any{"officer_id": "o1"})
	// Check-in.
	rec = do(t, h, "POST", "/api/terminals/ter1/checkin", map[string]any{
		"task_id": task.ID, "point_seq": 1, "lat": 38.0, "lng": 100.0,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", rec.Code, rec.Body.String())
	}
	// Out-of-grid check-in.
	rec = do(t, h, "POST", "/api/terminals/ter1/checkin", map[string]any{
		"task_id": task.ID, "point_seq": 1, "lat": 39.0, "lng": 101.0,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 out of grid, got %d", rec.Code)
	}
}

func TestHTTPSweepAndNotifications(t *testing.T) {
	h, clk := setup(t)
	rec := do(t, h, "POST", "/api/grids", map[string]any{
		"name": "g", "center_lat": 38.0, "center_lng": 100.0, "radius_meters": 1000.0,
	})
	var g domain.Grid
	decodeBody(t, rec, &g)
	do(t, h, "POST", "/api/tasks", map[string]any{"grid_id": g.ID})
	clk.advance(2*time.Hour + time.Minute)
	rec = do(t, h, "POST", "/api/sweep", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("sweep: %d %s", rec.Code, rec.Body.String())
	}
	// Chief notifications should include a reassign notice.
	rec = do(t, h, "GET", "/api/notifications", nil)
	var ns []domain.Notification
	decodeBody(t, rec, &ns)
	if len(ns) == 0 || ns[0].Kind != domain.NotifyReassign {
		t.Fatalf("expected reassign notification, got %+v", ns)
	}
}

func TestHTTPAssessment(t *testing.T) {
	h, _ := setup(t)
	rec := do(t, h, "GET", "/api/reports/assessment?year=2026&month=3", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("assessment: %d %s", rec.Code, rec.Body.String())
	}
	var rep service.Report
	decodeBody(t, rec, &rep)
	if rep.Year != 2026 || rep.Month != 3 {
		t.Fatalf("expected 2026/3, got %d/%d", rep.Year, rep.Month)
	}
}

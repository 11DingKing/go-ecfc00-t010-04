// Package httpapi exposes the patrol platform over a JSON REST API using the
// standard library router (Go 1.22+ pattern matching).
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/qilian/patrol/internal/domain"
	"github.com/qilian/patrol/internal/service"
	"github.com/qilian/patrol/internal/store"
)

// Handler is the HTTP front-end. It delegates to the application service.
type Handler struct {
	svc *service.Service
	mux *http.ServeMux
}

// New builds a handler and registers all routes.
func New(svc *service.Service) *Handler {
	h := &Handler{svc: svc, mux: http.NewServeMux()}
	h.routes()
	return h
}

func (h *Handler) routes() {
	m := h.mux
	m.HandleFunc("GET /api/health", h.health)
	m.HandleFunc("POST /api/grids", h.createGrid)
	m.HandleFunc("GET /api/grids", h.listGrids)
	m.HandleFunc("POST /api/tasks", h.dispatchTask)
	m.HandleFunc("POST /api/tasks/{id}/confirm", h.confirmTask)
	m.HandleFunc("POST /api/tasks/{id}/start", h.startTask)
	m.HandleFunc("POST /api/tasks/{id}/complete", h.completeTask)
	m.HandleFunc("POST /api/terminals", h.registerTerminal)
	m.HandleFunc("POST /api/terminals/{id}/heartbeat", h.heartbeat)
	m.HandleFunc("POST /api/terminals/{id}/checkin", h.checkIn)
	m.HandleFunc("POST /api/terminals/{id}/track", h.uploadTrack)
	m.HandleFunc("POST /api/terminals/{id}/replay", h.replayTrack)
	m.HandleFunc("POST /api/events", h.reportEvent)
	m.HandleFunc("GET /api/events", h.listEvents)
	m.HandleFunc("POST /api/events/{id}/review", h.reviewEvent)
	m.HandleFunc("POST /api/events/{id}/assign", h.assignEvent)
	m.HandleFunc("POST /api/events/{id}/resolve", h.resolveEvent)
	m.HandleFunc("GET /api/notifications", h.notifications)
	m.HandleFunc("POST /api/sweep", h.sweep)
	m.HandleFunc("GET /api/reports/assessment", h.assessment)
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type createGridReq struct {
	Name         string  `json:"name"`
	CenterLat    float64 `json:"center_lat"`
	CenterLng    float64 `json:"center_lng"`
	RadiusMeters float64 `json:"radius_meters"`
}

func (h *Handler) createGrid(w http.ResponseWriter, r *http.Request) {
	var req createGridReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	g, err := h.svc.CreateGrid(req.Name, req.CenterLat, req.CenterLng, req.RadiusMeters)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

func (h *Handler) listGrids(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.ListGrids())
}

type dispatchReq struct {
	GridID string              `json:"grid_id"`
	Route  []domain.RoutePoint `json:"route"`
}

func (h *Handler) dispatchTask(w http.ResponseWriter, r *http.Request) {
	var req dispatchReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	t, err := h.svc.DispatchTask(req.GridID, req.Route)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

type officerReq struct {
	OfficerID string `json:"officer_id"`
}

func (h *Handler) confirmTask(w http.ResponseWriter, r *http.Request) {
	var req officerReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	t, err := h.svc.ConfirmTask(r.PathValue("id"), req.OfficerID)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (h *Handler) startTask(w http.ResponseWriter, r *http.Request) {
	var req officerReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	t, err := h.svc.StartTask(r.PathValue("id"), req.OfficerID)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (h *Handler) completeTask(w http.ResponseWriter, r *http.Request) {
	var req officerReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	t, err := h.svc.CompleteTask(r.PathValue("id"), req.OfficerID)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

type terminalReq struct {
	OfficerID string `json:"officer_id"`
}

func (h *Handler) registerTerminal(w http.ResponseWriter, r *http.Request) {
	var req terminalReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	// Terminal ID is caller-supplied (device serial).
	id := r.URL.Query().Get("id")
	if id == "" {
		id = "terminal"
	}
	term, err := h.svc.RegisterTerminal(id, req.OfficerID)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, term)
}

func (h *Handler) heartbeat(w http.ResponseWriter, r *http.Request) {
	term, err := h.svc.Heartbeat(r.PathValue("id"))
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, term)
}

type checkInReq struct {
	TaskID   string  `json:"task_id"`
	PointSeq int     `json:"point_seq"`
	Lat      float64 `json:"lat"`
	Lng      float64 `json:"lng"`
}

func (h *Handler) checkIn(w http.ResponseWriter, r *http.Request) {
	var req checkInReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := h.svc.CheckIn(r.PathValue("id"), req.TaskID, req.PointSeq, req.Lat, req.Lng); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "checked_in"})
}

type trackReq struct {
	TaskID string              `json:"task_id"`
	Points []domain.TrackPoint `json:"points"`
}

func (h *Handler) uploadTrack(w http.ResponseWriter, r *http.Request) {
	var req trackReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	n, err := h.svc.UploadTrack(r.PathValue("id"), req.TaskID, req.Points)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"accepted": n})
}

func (h *Handler) replayTrack(w http.ResponseWriter, r *http.Request) {
	var req trackReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	n, err := h.svc.ReplayTrack(r.PathValue("id"), req.TaskID, req.Points)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"replayed": n})
}

type reportEventReq struct {
	Type       domain.EventType `json:"type"`
	Lat        float64          `json:"lat"`
	Lng        float64          `json:"lng"`
	PhotoRef   string           `json:"photo_ref"`
	ReportedBy string           `json:"reported_by"`
}

func (h *Handler) reportEvent(w http.ResponseWriter, r *http.Request) {
	var req reportEventReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	ev, err := h.svc.ReportEvent(req.Type, req.Lat, req.Lng, req.PhotoRef, req.ReportedBy)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, ev)
}

func (h *Handler) listEvents(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.ListEvents())
}

type reviewReq struct {
	ChiefID string `json:"chief_id"`
}

func (h *Handler) reviewEvent(w http.ResponseWriter, r *http.Request) {
	var req reviewReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	ev, err := h.svc.ReviewEvent(r.PathValue("id"), req.ChiefID)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

type assignReq struct {
	ChiefID   string `json:"chief_id"`
	HandlerID string `json:"handler_id"`
}

func (h *Handler) assignEvent(w http.ResponseWriter, r *http.Request) {
	var req assignReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	ev, err := h.svc.AssignEvent(r.PathValue("id"), req.ChiefID, req.HandlerID)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

type resolveReq struct {
	HandlerID string `json:"handler_id"`
}

func (h *Handler) resolveEvent(w http.ResponseWriter, r *http.Request) {
	var req resolveReq
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	ev, err := h.svc.ResolveEvent(r.PathValue("id"), req.HandlerID)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (h *Handler) notifications(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.Notifications())
}

func (h *Handler) sweep(w http.ResponseWriter, _ *http.Request) {
	res := h.svc.SweepTimeouts()
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) assessment(w http.ResponseWriter, r *http.Request) {
	now := h.svc.ClockNow()
	year, month := now.Year(), int(now.Month())
	if y := r.URL.Query().Get("year"); y != "" {
		if v, err := strconv.Atoi(y); err == nil {
			year = v
		}
	}
	if m := r.URL.Query().Get("month"); m != "" {
		if v, err := strconv.Atoi(m); err == nil {
			month = v
		}
	}
	writeJSON(w, http.StatusOK, h.svc.AssessmentReport(year, month))
}

// --- helpers ---

func decode(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	defer r.Body.Close()
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

// statusFor maps domain/application errors to HTTP status codes.
func statusFor(err error) int {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrInvalidTransition):
		return http.StatusConflict
	case errors.Is(err, service.ErrGridBusy),
		errors.Is(err, service.ErrGridClaimed),
		errors.Is(err, service.ErrConfirmExpired):
		return http.StatusConflict
	case errors.Is(err, service.ErrOutOfGrid),
		errors.Is(err, service.ErrUnknownPoint),
		errors.Is(err, service.ErrNotClaimer):
		return http.StatusBadRequest
	default:
		return http.StatusBadRequest
	}
}

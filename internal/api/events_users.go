package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/theontho/nutritiontracker/internal/auth"
	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/repo"
)

// --- Event Types ---

func (s *Server) handleCreateEventType(w http.ResponseWriter, r *http.Request) {
	var body model.EventTypeCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := body.NormalizeAndValidate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	et, err := s.EventTypes.Create(r.Context(), auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, et)
}

func (s *Server) handleListEventTypes(w http.ResponseWriter, r *http.Request) {
	types, err := s.EventTypes.List(r.Context(), auth.UserID(r.Context()))
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if types == nil {
		types = []model.EventType{}
	}
	writeJSON(w, http.StatusOK, types)
}

func (s *Server) handleGetEventType(w http.ResponseWriter, r *http.Request) {
	typeID, ok := parsePathID(w, r, "type_id")
	if !ok {
		return
	}
	et, err := s.EventTypes.GetByID(r.Context(), typeID, auth.UserID(r.Context()))
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, et)
}

func (s *Server) handleUpdateEventType(w http.ResponseWriter, r *http.Request) {
	typeID, ok := parsePathID(w, r, "type_id")
	if !ok {
		return
	}
	var body model.EventTypeUpdate
	if !decodeJSON(w, r, &body) {
		return
	}
	if !body.Name.Set && !body.Unit.Set && !body.Notes.Set && !body.IsPrivate.Set && !body.MeasurementKind.Set {
		writeError(w, http.StatusBadRequest, "No fields to update")
		return
	}
	if err := body.Validate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	et, err := s.EventTypes.Update(r.Context(), typeID, auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, et)
}

func (s *Server) handleDeleteEventType(w http.ResponseWriter, r *http.Request) {
	typeID, ok := parsePathID(w, r, "type_id")
	if !ok {
		return
	}
	cascadePtr, ok := parseOptionalBoolQuery(w, r, "cascade")
	if !ok {
		return
	}
	cascade := cascadePtr != nil && *cascadePtr
	if err := s.EventTypes.Delete(r.Context(), typeID, auth.UserID(r.Context()), cascade); err != nil {
		writeRepoError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Events ---

func (s *Server) handleSummarizeEvents(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Events.Summary(
		r.Context(),
		auth.UserID(r.Context()),
		optionalQueryString(r, "start"),
		optionalQueryString(r, "end"),
	)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if rows == nil {
		rows = []model.EventSummaryRow{}
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleCreateEvent(w http.ResponseWriter, r *http.Request) {
	var body model.EventCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := body.NormalizeAndValidate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	ev, err := s.Events.Create(r.Context(), auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ev)
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	limit, ok := parseIntQuery(w, r, "limit", 100)
	if !ok {
		return
	}
	if limit < 1 || limit > 500 {
		writeError(w, http.StatusUnprocessableEntity, "limit must be between 1 and 500")
		return
	}
	offset, ok := parseIntQuery(w, r, "offset", 0)
	if !ok {
		return
	}
	if offset < 0 {
		writeError(w, http.StatusUnprocessableEntity, "offset must be >= 0")
		return
	}
	var eventTypeID *int64
	if raw := r.URL.Query().Get("event_type_id"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "Invalid event_type_id")
			return
		}
		eventTypeID = &v
	}
	events, err := s.Events.List(r.Context(), auth.UserID(r.Context()), repo.EventListFilter{
		Start:       optionalQueryString(r, "start"),
		End:         optionalQueryString(r, "end"),
		EventTypeID: eventTypeID,
		Limit:       limit,
		Offset:      offset,
	})
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if events == nil {
		events = []model.Event{}
	}
	writeJSON(w, http.StatusOK, events)
}

func (s *Server) handleGetEvent(w http.ResponseWriter, r *http.Request) {
	eventID, ok := parsePathID(w, r, "event_id")
	if !ok {
		return
	}
	ev, err := s.Events.GetByID(r.Context(), eventID, auth.UserID(r.Context()))
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (s *Server) handleUpdateEvent(w http.ResponseWriter, r *http.Request) {
	eventID, ok := parsePathID(w, r, "event_id")
	if !ok {
		return
	}
	var body model.EventUpdate
	if !decodeJSON(w, r, &body) {
		return
	}
	if !body.Date.Set && !body.At.Set && !body.Value.Set && !body.Unit.Set && !body.Notes.Set && !body.Mood.Set {
		writeError(w, http.StatusBadRequest, "No fields to update")
		return
	}
	if err := body.Validate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	ev, err := s.Events.Update(r.Context(), eventID, auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (s *Server) handleDeleteEvent(w http.ResponseWriter, r *http.Request) {
	eventID, ok := parsePathID(w, r, "event_id")
	if !ok {
		return
	}
	if err := s.Events.Delete(r.Context(), eventID, auth.UserID(r.Context())); err != nil {
		writeRepoError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Users ---

func (s *Server) handleGetCurrentUser(w http.ResponseWriter, r *http.Request) {
	user, err := s.Users.GetByID(r.Context(), auth.UserID(r.Context()))
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.Users.ListAll(r.Context())
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if users == nil {
		users = []model.User{}
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var body model.UserCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := body.Validate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	user, err := s.Users.Create(r.Context(), strings.TrimSpace(body.Name))
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, user)
}

func (s *Server) handleRotateUserToken(w http.ResponseWriter, r *http.Request) {
	userID, ok := parsePathID(w, r, "user_id")
	if !ok {
		return
	}
	rotated, err := s.Users.RotateToken(r.Context(), userID, s.Settings.DefaultUserID)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rotated)
}

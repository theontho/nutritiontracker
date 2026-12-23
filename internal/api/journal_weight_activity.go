package api

import (
	"net/http"

	"github.com/theontho/nutritiontracker/internal/auth"
	"github.com/theontho/nutritiontracker/internal/model"
)

// --- Journal ---

func (s *Server) handleCreateJournal(w http.ResponseWriter, r *http.Request) {
	var body model.JournalEntryCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := body.NormalizeAndValidate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	entry, err := s.Journal.Create(r.Context(), auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, entry)
}

func (s *Server) handleGetJournalRange(w http.ResponseWriter, r *http.Request) {
	start := r.URL.Query().Get("start")
	end := r.URL.Query().Get("end")
	if start == "" || end == "" {
		writeError(w, http.StatusUnprocessableEntity, "Query parameters 'start' and 'end' are required")
		return
	}
	entries, err := s.Journal.ListByDateRange(r.Context(), auth.UserID(r.Context()), start, end)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if entries == nil {
		entries = []model.JournalEntry{}
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleGetJournalByDate(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	entries, err := s.Journal.ListByDate(r.Context(), auth.UserID(r.Context()), date)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if entries == nil {
		entries = []model.JournalEntry{}
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleUpdateJournal(w http.ResponseWriter, r *http.Request) {
	entryID, ok := parsePathID(w, r, "entry_id")
	if !ok {
		return
	}
	var body model.JournalEntryUpdate
	if !decodeJSON(w, r, &body) {
		return
	}
	if !body.Body.Set && !body.Tags.Set && !body.MoodScore.Set && !body.StressScore.Set && !body.SleepQuality.Set {
		writeError(w, http.StatusBadRequest, "No fields to update")
		return
	}
	if err := body.Validate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	entry, err := s.Journal.Update(r.Context(), entryID, auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleDeleteJournal(w http.ResponseWriter, r *http.Request) {
	entryID, ok := parsePathID(w, r, "entry_id")
	if !ok {
		return
	}
	if err := s.Journal.Delete(r.Context(), entryID, auth.UserID(r.Context())); err != nil {
		writeRepoError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Weight ---

func (s *Server) handleCreateWeight(w http.ResponseWriter, r *http.Request) {
	var body model.WeightEntryCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Date == "" {
		writeError(w, http.StatusUnprocessableEntity, "date is required")
		return
	}
	entry, err := s.Weight.Create(r.Context(), auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, entry)
}

func (s *Server) handleListWeight(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	date := q.Get("date")
	start := q.Get("start")
	end := q.Get("end")

	var entries []model.WeightEntry
	var err error
	switch {
	case date != "":
		entries, err = s.Weight.ListByDateRange(r.Context(), auth.UserID(r.Context()), date, date)
	case start != "" && end != "":
		entries, err = s.Weight.ListByDateRange(r.Context(), auth.UserID(r.Context()), start, end)
	default:
		writeError(w, http.StatusBadRequest, "Provide date or start+end parameters")
		return
	}
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if entries == nil {
		entries = []model.WeightEntry{}
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleUpdateWeight(w http.ResponseWriter, r *http.Request) {
	entryID, ok := parsePathID(w, r, "entry_id")
	if !ok {
		return
	}
	var body model.WeightEntryUpdate
	if !decodeJSON(w, r, &body) {
		return
	}
	entry, err := s.Weight.Update(r.Context(), entryID, auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleDeleteWeight(w http.ResponseWriter, r *http.Request) {
	entryID, ok := parsePathID(w, r, "entry_id")
	if !ok {
		return
	}
	if err := s.Weight.Delete(r.Context(), entryID, auth.UserID(r.Context())); err != nil {
		writeRepoError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Activity & Imports ---

func (s *Server) handleGetDailyActivity(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	row, err := s.ActRepo.GetDaily(r.Context(), auth.UserID(r.Context()), date, nil)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if row == nil {
		writeError(w, http.StatusNotFound, "No activity data for this date")
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (s *Server) handleGetActivityRange(w http.ResponseWriter, r *http.Request) {
	start := r.URL.Query().Get("start")
	end := r.URL.Query().Get("end")
	if start == "" || end == "" {
		writeError(w, http.StatusUnprocessableEntity, "Query parameters 'start' and 'end' are required")
		return
	}
	rows, err := s.ActRepo.ListByDateRange(r.Context(), auth.UserID(r.Context()), start, end)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if rows == nil {
		rows = []model.DailyActivity{}
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleImportSteps(w http.ResponseWriter, r *http.Request) {
	var body model.StepImportRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	result, err := s.Activity.ImportSteps(r.Context(), auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

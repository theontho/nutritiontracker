package api

import (
	"net/http"

	"github.com/theontho/nutritiontracker/internal/auth"
	"github.com/theontho/nutritiontracker/internal/model"
)

func (s *Server) handleSearchDiary(w http.ResponseWriter, r *http.Request) {
	if !r.URL.Query().Has("q") {
		writeError(w, http.StatusUnprocessableEntity, "Query parameter 'q' is required")
		return
	}
	q := r.URL.Query().Get("q")
	entries, err := s.DiaryRepo.SearchByFoodName(r.Context(), auth.UserID(r.Context()), q)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if entries == nil {
		entries = []model.DiaryEntry{}
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleListDiary(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	entries, err := s.DiaryRepo.ListByDate(r.Context(), auth.UserID(r.Context()), date)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if entries == nil {
		entries = []model.DiaryEntry{}
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleCreateDiaryEntry(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	var body model.DiaryEntryCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	entry, err := s.Diary.LogEntry(r.Context(), auth.UserID(r.Context()), date, body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, entry)
}

func (s *Server) handleUpdateDiaryEntry(w http.ResponseWriter, r *http.Request) {
	entryID, ok := parsePathID(w, r, "entry_id")
	if !ok {
		return
	}
	var body model.DiaryEntryUpdate
	if !decodeJSON(w, r, &body) {
		return
	}
	entry, err := s.Diary.UpdateEntry(r.Context(), auth.UserID(r.Context()), entryID, body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleDeleteDiaryEntry(w http.ResponseWriter, r *http.Request) {
	entryID, ok := parsePathID(w, r, "entry_id")
	if !ok {
		return
	}
	if err := s.Diary.DeleteEntry(r.Context(), auth.UserID(r.Context()), entryID); err != nil {
		writeRepoError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDailyStats(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	stats, err := s.Stats.DailyStats(r.Context(), auth.UserID(r.Context()), date)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleRangeStats(w http.ResponseWriter, r *http.Request) {
	start := r.URL.Query().Get("start")
	end := r.URL.Query().Get("end")
	if start == "" || end == "" {
		writeError(w, http.StatusUnprocessableEntity, "Query parameters 'start' and 'end' are required")
		return
	}
	stats, err := s.Stats.RangeStats(r.Context(), auth.UserID(r.Context()), start, end)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if stats == nil {
		stats = []model.RangeDailyStats{}
	}
	writeJSON(w, http.StatusOK, stats)
}

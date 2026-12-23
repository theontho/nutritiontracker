package api

import (
	"errors"
	"net/http"

	"github.com/theontho/nutritiontracker/internal/auth"
	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/repo"
)

func (s *Server) handleSearchFoods(w http.ResponseWriter, r *http.Request) {
	if !r.URL.Query().Has("q") {
		writeError(w, http.StatusUnprocessableEntity, "Query parameter 'q' is required")
		return
	}
	q := r.URL.Query().Get("q")
	source := r.URL.Query().Get("source")
	if source == "" {
		source = "all"
	}
	limit, ok := parseIntQuery(w, r, "limit", 20)
	if !ok {
		return
	}
	offset, ok := parseIntQuery(w, r, "offset", 0)
	if !ok {
		return
	}
	userID := auth.UserID(r.Context())
	results, err := s.FoodSearch.Search(r.Context(), q, source, &userID, limit, offset)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if results == nil {
		results = []model.FoodOut{}
	}
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleListSources(w http.ResponseWriter, r *http.Request) {
	sourcesOut, err := s.Foods.ListSourcesWithCounts(r.Context())
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if sourcesOut == nil {
		sourcesOut = []model.FoodSourceOut{}
	}
	writeJSON(w, http.StatusOK, sourcesOut)
}

func hasMacroNutrients(food *model.FoodOut) bool {
	if food == nil {
		return false
	}
	check := func(p *float64) bool { return p != nil && *p != 0 }
	return check(food.CaloriesKcal) || check(food.ProteinG) || check(food.CarbsG) || check(food.FatG)
}

func (s *Server) handleGetByBarcode(w http.ResponseWriter, r *http.Request) {
	barcode := r.PathValue("barcode")
	userID := auth.UserID(r.Context())

	food, err := s.Foods.GetByBarcode(r.Context(), barcode, &userID)
	if err != nil && !errors.Is(err, repo.ErrNotFound) {
		writeRepoError(w, err)
		return
	}
	if food == nil {
		if s.FetchOFFByBarcode == nil {
			writeError(w, http.StatusNotFound, "Food not found")
			return
		}
		fresh, fetchErr := s.FetchOFFByBarcode(r.Context(), barcode)
		if fetchErr != nil || fresh == nil {
			writeError(w, http.StatusNotFound, "Food not found")
			return
		}
		foodID, createErr := s.Foods.Create(r.Context(), *fresh, nil)
		if createErr != nil {
			writeRepoError(w, createErr)
			return
		}
		created, getErr := s.Foods.GetByID(r.Context(), foodID, &userID)
		if getErr != nil {
			writeRepoError(w, getErr)
			return
		}
		writeJSON(w, http.StatusOK, created)
		return
	}

	if !hasMacroNutrients(food) && food.Source == "open_food_facts" && s.FetchOFFByBarcode != nil {
		if fresh, fetchErr := s.FetchOFFByBarcode(r.Context(), barcode); fetchErr == nil && fresh != nil {
			updates := make(map[string]*float64)
			for _, field := range model.NutrientFields {
				if v := fresh.Nutrients.Get(field); v != nil {
					val := *v
					updates[field] = &val
				}
			}
			if len(updates) > 0 {
				if err := s.Foods.UpdateNutrients(r.Context(), food.ID, updates); err == nil {
					if refreshed, getErr := s.Foods.GetByID(r.Context(), food.ID, &userID); getErr == nil {
						food = refreshed
					}
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, food)
}

func (s *Server) handleGetFood(w http.ResponseWriter, r *http.Request) {
	foodID, ok := parsePathID(w, r, "food_id")
	if !ok {
		return
	}
	userID := auth.UserID(r.Context())
	food, err := s.Foods.GetByID(r.Context(), foodID, &userID)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, food)
}

func (s *Server) handleCreateFood(w http.ResponseWriter, r *http.Request) {
	var body model.FoodCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := body.NormalizeAndValidate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	userID := auth.UserID(r.Context())
	foodID, err := s.Foods.Create(r.Context(), body, &userID)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	created, err := s.Foods.GetByID(r.Context(), foodID, &userID)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateFood(w http.ResponseWriter, r *http.Request) {
	foodID, ok := parsePathID(w, r, "food_id")
	if !ok {
		return
	}
	var body model.FoodUpdate
	if !decodeJSON(w, r, &body) {
		return
	}
	userID := auth.UserID(r.Context())
	updated, err := s.Foods.UpdateOwned(r.Context(), foodID, userID, body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteFood(w http.ResponseWriter, r *http.Request) {
	foodID, ok := parsePathID(w, r, "food_id")
	if !ok {
		return
	}
	userID := auth.UserID(r.Context())
	if err := s.Foods.DeleteOwned(r.Context(), foodID, userID); err != nil {
		writeRepoError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

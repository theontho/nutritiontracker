package api

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/theontho/nutritiontracker/internal/auth"
	"github.com/theontho/nutritiontracker/internal/config"
	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/provider"
	"github.com/theontho/nutritiontracker/internal/repo"
	"github.com/theontho/nutritiontracker/internal/service"
)

//go:embed static/index.html
var indexHTML []byte

//go:embed static/favicon.svg
var faviconSVG []byte

// Server serves the Nutrition Tracker HTTP API.
type Server struct {
	DB       *sql.DB
	Settings config.Settings
	Auth     *auth.Authenticator

	Foods      *repo.FoodRepository
	FoodSearch *service.FoodSearchService
	DiaryRepo  *repo.DiaryRepository
	Diary      *service.DiaryService
	Stats      *service.StatsService
	Journal    *repo.JournalRepository
	Weight     *repo.WeightRepository
	RecipeRepo *repo.RecipeRepository
	Recipes    *service.RecipeService
	KitchenRep *repo.KitchenRepository
	Kitchen    *service.KitchenService
	ActRepo    *repo.ActivityRepository
	Activity   *service.ActivityService
	EventTypes *repo.EventTypeRepository
	Events     *repo.EventRepository
	Users      *repo.UserRepository

	// FetchOFFByBarcode can be overridden in tests to avoid live network calls.
	FetchOFFByBarcode func(ctx context.Context, barcode string) (*model.FoodCreate, error)

	mux *http.ServeMux
}

// NewServer builds and wires all repositories, services, middleware, and routes.
func NewServer(conn *sql.DB, settings config.Settings, trustProxies bool) *Server {
	foodRepo := repo.NewFoodRepository(conn)
	diaryRepo := repo.NewDiaryRepository(conn)
	recipeRepo := repo.NewRecipeRepository(conn)
	kitchenRepo := repo.NewKitchenRepository(conn)
	actRepo := repo.NewActivityRepository(conn)
	offClient := &http.Client{Timeout: 10 * time.Second}

	s := &Server{
		DB:       conn,
		Settings: settings,
		Auth: &auth.Authenticator{
			Settings:     settings,
			DB:           conn,
			TrustProxies: trustProxies,
		},
		Foods:      foodRepo,
		FoodSearch: service.NewFoodSearchService(foodRepo),
		DiaryRepo:  diaryRepo,
		Diary:      service.NewDiaryService(diaryRepo, foodRepo),
		Stats:      service.NewStatsService(diaryRepo, actRepo),
		Journal:    repo.NewJournalRepository(conn),
		Weight:     repo.NewWeightRepository(conn),
		RecipeRepo: recipeRepo,
		Recipes:    service.NewRecipeService(recipeRepo, foodRepo),
		KitchenRep: kitchenRepo,
		Kitchen:    service.NewKitchenService(kitchenRepo),
		ActRepo:    actRepo,
		Activity:   service.NewActivityService(actRepo),
		EventTypes: repo.NewEventTypeRepository(conn),
		Events:     repo.NewEventRepository(conn),
		Users:      repo.NewUserRepository(conn),
		FetchOFFByBarcode: func(ctx context.Context, barcode string) (*model.FoodCreate, error) {
			return provider.FetchOFFByBarcode(ctx, offClient, barcode)
		},
		mux: http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleAuth(pattern string, fn http.HandlerFunc) {
	s.mux.Handle(pattern, s.Auth.Middleware(fn))
}

func (s *Server) handleMultiUser(pattern string, fn http.HandlerFunc) {
	s.mux.Handle(pattern, s.Auth.Middleware(s.Auth.RequireMultiUser(fn)))
}

func (s *Server) handleAdmin(pattern string, fn http.HandlerFunc) {
	s.mux.Handle(pattern, s.Auth.Middleware(s.Auth.RequireMultiUser(auth.RequireAdmin(fn))))
}

func (s *Server) registerRoutes() {
	// Public routes
	s.mux.HandleFunc("GET /{$}", s.handleIndex)
	s.mux.HandleFunc("HEAD /{$}", s.handleIndex)
	s.mux.HandleFunc("GET /favicon.svg", s.handleFavicon)
	s.mux.HandleFunc("HEAD /favicon.svg", s.handleFavicon)
	s.mux.HandleFunc("GET /docs", s.handleDocs)
	s.mux.HandleFunc("HEAD /docs", s.handleDocs)
	s.mux.HandleFunc("GET /redoc", s.handleRedoc)
	s.mux.HandleFunc("HEAD /redoc", s.handleRedoc)
	s.mux.HandleFunc("GET /openapi.json", s.handleOpenAPI)
	s.mux.HandleFunc("GET /health", s.handleHealth)

	// Foods
	s.handleAuth("GET /foods/search", s.handleSearchFoods)
	s.handleAuth("GET /foods/sources", s.handleListSources)
	s.handleAuth("GET /foods/barcode/{barcode}", s.handleGetByBarcode)
	s.handleAuth("GET /foods/{food_id}", s.handleGetFood)
	s.handleAuth("POST /foods", s.handleCreateFood)
	s.handleAuth("PATCH /foods/{food_id}", s.handleUpdateFood)
	s.handleAuth("DELETE /foods/{food_id}", s.handleDeleteFood)

	// Diary
	s.handleAuth("GET /diary/search", s.handleSearchDiary)
	s.handleAuth("GET /diary/{date}", s.handleListDiary)
	s.handleAuth("POST /diary/{date}/entries", s.handleCreateDiaryEntry)
	s.handleAuth("PATCH /diary/entries/{entry_id}", s.handleUpdateDiaryEntry)
	s.handleAuth("DELETE /diary/entries/{entry_id}", s.handleDeleteDiaryEntry)

	// Stats
	s.handleAuth("GET /stats/daily/{date}", s.handleDailyStats)
	s.handleAuth("GET /stats/range", s.handleRangeStats)

	// Journal
	s.handleAuth("POST /journal", s.handleCreateJournal)
	s.handleAuth("GET /journal", s.handleGetJournalRange)
	s.handleAuth("GET /journal/{date}", s.handleGetJournalByDate)
	s.handleAuth("PATCH /journal/{entry_id}", s.handleUpdateJournal)
	s.handleAuth("DELETE /journal/{entry_id}", s.handleDeleteJournal)

	// Weight
	s.handleAuth("POST /weight", s.handleCreateWeight)
	s.handleAuth("GET /weight", s.handleListWeight)
	s.handleAuth("PATCH /weight/{entry_id}", s.handleUpdateWeight)
	s.handleAuth("DELETE /weight/{entry_id}", s.handleDeleteWeight)

	// Recipes
	s.handleAuth("POST /recipes", s.handleCreateRecipe)
	s.handleAuth("GET /recipes", s.handleListRecipes)
	s.handleAuth("GET /recipes/{recipe_id}", s.handleGetRecipe)
	s.handleAuth("PATCH /recipes/{recipe_id}", s.handleUpdateRecipe)
	s.handleAuth("DELETE /recipes/{recipe_id}", s.handleDeleteRecipe)

	// Kitchen
	s.handleAuth("POST /kitchen/inventory", s.handleUpsertInventory)
	s.handleAuth("GET /kitchen/inventory", s.handleListInventory)
	s.handleAuth("DELETE /kitchen/inventory/{item_id}", s.handleDeleteInventory)
	s.handleAuth("POST /kitchen/meals", s.handleCreateFavoriteMeal)
	s.handleAuth("GET /kitchen/meals", s.handleListFavoriteMeals)
	s.handleAuth("PATCH /kitchen/meals/{meal_id}", s.handleUpdateFavoriteMeal)
	s.handleAuth("POST /kitchen/meals/{meal_id}/made", s.handleMarkMealMade)
	s.handleAuth("POST /kitchen/matches", s.handleRankMeals)
	s.handleAuth("POST /kitchen/shopping-list", s.handleAddShoppingItem)
	s.handleAuth("GET /kitchen/shopping-list", s.handleListShoppingItems)
	s.handleAuth("POST /kitchen/shopping-list/generate", s.handleGenerateShoppingList)
	s.handleAuth("PATCH /kitchen/shopping-list/{item_id}", s.handlePatchShoppingItem)

	// Activity & Imports
	s.handleAuth("GET /activity/daily/{date}", s.handleGetDailyActivity)
	s.handleAuth("GET /activity/range", s.handleGetActivityRange)
	s.handleAuth("POST /imports/activity/steps", s.handleImportSteps)

	// Events
	s.handleAuth("POST /events/types", s.handleCreateEventType)
	s.handleAuth("GET /events/types", s.handleListEventTypes)
	s.handleAuth("GET /events/types/{type_id}", s.handleGetEventType)
	s.handleAuth("PATCH /events/types/{type_id}", s.handleUpdateEventType)
	s.handleAuth("DELETE /events/types/{type_id}", s.handleDeleteEventType)
	s.handleAuth("GET /events/summary", s.handleSummarizeEvents)
	s.handleAuth("POST /events", s.handleCreateEvent)
	s.handleAuth("GET /events", s.handleListEvents)
	s.handleAuth("GET /events/{event_id}", s.handleGetEvent)
	s.handleAuth("PATCH /events/{event_id}", s.handleUpdateEvent)
	s.handleAuth("DELETE /events/{event_id}", s.handleDeleteEvent)

	// Users (multi-user mode)
	s.handleMultiUser("GET /users/me", s.handleGetCurrentUser)
	s.handleAdmin("GET /users", s.handleListUsers)
	s.handleAdmin("POST /users", s.handleCreateUser)
	s.handleAdmin("POST /users/{user_id}/token", s.handleRotateUserToken)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(indexHTML)
	}
}

func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(faviconSVG)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"version": s.Settings.APIVersion,
	})
}

// --- Shared HTTP/JSON helpers ---

const maxRequestBodyBytes = 4 << 20 // 4 MiB

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func writeRepoError(w http.ResponseWriter, err error) {
	var re *repo.Error
	if errors.As(err, &re) {
		switch {
		case errors.Is(re.Kind, repo.ErrNotFound):
			writeError(w, http.StatusNotFound, re.Detail)
		case errors.Is(re.Kind, repo.ErrForbidden):
			writeError(w, http.StatusForbidden, re.Detail)
		case errors.Is(re.Kind, repo.ErrConflict):
			writeError(w, http.StatusConflict, re.Detail)
		case errors.Is(re.Kind, repo.ErrValidation):
			writeError(w, http.StatusUnprocessableEntity, re.Detail)
		case errors.Is(re.Kind, repo.ErrBadRequest):
			writeError(w, http.StatusBadRequest, re.Detail)
		default:
			writeError(w, http.StatusInternalServerError, re.Detail)
		}
		return
	}
	switch {
	case errors.Is(err, repo.ErrNotFound):
		writeError(w, http.StatusNotFound, "Not found")
	case errors.Is(err, repo.ErrForbidden):
		writeError(w, http.StatusForbidden, "Forbidden")
	case errors.Is(err, repo.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, repo.ErrValidation):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, repo.ErrBadRequest):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "Internal server error")
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	defer func() { _ = r.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Failed to read request body")
		return false
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "Request body is required")
		return false
	}
	if err := json.Unmarshal(body, dst); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return false
	}
	return true
}

func parsePathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	raw := r.PathValue(name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Invalid %s %q", name, raw))
		return 0, false
	}
	return id, true
}

func parseIntQuery(w http.ResponseWriter, r *http.Request, name string, def int) (int, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def, true
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Invalid %s %q", name, raw))
		return 0, false
	}
	return v, true
}

func parseOptionalBoolQuery(w http.ResponseWriter, r *http.Request, name string) (*bool, bool) {
	if !r.URL.Query().Has(name) {
		return nil, true
	}
	raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get(name)))
	switch raw {
	case "true", "1", "yes", "on":
		b := true
		return &b, true
	case "false", "0", "no", "off":
		b := false
		return &b, true
	default:
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Invalid %s %q", name, raw))
		return nil, false
	}
}

func optionalQueryString(r *http.Request, name string) *string {
	if !r.URL.Query().Has(name) {
		return nil
	}
	v := r.URL.Query().Get(name)
	return &v
}

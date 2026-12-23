package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/theontho/nutritiontracker/internal/config"
	"github.com/theontho/nutritiontracker/internal/db"
	"github.com/theontho/nutritiontracker/internal/model"
)

func newTestServer(t *testing.T, multiUser bool) *Server {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.InitSchema(ctx, conn, 1); err != nil {
		t.Fatal(err)
	}
	if err := db.EnsureFTS(ctx, conn); err != nil {
		t.Fatal(err)
	}
	settings := config.DefaultSettings()
	if multiUser {
		settings.BearerToken = "admin-secret"
		settings.LocalBearerToken = "local-secret"
		settings.MultiUserEnabled = true
	}
	srv := NewServer(conn, settings, true)
	srv.FetchOFFByBarcode = func(_ context.Context, barcode string) (*model.FoodCreate, error) {
		if barcode == "0001234567890" {
			bc := barcode
			sc := barcode
			f := model.FoodCreate{
				Source:     "open_food_facts",
				SourceCode: &sc,
				Name:       "Live OFF Granola",
				Barcode:    &bc,
				Nutrients: model.NutrientsPer100{
					CaloriesKcal: model.Float64Ptr(420),
					ProteinG:     model.Float64Ptr(10),
				},
			}
			return &f, nil
		}
		return nil, nil
	}
	return srv
}

func doJSON(t *testing.T, srv http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "127.0.0.1:54321"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestPublicRoutesAndHealth(t *testing.T) {
	srv := newTestServer(t, true)

	rec := doJSON(t, srv, http.MethodGet, "/health", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health = %d, want 200", rec.Code)
	}
	var health map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health["status"] != "ok" {
		t.Fatalf("unexpected health body: %v", health)
	}

	rec = doJSON(t, srv, http.MethodGet, "/", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("GET / failed: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}

	rec = doJSON(t, srv, http.MethodGet, "/favicon.svg", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("GET /favicon.svg failed: %d", rec.Code)
	}

	rec = doJSON(t, srv, http.MethodGet, "/docs", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/openapi.json") {
		t.Fatalf("GET /docs failed: %d", rec.Code)
	}

	rec = doJSON(t, srv, http.MethodGet, "/redoc", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/openapi.json") {
		t.Fatalf("GET /redoc failed: %d", rec.Code)
	}

	rec = doJSON(t, srv, http.MethodGet, "/openapi.json", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /openapi.json failed: %d", rec.Code)
	}
	var spec map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &spec); err != nil {
		t.Fatalf("invalid openapi.json: %v", err)
	}
	paths, _ := spec["paths"].(map[string]any)
	if len(paths) < 30 {
		t.Fatalf("expected full openapi paths, got %d", len(paths))
	}
}

func TestFoodsDiaryStatsWeightJournalRecipesKitchenActivityEvents(t *testing.T) {
	srv := newTestServer(t, false)

	// 1. Foods CRUD + search + barcode live fallback + sources
	rec := doJSON(t, srv, http.MethodGet, "/foods/sources", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /foods/sources = %d: %s", rec.Code, rec.Body.String())
	}
	var srcs []model.FoodSourceOut
	if err := json.Unmarshal(rec.Body.Bytes(), &srcs); err != nil || len(srcs) != 18 {
		t.Fatalf("expected 18 sources, got %d err=%v", len(srcs), err)
	}

	rec = doJSON(t, srv, http.MethodPost, "/foods", "", map[string]any{
		"name": "Grilled Chicken Breast",
		"nutrients": map[string]any{
			"calories_kcal": 165.0,
			"protein_g":     31.0,
			"fat_g":         3.6,
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /foods = %d: %s", rec.Code, rec.Body.String())
	}
	var food model.FoodOut
	if err := json.Unmarshal(rec.Body.Bytes(), &food); err != nil {
		t.Fatal(err)
	}
	if food.ID <= 0 || food.CaloriesKcal == nil || *food.CaloriesKcal != 165.0 {
		t.Fatalf("unexpected created food: %+v", food)
	}

	rec = doJSON(t, srv, http.MethodGet, "/foods/search?q=chick", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /foods/search = %d: %s", rec.Code, rec.Body.String())
	}
	var found []model.FoodOut
	if err := json.Unmarshal(rec.Body.Bytes(), &found); err != nil || len(found) != 1 {
		t.Fatalf("expected 1 search result, got %d err=%v", len(found), err)
	}

	// Barcode live fallback caches food
	rec = doJSON(t, srv, http.MethodGet, "/foods/barcode/0001234567890", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /foods/barcode = %d: %s", rec.Code, rec.Body.String())
	}
	var offFood model.FoodOut
	if err := json.Unmarshal(rec.Body.Bytes(), &offFood); err != nil || offFood.Name != "Live OFF Granola" {
		t.Fatalf("unexpected barcode food: %+v err=%v", offFood, err)
	}

	// Patch food preserves untouched nutrients
	rec = doJSON(t, srv, http.MethodPatch, fmt.Sprintf("/foods/%d", food.ID), "", map[string]any{
		"nutrients": map[string]any{"carbs_g": 0.0},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH /foods = %d: %s", rec.Code, rec.Body.String())
	}
	var patchedFood model.FoodOut
	if err := json.Unmarshal(rec.Body.Bytes(), &patchedFood); err != nil {
		t.Fatal(err)
	}
	if patchedFood.ProteinG == nil || *patchedFood.ProteinG != 31.0 || patchedFood.CarbsG == nil || *patchedFood.CarbsG != 0.0 {
		t.Fatalf("PATCH /foods clobbered nutrients: protein=%v carbs=%v", patchedFood.ProteinG, patchedFood.CarbsG)
	}

	// 2. Diary + Stats
	rec = doJSON(t, srv, http.MethodPost, "/diary/2026-08-15/entries", "", map[string]any{
		"food_id":          food.ID,
		"amount":           200,
		"unit":             "g",
		"meal_type":        "lunch",
		"amount_method":    "measured",
		"custom_quantity":  1,
		"custom_unit_name": "breast",
		"eaten_at":         "2026-08-15T12:30:00-07:00",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /diary = %d: %s", rec.Code, rec.Body.String())
	}
	var entry model.DiaryEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if entry.Grams != 200 || entry.CustomUnitName == nil || *entry.CustomUnitName != "breast" {
		t.Fatalf("unexpected diary entry: %+v", entry)
	}

	// Import activity steps and check stats/daily includes activity
	rec = doJSON(t, srv, http.MethodPost, "/imports/activity/steps", "", map[string]any{
		"source":            "apple_health",
		"observed_at":       "2026-08-15T18:00:00-07:00",
		"period_start":      "2026-08-15T00:00:00-07:00",
		"period_end":        "2026-08-15T18:00:00-07:00",
		"steps_total_today": 8500,
		"timezone":          "America/Los_Angeles",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /imports/activity/steps = %d: %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, srv, http.MethodGet, "/stats/daily/2026-08-15", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /stats/daily = %d: %s", rec.Code, rec.Body.String())
	}
	var stats model.DailyStats
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	if stats.EntryCount != 1 || stats.Total.CaloriesKcal == nil || *stats.Total.CaloriesKcal != 330.0 {
		t.Fatalf("unexpected daily stats: %+v", stats)
	}
	if stats.Activity == nil || stats.Activity.Steps != 8500 {
		t.Fatalf("expected activity steps 8500, got %+v", stats.Activity)
	}

	// 3. Recipes
	rec = doJSON(t, srv, http.MethodPost, "/recipes", "", map[string]any{
		"name":           "Chicken Bowl",
		"servings":       2,
		"total_weight_g": 400,
		"ingredients": []map[string]any{
			{"food_id": food.ID, "amount": 200, "unit": "g"},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /recipes = %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Weight & Journal
	rec = doJSON(t, srv, http.MethodPost, "/weight", "", map[string]any{"date": "2026-08-15", "weight_kg": 75.2})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /weight = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, srv, http.MethodGet, "/weight?date=2026-08-15", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /weight = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, srv, http.MethodPost, "/journal", "", map[string]any{"date": "2026-08-15", "body": "Felt great", "mood_score": 8})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /journal = %d: %s", rec.Code, rec.Body.String())
	}

	// 5. Kitchen inventory + meal + match + shopping list
	rec = doJSON(t, srv, http.MethodPost, "/kitchen/inventory", "", map[string]any{"name": "Chicken Breast", "status": "have"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /kitchen/inventory = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, srv, http.MethodPost, "/kitchen/meals", "", map[string]any{
		"name": "Grilled Chicken",
		"ingredients": []map[string]any{
			{"name": "chicken breast", "role": "required"},
			{"name": "olive oil", "role": "required"},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /kitchen/meals = %d: %s", rec.Code, rec.Body.String())
	}
	var meal model.FavoriteMeal
	if err := json.Unmarshal(rec.Body.Bytes(), &meal); err != nil {
		t.Fatal(err)
	}
	rec = doJSON(t, srv, http.MethodPost, "/kitchen/matches", "", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /kitchen/matches = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, srv, http.MethodPost, "/kitchen/shopping-list/generate", "", map[string]any{"meal_ids": []int64{meal.ID}})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /kitchen/shopping-list/generate = %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Events (mood event type + event + summary)
	rec = doJSON(t, srv, http.MethodPost, "/events/types", "", map[string]any{"name": "Mood", "measurement_kind": "mood"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /events/types = %d: %s", rec.Code, rec.Body.String())
	}
	var et model.EventType
	if err := json.Unmarshal(rec.Body.Bytes(), &et); err != nil {
		t.Fatal(err)
	}
	rec = doJSON(t, srv, http.MethodPost, "/events", "", map[string]any{
		"event_type_id": et.ID,
		"date":          "2026-08-15",
		"at":            "09:15",
		"mood": map[string]any{
			"pleasantness": 2,
			"energy":       1,
			"labels":       []map[string]any{{"category": "calm", "intensity": 2}},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /events = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, srv, http.MethodGet, "/events/summary", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /events/summary = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestMultiUserAuthAndAdminRoutes(t *testing.T) {
	srv := newTestServer(t, true)

	// Unauthenticated -> 401
	rec := doJSON(t, srv, http.MethodGet, "/users/me", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// Admin creates user
	rec = doJSON(t, srv, http.MethodPost, "/users", "admin-secret", map[string]any{"name": "Alice"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /users = %d: %s", rec.Code, rec.Body.String())
	}
	var created model.UserWithToken
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Token == "" || created.Name != "Alice" {
		t.Fatalf("unexpected created user: %+v", created)
	}

	// Non-admin user can call /users/me but gets 403 on /users
	rec = doJSON(t, srv, http.MethodGet, "/users/me", created.Token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /users/me = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, srv, http.MethodGet, "/users", created.Token, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin GET /users, got %d", rec.Code)
	}

	// Rotating default user token -> 409
	rec = doJSON(t, srv, http.MethodPost, "/users/1/token", "admin-secret", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 rotating default user token, got %d", rec.Code)
	}

	// Rotating Alice's token succeeds
	rec = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/users/%d/token", created.ID), "admin-secret", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /users/%d/token = %d: %s", created.ID, rec.Code, rec.Body.String())
	}
}

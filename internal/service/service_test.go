package service_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/theontho/nutritiontracker/internal/db"
	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/repo"
	"github.com/theontho/nutritiontracker/internal/service"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	ctx := context.Background()
	if err := db.InitSchema(ctx, conn, 1); err != nil {
		t.Fatalf("init schema: %v", err)
	}
	if err := db.EnsureFTS(ctx, conn); err != nil {
		t.Fatalf("ensure fts: %v", err)
	}
	return conn
}

func strPtr(s string) *string   { return &s }
func f64Ptr(v float64) *float64 { return &v }
func i64Ptr(v int64) *int64     { return &v }

func approxEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestUnitConversion(t *testing.T) {
	tests := []struct {
		name        string
		amount      float64
		unit        string
		density     *float64
		servingQty  *float64
		servingUnit *string
		wantGrams   float64
		tol         float64
		wantApprox  bool
	}{
		{"grams", 100, "g", nil, nil, nil, 100, 1e-6, false},
		{"kg", 1, "KG", nil, nil, nil, 1000, 1e-6, false},
		{"mg", 500, "mg", nil, nil, nil, 0.5, 1e-6, false},
		{"oz", 1, "oz", nil, nil, nil, 28.3495, 0.01, false},
		{"lb", 1, "lb", nil, nil, nil, 453.592, 0.1, false},
		{"ml with density", 100, "ml", f64Ptr(1.03), nil, nil, 103, 1e-6, false},
		{"ml water fallback", 100, "ml", nil, nil, nil, 100, 1e-6, true},
		{"liter", 0.5, "l", f64Ptr(1.0), nil, nil, 500, 1e-6, false},
		{"cup", 1, "cup", f64Ptr(1.0), nil, nil, 236.588, 0.1, false},
		{"tbsp", 1, "tbsp", f64Ptr(1.0), nil, nil, 14.787, 0.01, false},
		{"tsp", 1, "tsp", f64Ptr(1.0), nil, nil, 4.929, 0.01, false},
		{"fl_oz", 1, "fl_oz", f64Ptr(1.0), nil, nil, 29.574, 0.01, false},
		{"serving", 2, "serving", nil, f64Ptr(50), strPtr("g"), 100, 1e-6, false},
		{"servings plural", 2, "servings", nil, f64Ptr(50), strPtr("g"), 100, 1e-6, false},
		{"slice volume approx", 2, "slice", nil, f64Ptr(30), strPtr("ml"), 60, 1e-6, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := service.ConvertToGrams(tc.amount, tc.unit, tc.density, tc.servingQty, tc.servingUnit)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !approxEqual(res.Grams, tc.wantGrams, tc.tol) || res.Approximate != tc.wantApprox {
				t.Fatalf("got (%v, approx=%v), want (%v, approx=%v)", res.Grams, res.Approximate, tc.wantGrams, tc.wantApprox)
			}
		})
	}

	if _, err := service.ConvertToGrams(1, "serving", nil, nil, nil); !errors.Is(err, repo.ErrValidation) {
		t.Fatalf("expected ErrValidation when serving metadata missing, got %v", err)
	}
	if _, err := service.ConvertToGrams(1, "bushel", nil, nil, nil); !errors.Is(err, repo.ErrValidation) {
		t.Fatalf("expected ErrValidation for unsupported unit, got %v", err)
	}
}

func TestFoodSearchRankingDedupAndReferencePass(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()
	foods := repo.NewFoodRepository(conn)
	svc := service.NewFoodSearchService(foods)

	// 1. Dedup by barcode prefers higher tier / richer nutrient profile
	_, _ = foods.Create(ctx, model.FoodCreate{
		Source: "open_food_facts", Name: "Banana", Barcode: strPtr("bc-1"),
		Nutrients: model.NutrientsPer100{CaloriesKcal: f64Ptr(89), ProteinG: f64Ptr(1.1)},
	}, nil)
	_, _ = foods.Create(ctx, model.FoodCreate{
		Source: "food_data_central", Name: "Banana, raw", Barcode: strPtr("bc-1"),
		Nutrients: model.NutrientsPer100{CaloriesKcal: f64Ptr(89), ProteinG: f64Ptr(1.1), FiberG: f64Ptr(2.6)},
	}, nil)
	res, err := svc.Search(ctx, "banana", "all", nil, 20, 0)
	if err != nil || len(res) != 1 || res[0].FiberG == nil || *res[0].FiberG != 2.6 {
		t.Fatalf("barcode dedup failed: got=%+v err=%v", res, err)
	}

	// 2. Tier wins on bm25 tie ("acai berry")
	_, _ = foods.Create(ctx, model.FoodCreate{
		Source: "open_food_facts", Name: "Berry Acai",
		Nutrients: model.NutrientsPer100{CaloriesKcal: f64Ptr(17), VitaminEMg: f64Ptr(0)},
	}, nil)
	_, _ = foods.Create(ctx, model.FoodCreate{
		Source: "nccdb", Name: "Acai Berry",
		Nutrients: model.NutrientsPer100{CaloriesKcal: f64Ptr(61), VitaminEMg: f64Ptr(14.8)},
	}, nil)
	acai, err := svc.Search(ctx, "acai berry", "all", nil, 20, 0)
	if err != nil || len(acai) == 0 || acai[0].Source != "nccdb" {
		t.Fatalf("expected nccdb to win acai tie, got %+v err=%v", acai, err)
	}

	// 3. Tier overcomes terser label name ("butter")
	_, _ = foods.Create(ctx, model.FoodCreate{
		Source: "open_food_facts", Name: "Butterfinger",
		Nutrients: model.NutrientsPer100{CaloriesKcal: f64Ptr(464)},
	}, nil)
	_, _ = foods.Create(ctx, model.FoodCreate{
		Source: "usda_fndds", Name: "Butter, stick, salted",
		Nutrients: model.NutrientsPer100{CaloriesKcal: f64Ptr(717)},
	}, nil)
	butter, err := svc.Search(ctx, "butter", "all", nil, 20, 0)
	if err != nil || len(butter) < 2 || butter[0].Name != "Butter, stick, salted" {
		t.Fatalf("expected reference butter first, got %+v err=%v", butter, err)
	}

	// 4. Exact brand match still wins ("doritos")
	_, _ = foods.Create(ctx, model.FoodCreate{Source: "open_food_facts", Name: "Doritos Nacho Cheese"}, nil)
	_, _ = foods.Create(ctx, model.FoodCreate{Source: "usda_fndds", Name: "Corn chips, nacho cheese flavored"}, nil)
	doritos, err := svc.Search(ctx, "doritos", "all", nil, 20, 0)
	if err != nil || len(doritos) == 0 || doritos[0].Name != "Doritos Nacho Cheese" {
		t.Fatalf("expected Doritos first, got %+v err=%v", doritos, err)
	}

	// 5. Reference pass retrieves salmon past a wall of 250 label foods
	tx, _ := conn.BeginTx(ctx, nil)
	for i := range 250 {
		_, _ = foods.UpsertTx(ctx, tx, model.FoodCreate{
			Source:     "open_food_facts",
			SourceCode: strPtr(fmt.Sprintf("sal-%d", i)),
			Name:       fmt.Sprintf("Salmon Snack %d", i),
		}, nil)
	}
	_, _ = foods.UpsertTx(ctx, tx, model.FoodCreate{
		Source:     "usda_fndds",
		SourceCode: strPtr("sal-ref"),
		Name:       "Fish, salmon, sockeye, cooked",
		Nutrients:  model.NutrientsPer100{ProteinG: f64Ptr(25)},
	}, nil)
	_ = tx.Commit()

	salmon, err := svc.Search(ctx, "salmon", "all", nil, 5, 0)
	if err != nil || len(salmon) != 5 || salmon[0].Source != "usda_fndds" {
		t.Fatalf("expected usda_fndds salmon first, got top=%+v err=%v", salmon, err)
	}

	// 6. Source filter restricts reference pass (no smuggling)
	onlyOFF, err := svc.Search(ctx, "salmon", "open_food_facts", nil, 5, 0)
	if err != nil || len(onlyOFF) != 5 {
		t.Fatalf("expected 5 OFF salmon results, got %d err=%v", len(onlyOFF), err)
	}
	for _, f := range onlyOFF {
		if f.Source != "open_food_facts" {
			t.Fatalf("source filter leaked %s", f.Source)
		}
	}
}

func TestFoodSearchPagingAcrossDedupAndLikeFallback(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()
	foods := repo.NewFoodRepository(conn)
	svc := service.NewFoodSearchService(foods)

	tx, _ := conn.BeginTx(ctx, nil)
	for i := range 150 {
		_, _ = foods.UpsertTx(ctx, tx, model.FoodCreate{
			Source:     "open_food_facts",
			SourceCode: strPtr(fmt.Sprintf("d-%d", i)),
			Name:       "Apple Juice",
			Nutrients:  model.NutrientsPer100{CaloriesKcal: f64Ptr(46)},
		}, nil)
	}
	for i := range 45 {
		_, _ = foods.UpsertTx(ctx, tx, model.FoodCreate{
			Source:     "usda_fndds",
			SourceCode: strPtr(fmt.Sprintf("v-%d", i)),
			Name:       fmt.Sprintf("Apple variety %d", i),
			Nutrients:  model.NutrientsPer100{CaloriesKcal: f64Ptr(52)},
		}, nil)
	}
	_ = tx.Commit()

	seen := make(map[int64]bool)
	total := 0
	for offset := 0; offset < 60; offset += 20 {
		page, err := svc.Search(ctx, "apple", "all", nil, 20, offset)
		if err != nil {
			t.Fatalf("search page offset %d: %v", offset, err)
		}
		for _, f := range page {
			if seen[f.ID] {
				t.Fatalf("duplicate food id %d across pages", f.ID)
			}
			seen[f.ID] = true
			total++
		}
	}
	if total != 46 {
		t.Fatalf("expected 46 distinct apple foods (45 varieties + 1 Apple Juice), got %d", total)
	}

	// Drop FTS5 triggers & table to verify LIKE fallback still works
	_, _ = conn.ExecContext(ctx, "DROP TRIGGER foods_ai; DROP TRIGGER foods_ad; DROP TRIGGER foods_au; DROP TABLE foods_fts;")
	fallback, err := svc.Search(ctx, "apple juice", "all", nil, 10, 0)
	if err != nil || len(fallback) != 1 || fallback[0].Name != "Apple Juice" {
		t.Fatalf("expected LIKE fallback to return Apple Juice, got %+v err=%v", fallback, err)
	}
}

func TestNutrientsDiaryRecipeAndStatsServices(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()
	foods := repo.NewFoodRepository(conn)
	diaryRepo := repo.NewDiaryRepository(conn)
	recipeRepo := repo.NewRecipeRepository(conn)
	actRepo := repo.NewActivityRepository(conn)

	diarySvc := service.NewDiaryService(diaryRepo, foods)
	recipeSvc := service.NewRecipeService(recipeRepo, foods)
	statsSvc := service.NewStatsService(diaryRepo, actRepo)

	// Net carbs derivation and measured zero preservation
	derived := service.ComputeEntryNutrients(model.FoodOut{
		NutrientsPer100: model.NutrientsPer100{
			CarbsG:        f64Ptr(30),
			FiberG:        f64Ptr(5),
			SugarAlcoholG: f64Ptr(2),
			AlluloseG:     f64Ptr(1),
			SodiumMg:      f64Ptr(0),
		},
	}, 50)
	if derived["net_carbs_g"] != 11.0 || derived["sodium_mg"] != 0.0 || derived["fluoride_ug"] != nil {
		t.Fatalf("unexpected derived nutrients: net=%v sodium=%v fluoride=%v",
			derived["net_carbs_g"], derived["sodium_mg"], derived["fluoride_ug"])
	}

	// Seed foods for diary & recipe tests
	oatsID, _ := foods.Create(ctx, model.FoodCreate{
		Source:          "custom",
		Name:            "Oats",
		ServingQuantity: f64Ptr(50),
		ServingUnit:     strPtr("g"),
		Nutrients: model.NutrientsPer100{
			CaloriesKcal: f64Ptr(350),
			ProteinG:     f64Ptr(12),
			CarbsG:       f64Ptr(60),
			FatG:         f64Ptr(6),
		},
	}, i64Ptr(1))
	milkID, _ := foods.Create(ctx, model.FoodCreate{
		Source:        "custom",
		Name:          "Milk",
		DensityGPerML: f64Ptr(1.0),
		Nutrients: model.NutrientsPer100{
			CaloriesKcal: f64Ptr(60),
			ProteinG:     f64Ptr(3),
			CarbsG:       f64Ptr(5),
			FatG:         f64Ptr(3),
		},
	}, i64Ptr(1))

	// Log diary entry with mismatched eaten_at date -> ErrValidation
	if _, err := diarySvc.LogEntry(ctx, 1, "2026-05-19", model.DiaryEntryCreate{
		FoodID:   oatsID,
		Amount:   100,
		Unit:     "g",
		MealType: "breakfast",
		EatenAt:  strPtr("2026-05-18T23:15:00-07:00"),
	}); !errors.Is(err, repo.ErrValidation) {
		t.Fatalf("expected ErrValidation for mismatched eaten_at date, got %v", err)
	}

	// Log valid diary entry with custom portion & explicit eaten_at
	e1, err := diarySvc.LogEntry(ctx, 1, "2026-05-19", model.DiaryEntryCreate{
		FoodID:         oatsID,
		Amount:         2,
		Unit:           "serving",
		MealType:       "breakfast",
		AmountMethod:   "measured",
		CustomQuantity: f64Ptr(1),
		CustomUnitName: strPtr("bowl"),
		EatenAt:        strPtr("2026-05-19T08:15:00-07:00"),
	})
	if err != nil {
		t.Fatalf("log diary entry: %v", err)
	}
	if e1.Grams != 100 || e1.NutrientsTotal["calories_kcal"] != 350.0 || e1.CreatedAt != "2026-05-19T15:15:00Z" {
		t.Fatalf("unexpected logged entry: %+v", e1)
	}
	if _, ok := e1.FoodSnapshot[service.SnapshotCatalogVersionKey].(string); !ok {
		t.Fatalf("expected _catalog_version in food snapshot")
	}

	// Update diary entry amount & eaten_at
	e1Upd, err := diarySvc.UpdateEntry(ctx, 1, e1.ID, model.DiaryEntryUpdate{
		Amount:  model.Some(200.0),
		Unit:    model.Some("g"),
		EatenAt: model.Some("2026-05-18T20:00:00-07:00"),
	})
	if err != nil {
		t.Fatalf("update diary entry: %v", err)
	}
	if e1Upd.Grams != 200 || e1Upd.NutrientsTotal["calories_kcal"] != 700.0 || e1Upd.Date != "2026-05-18" || e1Upd.CreatedAt != "2026-05-19T03:00:00Z" {
		t.Fatalf("unexpected updated diary entry: %+v", e1Upd)
	}

	// Daily & range stats + activity summary
	_ = actRepo.UpsertDaily(ctx, 1, "2026-05-18", "apple_shortcuts", 9000, "2026-05-18T20:00:00-07:00", false)
	daily, err := statsSvc.DailyStats(ctx, 1, "2026-05-18")
	if err != nil {
		t.Fatalf("daily stats: %v", err)
	}
	if daily.EntryCount != 1 || *daily.Total.CaloriesKcal != 700 || daily.Total.FluorideUg != nil {
		t.Fatalf("unexpected daily stats total: %+v", daily)
	}
	if *daily.Meals["dinner"].CaloriesKcal != 0 || *daily.Meals["dinner"].FluorideUg != 0 {
		t.Fatalf("expected empty dinner meal to have 0s: %+v", daily.Meals["dinner"])
	}
	if daily.Activity == nil || daily.Activity.Steps != 9000 {
		t.Fatalf("expected activity summary 9000 steps, got %+v", daily.Activity)
	}

	rStats, err := statsSvc.RangeStats(ctx, 1, "2026-05-01", "2026-05-31")
	if err != nil || len(rStats) != 1 || rStats[0].Date != "2026-05-18" {
		t.Fatalf("unexpected range stats: %+v err=%v", rStats, err)
	}

	// Recipe service
	rec, err := recipeSvc.CreateRecipe(ctx, 1, model.RecipeCreate{
		Name:         "Porridge",
		IsPrivate:    true,
		Servings:     2,
		TotalWeightG: 300,
		Ingredients: []model.RecipeIngredientInput{
			{FoodID: oatsID, Amount: 100, Unit: "g"},
			{FoodID: milkID, Amount: 200, Unit: "ml"},
		},
	})
	if err != nil {
		t.Fatalf("create recipe: %v", err)
	}
	if !approxEqual(rec.NutrientsPer100["calories_kcal"].(float64), 156.67, 0.01) ||
		!approxEqual(rec.NutrientsPerServing["calories_kcal"].(float64), 235.0, 0.01) ||
		rec.NutrientsPer100["fluoride_ug"] != nil {
		t.Fatalf("unexpected recipe nutrients: per100=%v perServing=%v",
			rec.NutrientsPer100["calories_kcal"], rec.NutrientsPerServing["calories_kcal"])
	}

	// RecomputeSnapshots: idempotent when unchanged, updates both diary and recipe when food changes
	dc, rc, err := service.RecomputeSnapshots(ctx, conn)
	if err != nil || dc != 0 || rc != 0 {
		t.Fatalf("expected (0,0) when snapshots fresh, got (%d,%d) err=%v", dc, rc, err)
	}
	_ = foods.Update(ctx, oatsID, model.FoodUpdate{
		Nutrients: model.Some(map[string]*float64{"calories_kcal": f64Ptr(400)}),
	})
	dc, rc, err = service.RecomputeSnapshots(ctx, conn)
	if err != nil || dc != 1 || rc != 1 {
		t.Fatalf("expected (1,1) after food update, got (%d,%d) err=%v", dc, rc, err)
	}
	refreshedEntry, _ := diaryRepo.GetByID(ctx, e1.ID)
	if refreshedEntry.NutrientsTotal["calories_kcal"] != 800.0 {
		t.Fatalf("expected refreshed diary calories 800, got %v", refreshedEntry.NutrientsTotal["calories_kcal"])
	}
}

func TestKitchenServiceMatchingAndShopping(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()
	kitchenRepo := repo.NewKitchenRepository(conn)
	svc := service.NewKitchenService(kitchenRepo)

	_, err := svc.UpsertInventory(ctx, 1, model.InventoryItemCreate{Name: "  Eggs ", Status: "have"})
	if err != nil {
		t.Fatalf("upsert eggs: %v", err)
	}
	_, _ = svc.UpsertInventory(ctx, 1, model.InventoryItemCreate{Name: "Spinach", Status: "use_soon"})
	_, _ = svc.UpsertInventory(ctx, 1, model.InventoryItemCreate{Name: "Salt", Status: "staple"})
	_, _ = svc.UpsertInventory(ctx, 1, model.InventoryItemCreate{Name: "Cheese", Status: "maybe"})
	_, _ = svc.UpsertInventory(ctx, 1, model.InventoryItemCreate{Name: "Tortillas", Status: "out"})

	m1, err := svc.CreateFavoriteMeal(ctx, 1, model.FavoriteMealCreate{
		Name:          "Spinach Eggs",
		Tags:          []string{"breakfast"},
		Effort:        strPtr("low"),
		FavoriteScore: 1,
		Ingredients: []model.FavoriteMealIngredientInput{
			{Name: "Eggs", Role: "required"},
			{Name: "Spinach", Role: "optional"},
			{Name: "Salt", Role: "required"},
		},
	})
	if err != nil {
		t.Fatalf("create meal 1: %v", err)
	}
	m2, err := svc.CreateFavoriteMeal(ctx, 1, model.FavoriteMealCreate{
		Name:          "Turkey Tacos",
		Tags:          []string{"dinner"},
		Effort:        strPtr("medium"),
		FavoriteScore: 5,
		Ingredients: []model.FavoriteMealIngredientInput{
			{Name: "Ground Turkey", Role: "required"},
			{Name: "Tortillas", Role: "required"},
			{Name: "Cheese", Role: "optional"},
		},
	})
	if err != nil {
		t.Fatalf("create meal 2: %v", err)
	}

	// Mark m1 made 1 day ago to verify recently_made penalty (-4)
	now := time.Date(2026, 5, 25, 12, 0, 0, 0, time.UTC)
	madeStr := now.Add(-24 * time.Hour).Format(time.RFC3339)
	m1.LastMadeAt = &madeStr

	inv, _ := kitchenRepo.ListInventory(ctx, 1, repo.InventoryFilter{})
	matches := service.RankFavoriteMealsAt(
		[]model.FavoriteMeal{*m2, *m1},
		inv,
		service.MealMatchFilters{Effort: strPtr("low"), Tag: strPtr("breakfast")},
		now,
	)
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(matches))
	}
	// Spinach Eggs score: 1 (fav) + 5 (eggs req) + 8 (spinach use_soon) + 2 (spinach opt) + 5 (salt staple req) - 4 (recently_made) = 17
	if matches[0].MealID != m1.ID || matches[0].Score != 17 {
		t.Fatalf("expected Spinach Eggs first with score 17, got %+v", matches[0])
	}
	// Turkey Tacos score: 5 (fav) - 12 (ground turkey missing req) - 12 (tortillas out req) - 2 (cheese maybe) - 3 (effort mismatch) - 4 (missing tag) = -28
	if matches[1].MealID != m2.ID || matches[1].Score != -28 {
		t.Fatalf("expected Turkey Tacos second with score -28, got %+v", matches[1])
	}

	// Shopping list generation skips have & staple, includes missing & out required ingredients
	shopping, err := svc.GenerateShoppingList(ctx, 1, []int64{m1.ID, m2.ID})
	if err != nil {
		t.Fatalf("generate shopping list: %v", err)
	}
	if len(shopping) != 2 || shopping[0].DisplayName != "Ground Turkey" || shopping[1].DisplayName != "Tortillas" {
		t.Fatalf("unexpected generated shopping list: %+v", shopping)
	}

	// Missing meal returns ErrNotFound
	if _, err := svc.GenerateShoppingList(ctx, 1, []int64{9999}); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing meal, got %v", err)
	}
}

func TestActivityImportMonotonicityAndAnomalyDetection(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()
	actRepo := repo.NewActivityRepository(conn)
	svc := service.NewActivityService(actRepo)

	base := model.StepImportRequest{
		Source:          "apple_shortcuts",
		ObservedAt:      "2026-05-19T13:00:00-07:00",
		PeriodStart:     "2026-05-19T00:00:00-07:00",
		PeriodEnd:       "2026-05-19T13:00:00-07:00",
		StepsTotalToday: 5000,
		Timezone:        "America/Los_Angeles",
	}
	first, err := svc.ImportSteps(ctx, 1, base)
	if err != nil || first.Steps != 5000 || first.AnomalyFlag || first.Date != "2026-05-19" {
		t.Fatalf("first import: %+v err=%v", first, err)
	}

	// Higher later observation replaces
	higher := base
	higher.ObservedAt = "2026-05-19T14:00:00-07:00"
	higher.PeriodEnd = higher.ObservedAt
	higher.StepsTotalToday = 6500
	second, err := svc.ImportSteps(ctx, 1, higher)
	if err != nil || second.Steps != 6500 || second.AnomalyFlag || second.LastObservedAt != higher.ObservedAt {
		t.Fatalf("higher import: %+v err=%v", second, err)
	}

	// Later observation with LOWER steps triggers anomaly_flag without changing steps or last_observed_at
	anomalyReq := base
	anomalyReq.ObservedAt = "2026-05-19T15:00:00-07:00"
	anomalyReq.PeriodEnd = anomalyReq.ObservedAt
	anomalyReq.StepsTotalToday = 3000
	third, err := svc.ImportSteps(ctx, 1, anomalyReq)
	if err != nil || third.Steps != 6500 || !third.AnomalyFlag || third.LastObservedAt != higher.ObservedAt {
		t.Fatalf("anomaly import: %+v err=%v", third, err)
	}

	// Older observation is recorded in step_observations but does not alter daily_activity
	older := base
	older.ObservedAt = "2026-05-19T12:00:00-07:00"
	older.StepsTotalToday = 2000
	fourth, err := svc.ImportSteps(ctx, 1, older)
	if err != nil || fourth.Steps != 6500 || !fourth.AnomalyFlag {
		t.Fatalf("older import should not overwrite daily: %+v err=%v", fourth, err)
	}

	var obsCount int
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM step_observations WHERE user_id = 1").Scan(&obsCount); err != nil || obsCount != 4 {
		t.Fatalf("expected 4 stored observations, got %d err=%v", obsCount, err)
	}

	// Invalid observed_at or timezone -> ErrValidation
	bad := base
	bad.ObservedAt = "bad-date"
	if _, err := svc.ImportSteps(ctx, 1, bad); !errors.Is(err, repo.ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid observed_at, got %v", err)
	}
	badTZ := base
	badTZ.Timezone = "Mars/Olympus_Mons"
	if _, err := svc.ImportSteps(ctx, 1, badTZ); !errors.Is(err, repo.ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid timezone, got %v", err)
	}
}

package repo_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/theontho/nutritiontracker/internal/auth"
	"github.com/theontho/nutritiontracker/internal/db"
	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/repo"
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
func intPtr(v int) *int         { return &v }
func i64Ptr(v int64) *int64     { return &v }
func boolPtr(v bool) *bool      { return &v }

func TestFoodRepositoryCRUDAndVisibility(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()
	users := repo.NewUserRepository(conn)
	u2, err := users.Create(ctx, "Second User")
	if err != nil {
		t.Fatalf("create user2: %v", err)
	}

	foods := repo.NewFoodRepository(conn)

	// Shared catalog food (owner = nil)
	sharedID, err := foods.Create(ctx, model.FoodCreate{
		Source:     "usda_fndds",
		SourceCode: strPtr("fdc-1"),
		Name:       "Banana",
		Barcode:    strPtr("1234567890"),
		Nutrients: model.NutrientsPer100{
			CaloriesKcal: f64Ptr(89),
			ProteinG:     f64Ptr(1.1),
			CarbsG:       f64Ptr(22.8),
			FatG:         f64Ptr(0.3),
		},
	}, nil)
	if err != nil {
		t.Fatalf("create shared food: %v", err)
	}

	// Custom food owned by user 1
	u1ID := int64(1)
	customID, err := foods.Create(ctx, model.FoodCreate{
		Source:    "custom",
		IsPrivate: true,
		Name:      "User1 Blend",
		Nutrients: model.NutrientsPer100{
			CaloriesKcal: f64Ptr(200),
			SodiumMg:     f64Ptr(0),
		},
	}, &u1ID)
	if err != nil {
		t.Fatalf("create custom food: %v", err)
	}

	// User 1 sees both; user 2 sees only shared
	got, err := foods.GetByID(ctx, sharedID, &u2.ID)
	if err != nil || got.Name != "Banana" || *got.CaloriesKcal != 89 {
		t.Fatalf("user2 get shared food: got=%+v err=%v", got, err)
	}
	if _, err := foods.GetByID(ctx, customID, &u2.ID); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for user2 reading user1 custom food, got %v", err)
	}
	gotCustom, err := foods.GetByID(ctx, customID, &u1ID)
	if err != nil || !gotCustom.IsPrivate || gotCustom.SodiumMg == nil || *gotCustom.SodiumMg != 0 {
		t.Fatalf("user1 get custom food: got=%+v err=%v", gotCustom, err)
	}

	// Lookup by barcode & source_code
	byBarcode, err := foods.GetByBarcode(ctx, "1234567890", &u1ID)
	if err != nil || byBarcode.ID != sharedID {
		t.Fatalf("get by barcode: got=%+v err=%v", byBarcode, err)
	}
	bySC, err := foods.GetBySourceCode(ctx, "usda_fndds", "fdc-1", &u1ID)
	if err != nil || bySC.ID != sharedID {
		t.Fatalf("get by source_code: got=%+v err=%v", bySC, err)
	}

	// UpdateOwned: user2 cannot update user1's food; user1 can update including measured zero & nil
	if _, err := foods.UpdateOwned(ctx, customID, u2.ID, model.FoodUpdate{Name: model.Some("Hijacked")}); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("expected ErrNotFound when user2 updates user1 food, got %v", err)
	}
	updated, err := foods.UpdateOwned(ctx, customID, u1ID, model.FoodUpdate{
		Name: model.Some("User1 Blend v2"),
		Nutrients: model.Some(map[string]*float64{
			"protein_g":     f64Ptr(25),
			"calories_kcal": f64Ptr(0),
			"sodium_mg":     nil,
		}),
	})
	if err != nil {
		t.Fatalf("update owned food: %v", err)
	}
	if updated.Name != "User1 Blend v2" || *updated.ProteinG != 25 || *updated.CaloriesKcal != 0 || updated.SodiumMg != nil {
		t.Fatalf("unexpected updated food: %+v", updated)
	}

	// List & ListSourcesWithCounts
	listed, err := foods.List(ctx, &u2.ID, nil, 10, 0)
	if err != nil || len(listed) != 1 || listed[0].ID != sharedID {
		t.Fatalf("list foods for user2: got=%d err=%v", len(listed), err)
	}
	srcs, err := foods.ListSourcesWithCounts(ctx)
	if err != nil || len(srcs) == 0 {
		t.Fatalf("list sources: len=%d err=%v", len(srcs), err)
	}
	var foundFNDDS bool
	for _, s := range srcs {
		if s.Code == "usda_fndds" && s.FoodCount == 1 {
			foundFNDDS = true
		}
	}
	if !foundFNDDS {
		t.Fatalf("expected usda_fndds food_count == 1 in %+v", srcs)
	}

	// DeleteOwned: cannot delete shared catalog food or another user's food
	if err := foods.DeleteOwned(ctx, sharedID, u1ID); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("expected ErrNotFound deleting shared food via DeleteOwned, got %v", err)
	}
	if err := foods.DeleteOwned(ctx, customID, u1ID); err != nil {
		t.Fatalf("delete owned food: %v", err)
	}
	if _, err := foods.GetByID(ctx, customID, &u1ID); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestFoodRepositoryUpsertPreservesID(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()
	foods := repo.NewFoodRepository(conn)
	diary := repo.NewDiaryRepository(conn)

	id, err := foods.Create(ctx, model.FoodCreate{
		Source:     "food_data_central",
		SourceCode: strPtr("123"),
		Name:       "Original Name",
	}, nil)
	if err != nil {
		t.Fatalf("create food: %v", err)
	}

	if _, err := diary.Create(ctx, repo.DiaryCreateParams{
		UserID:   1,
		Date:     "2026-07-26",
		MealType: "snack",
		FoodID:   id,
		FoodName: "Original Name",
		Amount:   1,
		Unit:     "serving",
		Grams:    100,
	}); err != nil {
		t.Fatalf("create diary entry referencing food: %v", err)
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	upsertedID, err := foods.UpsertTx(ctx, tx, model.FoodCreate{
		Source:     "food_data_central",
		SourceCode: strPtr("123"),
		Name:       "Updated Name",
	}, nil)
	if err != nil {
		t.Fatalf("upsert tx: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit tx: %v", err)
	}

	if upsertedID != id {
		t.Fatalf("expected preserved id %d, got %d", id, upsertedID)
	}
	got, err := foods.GetByID(ctx, id, nil)
	if err != nil || got.Name != "Updated Name" {
		t.Fatalf("expected Updated Name, got %+v err=%v", got, err)
	}
}

func TestFoodRepositoryFTSSearchAndPunctuation(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()
	foods := repo.NewFoodRepository(conn)

	_, _ = foods.Create(ctx, model.FoodCreate{Source: "open_food_facts", Name: "Ben & Jerry's Chocolate Fudge"}, nil)
	_, _ = foods.Create(ctx, model.FoodCreate{Source: "open_food_facts", Name: "Milk 2% Fat"}, nil)
	_, _ = foods.Create(ctx, model.FoodCreate{Source: "usda_sr_legacy", Name: "Chicken Breast"}, nil)

	tricky := []string{
		"ben & jerry",
		"ac/dc energy",
		"milk 2%",
		"salt (fine)",
		"yoghurt-greek",
		"cola AND milk",
		"cheese: aged",
		"*",
		`say "hi"`,
		"^caret",
		"a NEAR b",
		"&&&",
		"",
		"   ",
		"test\x00test",
		"\x00",
	}
	for _, q := range tricky {
		hits, err := foods.SearchFTS(ctx, q, nil, nil, 20, 0)
		if err != nil {
			t.Fatalf("SearchFTS(%q) failed: %v", q, err)
		}
		if hits == nil {
			t.Fatalf("SearchFTS(%q) returned nil slice", q)
		}
	}

	bjHits, err := foods.SearchFTS(ctx, "ben & jerry", nil, nil, 20, 0)
	if err != nil || len(bjHits) != 1 {
		t.Fatalf("expected 1 Ben & Jerry hit, got %d err=%v", len(bjHits), err)
	}
	milkHits, err := foods.SearchFTS(ctx, "milk 2%", nil, nil, 20, 0)
	if err != nil || len(milkHits) != 1 || milkHits[0].Name != "Milk 2% Fat" {
		t.Fatalf("expected Milk 2%% Fat hit, got %+v err=%v", milkHits, err)
	}
	prefixHits, err := foods.SearchFTS(ctx, "chick brea", []string{"usda_sr_legacy"}, nil, 20, 0)
	if err != nil || len(prefixHits) != 1 || prefixHits[0].Name != "Chicken Breast" {
		t.Fatalf("expected Chicken Breast prefix hit, got %+v err=%v", prefixHits, err)
	}
	blankHits, err := foods.SearchFTS(ctx, "   ", nil, nil, 20, 0)
	if err != nil || len(blankHits) != 0 {
		t.Fatalf("expected 0 hits for blank query, got %d err=%v", len(blankHits), err)
	}
	likeHits, err := foods.SearchLike(ctx, "chicken", nil, nil, 20, 0)
	if err != nil || len(likeHits) != 1 {
		t.Fatalf("expected 1 LIKE hit, got %d err=%v", len(likeHits), err)
	}
}

func TestDiaryRepositoryCRUDAndSearch(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()
	foods := repo.NewFoodRepository(conn)
	diary := repo.NewDiaryRepository(conn)

	fid, err := foods.Create(ctx, model.FoodCreate{
		Source:    "custom",
		IsPrivate: true,
		Name:      "Banana",
	}, i64Ptr(1))
	if err != nil {
		t.Fatalf("create food: %v", err)
	}

	eatenAt, err := time.Parse(time.RFC3339, "2026-05-19T08:15:00-07:00")
	if err != nil {
		t.Fatalf("parse time: %v", err)
	}
	id1, err := diary.Create(ctx, repo.DiaryCreateParams{
		UserID:         1,
		Date:           "2026-05-19",
		MealType:       "breakfast",
		FoodID:         fid,
		FoodSnapshot:   map[string]any{"name": "Banana"},
		FoodName:       "Banana",
		Amount:         118,
		Unit:           "g",
		Grams:          118,
		AmountMethod:   "measured",
		CustomQuantity: f64Ptr(1),
		CustomUnitName: strPtr("large banana"),
		NutrientsTotal: map[string]any{"calories_kcal": 105.0},
		CreatedAt:      &eatenAt,
	})
	if err != nil {
		t.Fatalf("create diary entry: %v", err)
	}

	entry, err := diary.GetByID(ctx, id1)
	if err != nil {
		t.Fatalf("get diary entry: %v", err)
	}
	if !entry.FoodIsPrivate || entry.CreatedAt != "2026-05-19T15:15:00Z" || *entry.CustomUnitName != "large banana" {
		t.Fatalf("unexpected diary entry: %+v", entry)
	}

	// Second entry on later date + another user's entry
	_, _ = diary.Create(ctx, repo.DiaryCreateParams{
		UserID:   1,
		Date:     "2026-05-25",
		MealType: "lunch",
		FoodID:   fid,
		FoodName: "Banana",
		Amount:   200,
		Unit:     "g",
		Grams:    200,
	})
	_, _ = diary.Create(ctx, repo.DiaryCreateParams{
		UserID:   2,
		Date:     "2026-05-25",
		MealType: "lunch",
		FoodID:   fid,
		FoodName: "Banana",
		Amount:   100,
		Unit:     "g",
		Grams:    100,
	})

	search, err := diary.SearchByFoodName(ctx, 1, "bana")
	if err != nil || len(search) != 2 || search[0].Date != "2026-05-25" || search[1].Date != "2026-05-19" {
		t.Fatalf("unexpected search results: %+v err=%v", search, err)
	}
	dates, err := diary.ListDistinctDates(ctx, 1, "2026-05-01", "2026-05-31")
	if err != nil || len(dates) != 2 || dates[0] != "2026-05-19" || dates[1] != "2026-05-25" {
		t.Fatalf("unexpected distinct dates: %+v err=%v", dates, err)
	}

	if err := diary.Update(ctx, id1, repo.DiaryUpdateParams{
		CustomQuantity: model.Null[float64](),
		CustomUnitName: model.Null[string](),
	}); err != nil {
		t.Fatalf("update diary entry: %v", err)
	}
	after, _ := diary.GetByID(ctx, id1)
	if after.CustomQuantity != nil || after.CustomUnitName != nil {
		t.Fatalf("expected custom portion cleared, got %+v", after)
	}

	if err := diary.Delete(ctx, id1); err != nil {
		t.Fatalf("delete diary entry: %v", err)
	}
	if _, err := diary.GetByID(ctx, id1); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestRecipeRepositoryCRUDAndIsolation(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()
	recipes := repo.NewRecipeRepository(conn)

	id, err := recipes.Create(ctx, repo.RecipeCreateParams{
		UserID:              1,
		Name:                "Oatmeal",
		IsPrivate:           true,
		Servings:            2,
		TotalWeightG:        300,
		Ingredients:         []model.RecipeIngredient{{FoodID: 1, Amount: 100, Unit: "g", Grams: 100, FoodSnapshot: map[string]any{"name": "Oats"}}},
		NutrientsPer100:     map[string]any{"calories_kcal": 150.0},
		NutrientsPerServing: map[string]any{"calories_kcal": 225.0},
	})
	if err != nil {
		t.Fatalf("create recipe: %v", err)
	}

	if _, err := recipes.GetByIDForUser(ctx, id, 2); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for other user, got %v", err)
	}
	rec, err := recipes.GetByIDForUser(ctx, id, 1)
	if err != nil || !rec.IsPrivate || len(rec.Ingredients) != 1 {
		t.Fatalf("unexpected recipe: %+v err=%v", rec, err)
	}
	if err := recipes.Update(ctx, id, repo.RecipeUpdateParams{IsPrivate: model.Some(false)}); err != nil {
		t.Fatalf("update recipe: %v", err)
	}
	rec2, _ := recipes.GetByID(ctx, id)
	if rec2.IsPrivate {
		t.Fatalf("expected IsPrivate false after update")
	}
	list, err := recipes.List(ctx, 1, 10, 0)
	if err != nil || len(list) != 1 {
		t.Fatalf("list recipes: len=%d err=%v", len(list), err)
	}
	if err := recipes.Delete(ctx, id); err != nil {
		t.Fatalf("delete recipe: %v", err)
	}
}

func TestKitchenRepository(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()
	kitchen := repo.NewKitchenRepository(conn)

	if got := repo.CanonicalizeIngredientName("  Frozen   Chicken  "); got != "frozen chicken" {
		t.Fatalf("unexpected canonical name: %q", got)
	}

	first, err := kitchen.UpsertInventoryItem(ctx, repo.InventoryUpsertParams{
		UserID:      1,
		DisplayName: "Spinach",
		Status:      "have",
	})
	if err != nil {
		t.Fatalf("upsert inventory: %v", err)
	}
	second, err := kitchen.UpsertInventoryItem(ctx, repo.InventoryUpsertParams{
		UserID:      1,
		DisplayName: "Spinach",
		Status:      "use_soon",
		Location:    strPtr("fridge"),
	})
	if err != nil || second.ID != first.ID || second.Status != "use_soon" {
		t.Fatalf("expected updated inventory row preserving ID: %+v err=%v", second, err)
	}
	_, _ = kitchen.UpsertInventoryItem(ctx, repo.InventoryUpsertParams{
		UserID:      1,
		DisplayName: "Eggs",
		Status:      "have",
	})
	listed, err := kitchen.ListInventory(ctx, 1, repo.InventoryFilter{})
	if err != nil || len(listed) != 2 || listed[0].CanonicalName != "spinach" {
		t.Fatalf("expected use_soon item first, got %+v err=%v", listed, err)
	}
	updatedStatus, err := kitchen.UpdateInventoryItemStatus(ctx, 1, first.ID, "out")
	if err != nil || updatedStatus.Status != "out" {
		t.Fatalf("update status: got=%+v err=%v", updatedStatus, err)
	}
	if err := kitchen.DeleteInventoryItem(ctx, 1, first.ID); err != nil {
		t.Fatalf("delete inventory item: %v", err)
	}

	// Favorite meals
	meal, err := kitchen.CreateFavoriteMeal(ctx, repo.FavoriteMealCreateParams{
		UserID:        1,
		Name:          "Egg Fried Rice",
		IsPrivate:     true,
		Tags:          []string{"dinner", "low_effort"},
		Effort:        strPtr("low"),
		FavoriteScore: 4,
		Ingredients: []model.FavoriteMealIngredient{
			{DisplayName: "Eggs", Role: "required", Category: strPtr("protein")},
			{DisplayName: "Rice", Role: "required", Category: strPtr("grain")},
		},
	})
	if err != nil || len(meal.Ingredients) != 2 || !meal.IsPrivate {
		t.Fatalf("create favorite meal: %+v err=%v", meal, err)
	}
	made, err := kitchen.MarkMealMade(ctx, 1, meal.ID, "2026-05-25T12:00:00Z")
	if err != nil || made.TimesMade != 1 || made.LastMadeAt == nil {
		t.Fatalf("mark meal made: %+v err=%v", made, err)
	}
	pub, err := kitchen.UpdateFavoriteMealPrivacy(ctx, 1, meal.ID, false)
	if err != nil || pub.IsPrivate {
		t.Fatalf("update meal privacy: %+v err=%v", pub, err)
	}

	// Shopping list
	s1, err := kitchen.UpsertShoppingListItem(ctx, repo.ShoppingItemUpsertParams{
		UserID:        1,
		DisplayName:   "Tortillas",
		Source:        "manual",
		LinkedMealIDs: []int64{},
	})
	if err != nil {
		t.Fatalf("upsert shopping: %v", err)
	}
	checked, err := kitchen.SetShoppingItemChecked(ctx, 1, s1.ID, true)
	if err != nil || !checked.Checked {
		t.Fatalf("check shopping item: %+v err=%v", checked, err)
	}
	// Upserting again resets checked=false and preserves ID
	s2, err := kitchen.UpsertShoppingListItem(ctx, repo.ShoppingItemUpsertParams{
		UserID:        1,
		DisplayName:   "Tortillas",
		Source:        "meal_plan",
		LinkedMealIDs: []int64{meal.ID},
	})
	if err != nil || s2.ID != s1.ID || s2.Checked || len(s2.LinkedMealIDs) != 1 {
		t.Fatalf("upsert shopping merge: %+v err=%v", s2, err)
	}
	_, _ = kitchen.SetShoppingItemChecked(ctx, 1, s2.ID, true)
	onlyChecked, err := kitchen.ListShoppingItems(ctx, 1, boolPtr(true))
	if err != nil || len(onlyChecked) != 1 {
		t.Fatalf("list checked shopping: %+v err=%v", onlyChecked, err)
	}
	cleared, err := kitchen.ClearCheckedShoppingItems(ctx, 1)
	if err != nil || cleared != 1 {
		t.Fatalf("clear checked: count=%d err=%v", cleared, err)
	}
}

func TestEventsAndMoodValidationAndIsolation(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()
	users := repo.NewUserRepository(conn)
	u2, err := users.Create(ctx, "Other User")
	if err != nil {
		t.Fatalf("create user2: %v", err)
	}

	types := repo.NewEventTypeRepository(conn)
	events := repo.NewEventRepository(conn)

	// Starts empty
	initial, err := types.List(ctx, 1)
	if err != nil || len(initial) != 0 {
		t.Fatalf("expected 0 seeded event types, got %d err=%v", len(initial), err)
	}

	// Mood type rejects numeric unit
	if _, err := types.Create(ctx, 1, model.EventTypeCreate{
		Name:            "Mood",
		Unit:            strPtr("points"),
		MeasurementKind: "mood",
	}); !errors.Is(err, repo.ErrValidation) {
		t.Fatalf("expected ErrValidation for mood event type with unit, got %v", err)
	}

	moodType, err := types.Create(ctx, 1, model.EventTypeCreate{
		Name:            "Mood",
		MeasurementKind: "mood",
	})
	if err != nil {
		t.Fatalf("create mood type: %v", err)
	}

	// Duplicate name returns ErrConflict for same user, succeeds for other user
	if _, err := types.Create(ctx, 1, model.EventTypeCreate{Name: "Mood"}); !errors.Is(err, repo.ErrConflict) {
		t.Fatalf("expected ErrConflict for duplicate type name, got %v", err)
	}
	if _, err := types.Create(ctx, u2.ID, model.EventTypeCreate{Name: "Mood", MeasurementKind: "mood"}); err != nil {
		t.Fatalf("other user should be able to create same type name: %v", err)
	}

	// Bristol stool & urine color & generic types
	bristolType, err := types.Create(ctx, 1, model.EventTypeCreate{
		Name:            "Stool",
		Unit:            strPtr("bristol"),
		MeasurementKind: "bristol_stool",
	})
	if err != nil {
		t.Fatalf("create bristol type: %v", err)
	}
	urineType, err := types.Create(ctx, 1, model.EventTypeCreate{
		Name:            "Urine",
		Unit:            strPtr("scale"),
		MeasurementKind: "urine_color",
	})
	if err != nil {
		t.Fatalf("create urine type: %v", err)
	}
	saunaType, err := types.Create(ctx, 1, model.EventTypeCreate{
		Name:      "Sauna",
		Unit:      strPtr("minutes"),
		IsPrivate: true,
	})
	if err != nil {
		t.Fatalf("create sauna type: %v", err)
	}

	// Mood event requires mood and rejects value/unit
	if _, err := events.Create(ctx, 1, model.EventCreate{
		EventTypeID: moodType.ID,
		Date:        "2026-08-07",
	}); !errors.Is(err, repo.ErrValidation) {
		t.Fatalf("expected ErrValidation for mood event without mood, got %v", err)
	}
	if _, err := events.Create(ctx, 1, model.EventCreate{
		EventTypeID: moodType.ID,
		Date:        "2026-08-07",
		Value:       f64Ptr(3),
	}); !errors.Is(err, repo.ErrValidation) {
		t.Fatalf("expected ErrValidation for mood event with value, got %v", err)
	}

	// Valid mood event
	moodEv, err := events.Create(ctx, 1, model.EventCreate{
		EventTypeID: moodType.ID,
		Date:        "2026-08-07",
		At:          strPtr("13:44"),
		Mood: model.Some(model.MoodState{
			Version:         2,
			Pleasantness:    -2,
			Energy:          1,
			CaptureMode:     "scheduled",
			DimensionSource: "reported",
			Labels:          []model.MoodLabel{{Category: "overwhelmed", Intensity: 3}},
			ContextTags:     []string{"work"},
			BodyCues:        []string{"heavy eyes"},
			Regulation:      []string{"reappraisal"},
		}),
	})
	if err != nil || moodEv.Mood == nil || *moodEv.At != "13:44:00" {
		t.Fatalf("create mood event: %+v err=%v", moodEv, err)
	}

	// Non-mood types reject mood payload, allow numeric values including 0
	if _, err := events.Create(ctx, 1, model.EventCreate{
		EventTypeID: bristolType.ID,
		Date:        "2026-08-07",
		Mood:        model.Some(model.MoodState{Version: 2, Pleasantness: 1, Energy: 0, CaptureMode: "spontaneous", DimensionSource: "reported"}),
	}); !errors.Is(err, repo.ErrValidation) {
		t.Fatalf("expected ErrValidation for mood on bristol_stool type, got %v", err)
	}
	if _, err := events.Create(ctx, 1, model.EventCreate{
		EventTypeID: bristolType.ID,
		Date:        "2026-08-07",
		Value:       f64Ptr(4),
	}); err != nil {
		t.Fatalf("log bristol event: %v", err)
	}
	if _, err := events.Create(ctx, 1, model.EventCreate{
		EventTypeID: urineType.ID,
		Date:        "2026-08-07",
		Value:       f64Ptr(2),
	}); err != nil {
		t.Fatalf("log urine event: %v", err)
	}

	// Zero value preserved, unit inherited & overridable, summary groups by unit
	evZero, err := events.Create(ctx, 1, model.EventCreate{
		EventTypeID: saunaType.ID,
		Date:        "2026-08-02",
		Value:       f64Ptr(0),
	})
	if err != nil || evZero.Value == nil || *evZero.Value != 0 || *evZero.Unit != "minutes" {
		t.Fatalf("expected 0 value and inherited unit minutes, got %+v err=%v", evZero, err)
	}
	_, _ = events.Create(ctx, 1, model.EventCreate{
		EventTypeID: saunaType.ID,
		Date:        "2026-08-02",
		Value:       f64Ptr(20),
	})
	_, _ = events.Create(ctx, 1, model.EventCreate{
		EventTypeID: saunaType.ID,
		Date:        "2026-08-02",
	})
	_, _ = events.Create(ctx, 1, model.EventCreate{
		EventTypeID: saunaType.ID,
		Date:        "2026-08-03",
		Value:       f64Ptr(1),
		Unit:        model.Some("sessions"),
	})

	// Changing measurement_kind after events logged returns ErrConflict
	if _, err := types.Update(ctx, saunaType.ID, 1, model.EventTypeUpdate{
		Unit:            model.Null[string](),
		MeasurementKind: model.Some("mood"),
	}); !errors.Is(err, repo.ErrConflict) {
		t.Fatalf("expected ErrConflict changing measurement_kind after events logged, got %v", err)
	}

	// Summary splits minutes and sessions and counts unmeasured
	summary, err := events.Summary(ctx, 1, strPtr("2026-08-01"), strPtr("2026-08-05"))
	if err != nil || len(summary) != 2 {
		t.Fatalf("expected 2 sauna summary rows, got %+v err=%v", summary, err)
	}
	if *summary[0].Unit != "minutes" || summary[0].Count != 3 || summary[0].UnmeasuredCount != 1 || *summary[0].TotalValue != 20 {
		t.Fatalf("unexpected minutes summary row: %+v", summary[0])
	}
	if *summary[1].Unit != "sessions" || summary[1].Count != 1 || *summary[1].TotalValue != 1 {
		t.Fatalf("unexpected sessions summary row: %+v", summary[1])
	}

	// Cross-user isolation: user2 cannot log against user1's type
	if _, err := events.Create(ctx, u2.ID, model.EventCreate{
		EventTypeID: saunaType.ID,
		Date:        "2026-08-02",
	}); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("expected ErrNotFound logging against another user's type, got %v", err)
	}

	// Delete event type with events refused without cascade, succeeds with cascade
	if err := types.Delete(ctx, saunaType.ID, 1, false); !errors.Is(err, repo.ErrConflict) {
		t.Fatalf("expected ErrConflict deleting type with events, got %v", err)
	}
	if err := types.Delete(ctx, saunaType.ID, 1, true); err != nil {
		t.Fatalf("expected cascade delete to succeed: %v", err)
	}
}

func TestJournalWeightActivityAndUsersRepositories(t *testing.T) {
	conn := openTestDB(t)
	ctx := context.Background()

	// Users
	users := repo.NewUserRepository(conn)
	u2, err := users.Create(ctx, "  Alice  ")
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	if u2.Name != "Alice" || len(u2.Token) != 43 {
		t.Fatalf("unexpected created user: %+v", u2)
	}
	// Verify stored token_hash matches auth.TokenHash
	var storedHash string
	if err := conn.QueryRowContext(ctx, "SELECT token_hash FROM users WHERE id = ?", u2.ID).Scan(&storedHash); err != nil {
		t.Fatalf("query token_hash: %v", err)
	}
	if storedHash != auth.TokenHash(u2.Token) {
		t.Fatalf("token hash mismatch")
	}
	if _, err := users.RotateToken(ctx, 1, 1); !errors.Is(err, repo.ErrConflict) {
		t.Fatalf("expected ErrConflict rotating default user token, got %v", err)
	}
	rotated, err := users.RotateToken(ctx, u2.ID, 1)
	if err != nil || rotated.Token == u2.Token {
		t.Fatalf("rotate token failed: rotated=%+v err=%v", rotated, err)
	}

	// Journal
	journal := repo.NewJournalRepository(conn)
	if _, err := journal.Create(ctx, 1, model.JournalEntryCreate{
		Date:      "2026-05-19",
		Body:      "Invalid mood",
		MoodScore: intPtr(11),
	}); !errors.Is(err, repo.ErrValidation) {
		t.Fatalf("expected ErrValidation for mood_score=11, got %v", err)
	}
	j1, err := journal.Create(ctx, 1, model.JournalEntryCreate{
		Date:         "2026-05-19",
		Body:         "Good food day.",
		Tags:         []string{"recovery", "training"},
		MoodScore:    intPtr(7),
		StressScore:  intPtr(4),
		SleepQuality: intPtr(8),
	})
	if err != nil {
		t.Fatalf("create journal: %v", err)
	}
	if _, err := journal.Update(ctx, j1.ID, 1, model.JournalEntryUpdate{}); !errors.Is(err, repo.ErrBadRequest) {
		t.Fatalf("expected ErrBadRequest on empty journal update, got %v", err)
	}
	byTag, err := journal.ListByTag(ctx, 1, "RECOVERY")
	if err != nil || len(byTag) != 1 || byTag[0].ID != j1.ID {
		t.Fatalf("list by tag: %+v err=%v", byTag, err)
	}
	if _, err := journal.Update(ctx, j1.ID, u2.ID, model.JournalEntryUpdate{Body: model.Some("Hijack")}); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("expected ErrNotFound updating another user's journal, got %v", err)
	}
	if err := journal.Delete(ctx, j1.ID, 1); err != nil {
		t.Fatalf("delete journal: %v", err)
	}

	// Weight
	weight := repo.NewWeightRepository(conn)
	w1, err := weight.Create(ctx, 1, model.WeightEntryCreate{Date: "2026-05-18", WeightKg: 86.0})
	if err != nil {
		t.Fatalf("create weight 1: %v", err)
	}
	w2, err := weight.Create(ctx, 1, model.WeightEntryCreate{Date: "2026-05-19", WeightKg: 85.5})
	if err != nil {
		t.Fatalf("create weight 2: %v", err)
	}
	latest, err := weight.GetLatest(ctx, 1)
	if err != nil || latest.ID != w2.ID {
		t.Fatalf("expected latest weight %d, got %+v err=%v", w2.ID, latest, err)
	}
	wRange, err := weight.ListByDateRange(ctx, 1, "2026-05-18", "2026-05-19")
	if err != nil || len(wRange) != 2 {
		t.Fatalf("weight range: %+v err=%v", wRange, err)
	}
	wUpd, err := weight.Update(ctx, w1.ID, 1, model.WeightEntryUpdate{WeightKg: model.Some(85.8)})
	if err != nil || wUpd.WeightKg != 85.8 {
		t.Fatalf("update weight: %+v err=%v", wUpd, err)
	}
	if err := weight.Delete(ctx, w1.ID, u2.ID); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("expected ErrNotFound deleting another user's weight, got %v", err)
	}

	// Activity
	act := repo.NewActivityRepository(conn)
	if _, err := act.GetDaily(ctx, 1, "2026-01-01", nil); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing daily activity, got %v", err)
	}
	if err := act.UpsertDaily(ctx, 1, "2026-05-19", "apple_shortcuts", 5000, "2026-05-19T14:00:00-07:00", false); err != nil {
		t.Fatalf("upsert daily: %v", err)
	}
	daily, err := act.GetDaily(ctx, 1, "2026-05-19", nil)
	if err != nil || daily.Steps != 5000 || daily.AnomalyFlag {
		t.Fatalf("get daily: %+v err=%v", daily, err)
	}

	// Delete user2
	if err := users.Delete(ctx, u2.ID); err != nil {
		t.Fatalf("delete user2: %v", err)
	}
	if err := users.Delete(ctx, u2.ID); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("expected ErrNotFound deleting already-deleted user, got %v", err)
	}
}

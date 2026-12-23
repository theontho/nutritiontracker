package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/repo"
)

// SnapshotCatalogVersionKey is the content-hash key embedded in food snapshots to detect catalog updates.
const SnapshotCatalogVersionKey = "_catalog_version"

// ComputeEntryNutrients scales a food's per-100g nutrients to grams.
func ComputeEntryNutrients(food model.FoodOut, grams float64) map[string]any {
	return nutrientsToAnyMap(ScaleNutrients(food.NutrientsPer100, grams/100.0))
}

// ComputeEntryNutrientsFromMap scales a food snapshot map's per-100g nutrients to grams.
func ComputeEntryNutrientsFromMap(food map[string]any, grams float64) map[string]any {
	return ScaleNutrientsMap(food, grams/100.0)
}

// BuildFoodSnapshot builds an immutable food snapshot map with a deterministic SHA-256 _catalog_version.
func BuildFoodSnapshot(food model.FoodOut) (map[string]any, error) {
	raw, err := json.Marshal(food)
	if err != nil {
		return nil, fmt.Errorf("marshal food for snapshot: %w", err)
	}
	var snapshot map[string]any
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return nil, fmt.Errorf("unmarshal food snapshot map: %w", err)
	}
	delete(snapshot, "created_at")
	delete(snapshot, "updated_at")

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(snapshot); err != nil {
		return nil, fmt.Errorf("canonicalize food snapshot: %w", err)
	}
	canonical := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	digest := sha256.Sum256(canonical)
	snapshot[SnapshotCatalogVersionKey] = "sha256:" + hex.EncodeToString(digest[:])
	return snapshot, nil
}

// DiaryService coordinates logging, updating, deleting, and recomputing diary entries.
type DiaryService struct {
	diary *repo.DiaryRepository
	foods *repo.FoodRepository
}

func NewDiaryService(diaryRepo *repo.DiaryRepository, foodRepo *repo.FoodRepository) *DiaryService {
	return &DiaryService{
		diary: diaryRepo,
		foods: foodRepo,
	}
}

// LogEntry validates the request, converts units to grams, computes nutrients, snapshots the food, and inserts the entry.
func (s *DiaryService) LogEntry(
	ctx context.Context,
	userID int64,
	date string,
	input model.DiaryEntryCreate,
) (*model.DiaryEntry, error) {
	if err := model.ValidateISODate(date); err != nil {
		return nil, repo.Validation(err.Error())
	}
	eatenAt, err := input.Validate()
	if err != nil {
		return nil, repo.Validation(err.Error())
	}
	if eatenAt != nil && eatenAt.Format("2006-01-02") != date {
		return nil, repo.Validation("Diary date must match the local date in eaten_at")
	}

	food, err := s.foods.GetByID(ctx, input.FoodID, &userID)
	if err != nil {
		return nil, err
	}

	conv, err := ConvertToGrams(
		input.Amount,
		input.Unit,
		food.DensityGPerML,
		food.ServingQuantity,
		food.ServingUnit,
	)
	if err != nil {
		return nil, err
	}

	nutrients := ComputeEntryNutrients(*food, conv.Grams)
	snapshot, err := BuildFoodSnapshot(*food)
	if err != nil {
		return nil, err
	}

	entryID, err := s.diary.Create(ctx, repo.DiaryCreateParams{
		UserID:         userID,
		Date:           date,
		MealType:       input.MealType,
		FoodID:         input.FoodID,
		FoodSnapshot:   snapshot,
		FoodName:       food.Name,
		Amount:         input.Amount,
		Unit:           input.Unit,
		Grams:          conv.Grams,
		AmountMethod:   input.AmountMethod,
		CustomQuantity: input.CustomQuantity,
		CustomUnitName: input.CustomUnitName,
		NutrientsTotal: nutrients,
		CreatedAt:      eatenAt,
	})
	if err != nil {
		return nil, err
	}
	return s.diary.GetByID(ctx, entryID)
}

// UpdateEntry updates an owned diary entry, recomputing grams and nutrients when amount or unit changes.
func (s *DiaryService) UpdateEntry(
	ctx context.Context,
	userID, entryID int64,
	input model.DiaryEntryUpdate,
) (*model.DiaryEntry, error) {
	eatenAt, err := input.Validate()
	if err != nil {
		return nil, repo.Validation(err.Error())
	}

	existing, err := s.diary.GetByID(ctx, entryID)
	if err != nil {
		return nil, err
	}
	if existing.UserID != userID {
		return nil, repo.NotFound("Entry not found")
	}

	params := repo.DiaryUpdateParams{
		Date:           input.Date,
		MealType:       input.MealType,
		Amount:         input.Amount,
		Unit:           input.Unit,
		AmountMethod:   input.AmountMethod,
		CustomQuantity: input.CustomQuantity,
		CustomUnitName: input.CustomUnitName,
	}

	if eatenAt != nil {
		if !params.Date.Set || !params.Date.Valid {
			params.Date = model.Some(eatenAt.Format("2006-01-02"))
		}
		params.CreatedAt = model.Some(*eatenAt)
	}

	if (input.Amount.Set && input.Amount.Valid) || (input.Unit.Set && input.Unit.Valid) {
		amount := existing.Amount
		if input.Amount.Set && input.Amount.Valid {
			amount = input.Amount.Value
		}
		unit := existing.Unit
		if input.Unit.Set && input.Unit.Valid {
			unit = input.Unit.Value
		}
		conv, err := ConvertToGrams(
			amount,
			unit,
			optionalFloatFromMap(existing.FoodSnapshot, "density_g_per_ml"),
			optionalFloatFromMap(existing.FoodSnapshot, "serving_quantity"),
			optionalStringFromMap(existing.FoodSnapshot, "serving_unit"),
		)
		if err != nil {
			return nil, err
		}
		params.Grams = model.Some(conv.Grams)
		params.NutrientsTotal = model.Some(ComputeEntryNutrientsFromMap(existing.FoodSnapshot, conv.Grams))
	}

	if err := s.diary.Update(ctx, entryID, params); err != nil {
		return nil, err
	}
	return s.diary.GetByID(ctx, entryID)
}

// DeleteEntry deletes an owned diary entry.
func (s *DiaryService) DeleteEntry(ctx context.Context, userID, entryID int64) error {
	existing, err := s.diary.GetByID(ctx, entryID)
	if err != nil {
		return err
	}
	if existing.UserID != userID {
		return repo.NotFound("Entry not found")
	}
	return s.diary.Delete(ctx, entryID)
}

type recomputeDiaryRow struct {
	entryID      int64
	foodID       int64
	grams        float64
	savedVersion string
}

type recomputeRecipeRow struct {
	id           int64
	servings     float64
	totalWeightG float64
	ingredients  []model.RecipeIngredient
}

func loadRecomputeDiaryRows(ctx context.Context, tx *sql.Tx) ([]recomputeDiaryRow, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, food_id, grams, food_snapshot
		FROM diary_entries
		ORDER BY id
	`)
	if err != nil {
		return nil, fmt.Errorf("query diary entries for recompute: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var entries []recomputeDiaryRow
	for rows.Next() {
		var r recomputeDiaryRow
		var snapRaw string
		if err := rows.Scan(&r.entryID, &r.foodID, &r.grams, &snapRaw); err != nil {
			return nil, fmt.Errorf("scan diary entry for recompute: %w", err)
		}
		var saved map[string]any
		if err := json.Unmarshal([]byte(snapRaw), &saved); err != nil || saved == nil {
			return nil, fmt.Errorf("diary entry %d has a malformed food snapshot", r.entryID)
		}
		if v, ok := saved[SnapshotCatalogVersionKey].(string); ok {
			r.savedVersion = v
		}
		entries = append(entries, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate diary entries for recompute: %w", err)
	}
	return entries, nil
}

func loadRecomputeRecipeRows(ctx context.Context, tx *sql.Tx) ([]recomputeRecipeRow, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, servings, total_weight_g, ingredients
		FROM recipes
		ORDER BY id
	`)
	if err != nil {
		return nil, fmt.Errorf("query recipes for recompute: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var recipes []recomputeRecipeRow
	for rows.Next() {
		var rec recomputeRecipeRow
		var ingRaw string
		if err := rows.Scan(&rec.id, &rec.servings, &rec.totalWeightG, &ingRaw); err != nil {
			return nil, fmt.Errorf("scan recipe for recompute: %w", err)
		}
		if err := json.Unmarshal([]byte(ingRaw), &rec.ingredients); err != nil {
			return nil, fmt.Errorf("unmarshal recipe %d ingredients: %w", rec.id, err)
		}
		recipes = append(recipes, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recipes for recompute: %w", err)
	}
	return recipes, nil
}

// RecomputeSnapshots refreshes all diary entries and recipes whose food snapshot _catalog_version differs from the current food catalog.
func RecomputeSnapshots(ctx context.Context, conn *sql.DB) (diaryCount int, recipeCount int, err error) {
	foodRepo := repo.NewFoodRepository(conn)

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("begin recompute tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	entries, err := loadRecomputeDiaryRows(ctx, tx)
	if err != nil {
		return 0, 0, err
	}
	recipes, err := loadRecomputeRecipeRows(ctx, tx)
	if err != nil {
		return 0, 0, err
	}

	// Cache current foods and their fresh snapshots by food ID.
	foodCache := make(map[int64]*model.FoodOut)
	snapCache := make(map[int64]map[string]any)
	getFoodAndSnap := func(foodID int64) (*model.FoodOut, map[string]any, error) {
		if f, ok := foodCache[foodID]; ok {
			return f, snapCache[foodID], nil
		}
		f, err := foodRepo.GetByIDTx(ctx, tx, foodID, nil)
		if err != nil {
			return nil, nil, err
		}
		snap, err := BuildFoodSnapshot(*f)
		if err != nil {
			return nil, nil, err
		}
		foodCache[foodID] = f
		snapCache[foodID] = snap
		return f, snap, nil
	}

	for _, entry := range entries {
		food, snap, err := getFoodAndSnap(entry.foodID)
		if err != nil {
			return 0, 0, fmt.Errorf("diary entry %d food %d: %w", entry.entryID, entry.foodID, err)
		}
		freshVersion, _ := snap[SnapshotCatalogVersionKey].(string)
		if entry.savedVersion == freshVersion {
			continue
		}
		nutrients := ComputeEntryNutrients(*food, entry.grams)
		snapJSON, err := json.Marshal(snap)
		if err != nil {
			return 0, 0, fmt.Errorf("marshal refreshed snapshot: %w", err)
		}
		nutrientsJSON, err := json.Marshal(nutrients)
		if err != nil {
			return 0, 0, fmt.Errorf("marshal refreshed nutrients: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE diary_entries
			SET food_snapshot = ?, food_name = ?, nutrients_total = ?,
			    updated_at = datetime('now')
			WHERE id = ?
		`, string(snapJSON), food.Name, string(nutrientsJSON), entry.entryID); err != nil {
			return 0, 0, fmt.Errorf("update diary entry %d snapshot: %w", entry.entryID, err)
		}
		diaryCount++
	}

	for _, rec := range recipes {
		changed := false
		for i := range rec.ingredients {
			ing := &rec.ingredients[i]
			_, snap, err := getFoodAndSnap(ing.FoodID)
			if err != nil {
				return 0, 0, fmt.Errorf("recipe %d references missing food %d: %w", rec.id, ing.FoodID, err)
			}
			freshVersion, _ := snap[SnapshotCatalogVersionKey].(string)
			var savedVersion string
			if ing.FoodSnapshot != nil {
				savedVersion, _ = ing.FoodSnapshot[SnapshotCatalogVersionKey].(string)
			}
			if savedVersion != freshVersion {
				ing.FoodSnapshot = snap
				changed = true
			}
		}
		if !changed {
			continue
		}
		per100, perServing := ComputeRecipeNutrients(rec.ingredients, rec.totalWeightG, rec.servings)
		ingJSON, err := json.Marshal(rec.ingredients)
		if err != nil {
			return 0, 0, fmt.Errorf("marshal recipe %d ingredients: %w", rec.id, err)
		}
		per100JSON, err := json.Marshal(per100)
		if err != nil {
			return 0, 0, fmt.Errorf("marshal recipe %d per_100: %w", rec.id, err)
		}
		perServingJSON, err := json.Marshal(perServing)
		if err != nil {
			return 0, 0, fmt.Errorf("marshal recipe %d per_serving: %w", rec.id, err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE recipes
			SET ingredients = ?, nutrients_per_100 = ?, nutrients_per_serving = ?,
			    updated_at = datetime('now')
			WHERE id = ?
		`, string(ingJSON), string(per100JSON), string(perServingJSON), rec.id); err != nil {
			return 0, 0, fmt.Errorf("update recipe %d snapshot: %w", rec.id, err)
		}
		recipeCount++
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("commit recompute tx: %w", err)
	}
	return diaryCount, recipeCount, nil
}

func optionalFloatFromMap(m map[string]any, key string) *float64 {
	if m == nil {
		return nil
	}
	raw, ok := m[key]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case float64:
		return &v
	case int:
		f := float64(v)
		return &f
	case int64:
		f := float64(v)
		return &f
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return &f
		}
	}
	return nil
}

func optionalStringFromMap(m map[string]any, key string) *string {
	if m == nil {
		return nil
	}
	raw, ok := m[key]
	if !ok || raw == nil {
		return nil
	}
	if s, ok := raw.(string); ok {
		return &s
	}
	return nil
}

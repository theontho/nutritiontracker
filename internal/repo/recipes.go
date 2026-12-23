package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/theontho/nutritiontracker/internal/model"
)

// RecipeCreateParams holds persistence parameters for creating a recipe.
type RecipeCreateParams struct {
	UserID              int64
	Name                string
	IsPrivate           bool
	Servings            float64
	TotalWeightG        float64
	Ingredients         []model.RecipeIngredient
	NutrientsPer100     map[string]any
	NutrientsPerServing map[string]any
}

// RecipeUpdateParams holds partial update fields for a recipe.
type RecipeUpdateParams struct {
	Name                model.Optional[string]
	IsPrivate           model.Optional[bool]
	Servings            model.Optional[float64]
	TotalWeightG        model.Optional[float64]
	Ingredients         model.Optional[[]model.RecipeIngredient]
	NutrientsPer100     model.Optional[map[string]any]
	NutrientsPerServing model.Optional[map[string]any]
}

// RecipeRepository manages recipes persistence.
type RecipeRepository struct {
	db *sql.DB
}

func NewRecipeRepository(conn *sql.DB) *RecipeRepository {
	return &RecipeRepository{db: conn}
}

const recipeSelectSQL = `
	SELECT id, user_id, is_private, name, servings, total_weight_g,
	       ingredients, nutrients_per_100, nutrients_per_serving,
	       created_at, updated_at
	FROM recipes
`

// Create inserts a new recipe and returns its ID.
func (r *RecipeRepository) Create(ctx context.Context, p RecipeCreateParams) (int64, error) {
	ingredients := p.Ingredients
	if ingredients == nil {
		ingredients = []model.RecipeIngredient{}
	}
	per100 := p.NutrientsPer100
	if per100 == nil {
		per100 = map[string]any{}
	}
	perServing := p.NutrientsPerServing
	if perServing == nil {
		perServing = map[string]any{}
	}
	ingJSON, err := json.Marshal(ingredients)
	if err != nil {
		return 0, fmt.Errorf("marshal recipe ingredients: %w", err)
	}
	per100JSON, err := json.Marshal(per100)
	if err != nil {
		return 0, fmt.Errorf("marshal nutrients_per_100: %w", err)
	}
	perServingJSON, err := json.Marshal(perServing)
	if err != nil {
		return 0, fmt.Errorf("marshal nutrients_per_serving: %w", err)
	}

	res, err := r.db.ExecContext(ctx, `
		INSERT INTO recipes
			(user_id, name, is_private, servings, total_weight_g,
			 ingredients, nutrients_per_100, nutrients_per_serving)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`,
		p.UserID,
		p.Name,
		boolToInt(p.IsPrivate),
		p.Servings,
		p.TotalWeightG,
		string(ingJSON),
		string(per100JSON),
		string(perServingJSON),
	)
	if err != nil {
		return 0, fmt.Errorf("insert recipe: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("recipe last insert id: %w", err)
	}
	return id, nil
}

// GetByID retrieves a recipe by ID.
func (r *RecipeRepository) GetByID(ctx context.Context, recipeID int64) (*model.Recipe, error) {
	rec, err := scanRecipe(r.db.QueryRowContext(ctx, recipeSelectSQL+" WHERE id = ?", recipeID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Recipe not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get recipe %d: %w", recipeID, err)
	}
	return rec, nil
}

// GetByIDForUser retrieves a recipe by ID only if it belongs to userID.
func (r *RecipeRepository) GetByIDForUser(ctx context.Context, recipeID, userID int64) (*model.Recipe, error) {
	rec, err := r.GetByID(ctx, recipeID)
	if err != nil {
		return nil, err
	}
	if rec.UserID != userID {
		return nil, NotFound("Recipe not found")
	}
	return rec, nil
}

// List returns recipes belonging to userID ordered by created_at descending.
func (r *RecipeRepository) List(ctx context.Context, userID int64, limit, offset int) ([]model.Recipe, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := r.db.QueryContext(
		ctx,
		recipeSelectSQL+" WHERE user_id = ? ORDER BY created_at DESC LIMIT ? OFFSET ?",
		userID, limit, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("list recipes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.Recipe, 0)
	for rows.Next() {
		rec, err := scanRecipe(rows)
		if err != nil {
			return nil, fmt.Errorf("scan recipe: %w", err)
		}
		out = append(out, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recipes: %w", err)
	}
	return out, nil
}

// Update applies partial updates to a recipe.
func (r *RecipeRepository) Update(ctx context.Context, recipeID int64, p RecipeUpdateParams) error {
	sets := make([]string, 0, 7)
	args := make([]any, 0, 8)

	if p.Name.Set && p.Name.Valid {
		sets = append(sets, "name = ?")
		args = append(args, p.Name.Value)
	}
	if p.IsPrivate.Set && p.IsPrivate.Valid {
		sets = append(sets, "is_private = ?")
		args = append(args, boolToInt(p.IsPrivate.Value))
	}
	if p.Servings.Set && p.Servings.Valid {
		sets = append(sets, "servings = ?")
		args = append(args, p.Servings.Value)
	}
	if p.TotalWeightG.Set && p.TotalWeightG.Valid {
		sets = append(sets, "total_weight_g = ?")
		args = append(args, p.TotalWeightG.Value)
	}
	if p.Ingredients.Set && p.Ingredients.Valid {
		ings := p.Ingredients.Value
		if ings == nil {
			ings = []model.RecipeIngredient{}
		}
		raw, err := json.Marshal(ings)
		if err != nil {
			return fmt.Errorf("marshal recipe ingredients: %w", err)
		}
		sets = append(sets, "ingredients = ?")
		args = append(args, string(raw))
	}
	if p.NutrientsPer100.Set && p.NutrientsPer100.Valid {
		raw, err := json.Marshal(p.NutrientsPer100.Value)
		if err != nil {
			return fmt.Errorf("marshal nutrients_per_100: %w", err)
		}
		sets = append(sets, "nutrients_per_100 = ?")
		args = append(args, string(raw))
	}
	if p.NutrientsPerServing.Set && p.NutrientsPerServing.Valid {
		raw, err := json.Marshal(p.NutrientsPerServing.Value)
		if err != nil {
			return fmt.Errorf("marshal nutrients_per_serving: %w", err)
		}
		sets = append(sets, "nutrients_per_serving = ?")
		args = append(args, string(raw))
	}

	if len(sets) == 0 {
		return nil
	}
	args = append(args, recipeID)
	query := fmt.Sprintf("UPDATE recipes SET %s, updated_at = datetime('now') WHERE id = ?", strings.Join(sets, ", "))
	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("update recipe %d: %w", recipeID, err)
	}
	return nil
}

// Delete removes a recipe by ID.
func (r *RecipeRepository) Delete(ctx context.Context, recipeID int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM recipes WHERE id = ?", recipeID)
	if err != nil {
		return fmt.Errorf("delete recipe %d: %w", recipeID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete recipe rows affected: %w", err)
	}
	if n == 0 {
		return NotFound("Recipe not found")
	}
	return nil
}

func scanRecipe(sc rowScanner) (*model.Recipe, error) {
	var rec model.Recipe
	var isPrivate int
	var ingRaw, per100Raw, perServingRaw, createdRaw, updatedRaw string
	if err := sc.Scan(
		&rec.ID,
		&rec.UserID,
		&isPrivate,
		&rec.Name,
		&rec.Servings,
		&rec.TotalWeightG,
		&ingRaw,
		&per100Raw,
		&perServingRaw,
		&createdRaw,
		&updatedRaw,
	); err != nil {
		return nil, err
	}
	rec.IsPrivate = isPrivate != 0
	if err := json.Unmarshal([]byte(ingRaw), &rec.Ingredients); err != nil {
		return nil, fmt.Errorf("unmarshal recipe ingredients: %w", err)
	}
	if rec.Ingredients == nil {
		rec.Ingredients = []model.RecipeIngredient{}
	}
	if err := json.Unmarshal([]byte(per100Raw), &rec.NutrientsPer100); err != nil {
		return nil, fmt.Errorf("unmarshal nutrients_per_100: %w", err)
	}
	if rec.NutrientsPer100 == nil {
		rec.NutrientsPer100 = map[string]any{}
	}
	if err := json.Unmarshal([]byte(perServingRaw), &rec.NutrientsPerServing); err != nil {
		return nil, fmt.Errorf("unmarshal nutrients_per_serving: %w", err)
	}
	if rec.NutrientsPerServing == nil {
		rec.NutrientsPerServing = map[string]any{}
	}
	rec.CreatedAt = model.FormatSQLiteTimestamp(createdRaw)
	rec.UpdatedAt = model.FormatSQLiteTimestamp(updatedRaw)
	return &rec, nil
}

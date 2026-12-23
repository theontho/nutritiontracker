package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/repo"
)

// ComputeRecipeNutrients computes per-100g and per-serving nutrient maps from resolved recipe ingredients.
func ComputeRecipeNutrients(
	ingredients []model.RecipeIngredient,
	totalWeightG, servings float64,
) (per100 map[string]any, perServing map[string]any) {
	scaled := make([]model.NutrientsPer100, len(ingredients))
	for i, ing := range ingredients {
		base := model.NutrientsFromMap(ing.FoodSnapshot)
		scaled[i] = ScaleNutrients(base, ing.Grams/100.0)
	}
	totals := SumNutrients(scaled, true)
	per100 = nutrientsToAnyMap(ScaleNutrients(totals, 100.0/totalWeightG))
	perServing = nutrientsToAnyMap(ScaleNutrients(totals, 1.0/servings))
	return per100, perServing
}

// RecipeService coordinates ingredient resolution, nutrient computation, and recipe CRUD.
type RecipeService struct {
	recipes *repo.RecipeRepository
	foods   *repo.FoodRepository
}

func NewRecipeService(recipeRepo *repo.RecipeRepository, foodRepo *repo.FoodRepository) *RecipeService {
	return &RecipeService{
		recipes: recipeRepo,
		foods:   foodRepo,
	}
}

// ResolveIngredients fetches each referenced food, converts amounts to grams, and builds food snapshots.
func (s *RecipeService) ResolveIngredients(
	ctx context.Context,
	userID int64,
	inputs []model.RecipeIngredientInput,
) ([]model.RecipeIngredient, error) {
	resolved := make([]model.RecipeIngredient, 0, len(inputs))
	for _, ing := range inputs {
		food, err := s.foods.GetByID(ctx, ing.FoodID, &userID)
		if err != nil {
			if errors.Is(err, repo.ErrNotFound) {
				return nil, repo.NotFound(fmt.Sprintf("Food %d not found", ing.FoodID))
			}
			return nil, err
		}
		conv, err := ConvertToGrams(
			ing.Amount,
			ing.Unit,
			food.DensityGPerML,
			food.ServingQuantity,
			food.ServingUnit,
		)
		if err != nil {
			return nil, err
		}
		snap, err := BuildFoodSnapshot(*food)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, model.RecipeIngredient{
			FoodID:       ing.FoodID,
			Amount:       ing.Amount,
			Unit:         ing.Unit,
			FoodSnapshot: snap,
			Grams:        conv.Grams,
		})
	}
	return resolved, nil
}

// CreateRecipe resolves ingredients, computes recipe nutrition, and persists the recipe.
func (s *RecipeService) CreateRecipe(ctx context.Context, userID int64, input model.RecipeCreate) (*model.Recipe, error) {
	if input.Name == "" {
		return nil, repo.Validation("name is required")
	}
	if input.TotalWeightG <= 0 {
		return nil, repo.Validation("total_weight_g must be greater than 0")
	}
	if input.Servings <= 0 {
		return nil, repo.Validation("servings must be greater than 0")
	}

	resolved, err := s.ResolveIngredients(ctx, userID, input.Ingredients)
	if err != nil {
		return nil, err
	}
	per100, perServing := ComputeRecipeNutrients(resolved, input.TotalWeightG, input.Servings)

	id, err := s.recipes.Create(ctx, repo.RecipeCreateParams{
		UserID:              userID,
		Name:                input.Name,
		IsPrivate:           input.IsPrivate,
		Servings:            input.Servings,
		TotalWeightG:        input.TotalWeightG,
		Ingredients:         resolved,
		NutrientsPer100:     per100,
		NutrientsPerServing: perServing,
	})
	if err != nil {
		return nil, err
	}
	return s.recipes.GetByID(ctx, id)
}

// UpdateRecipe updates an owned recipe, recomputing nutrients when ingredients are updated.
func (s *RecipeService) UpdateRecipe(
	ctx context.Context,
	userID, recipeID int64,
	input model.RecipeUpdate,
) (*model.Recipe, error) {
	existing, err := s.recipes.GetByIDForUser(ctx, recipeID, userID)
	if err != nil {
		return nil, err
	}

	params := repo.RecipeUpdateParams{
		Name:         input.Name,
		IsPrivate:    input.IsPrivate,
		Servings:     input.Servings,
		TotalWeightG: input.TotalWeightG,
	}

	if input.Ingredients.Set && input.Ingredients.Valid {
		resolved, err := s.ResolveIngredients(ctx, userID, input.Ingredients.Value)
		if err != nil {
			return nil, err
		}
		totalWeight := existing.TotalWeightG
		if input.TotalWeightG.Set && input.TotalWeightG.Valid {
			totalWeight = input.TotalWeightG.Value
		}
		servings := existing.Servings
		if input.Servings.Set && input.Servings.Valid {
			servings = input.Servings.Value
		}
		if totalWeight <= 0 {
			return nil, repo.Validation("total_weight_g must be greater than 0")
		}
		if servings <= 0 {
			return nil, repo.Validation("servings must be greater than 0")
		}
		per100, perServing := ComputeRecipeNutrients(resolved, totalWeight, servings)
		params.Ingredients = model.Some(resolved)
		params.NutrientsPer100 = model.Some(per100)
		params.NutrientsPerServing = model.Some(perServing)
	}

	if err := s.recipes.Update(ctx, recipeID, params); err != nil {
		return nil, err
	}
	return s.recipes.GetByID(ctx, recipeID)
}

// DeleteRecipe deletes an owned recipe.
func (s *RecipeService) DeleteRecipe(ctx context.Context, userID, recipeID int64) error {
	if _, err := s.recipes.GetByIDForUser(ctx, recipeID, userID); err != nil {
		return err
	}
	return s.recipes.Delete(ctx, recipeID)
}

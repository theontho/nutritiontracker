package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/repo"
)

// AvailableInventoryStatuses are inventory statuses that satisfy a recipe ingredient without shopping.
var AvailableInventoryStatuses = map[string]bool{
	"have":     true,
	"use_soon": true,
	"staple":   true,
}

// MissingRequiredPenalty is subtracted from a meal's score for each missing or out required ingredient.
const MissingRequiredPenalty = -12

// MealMatchFilters holds optional preference filters when ranking favorite meals.
type MealMatchFilters struct {
	Effort *string
	Tag    *string
}

// GeneratedShoppingItem represents an ingredient to add to the shopping list for planned meals.
type GeneratedShoppingItem struct {
	CanonicalName string
	DisplayName   string
	Source        string
	LinkedMealIDs []int64
}

// CanonicalizeIngredientName trims, lowercases, and collapses whitespace in an ingredient name.
func CanonicalizeIngredientName(name string) string {
	return repo.CanonicalizeIngredientName(name)
}

// RankFavoriteMeals scores and ranks favorite meals against current kitchen inventory using the current UTC time.
func RankFavoriteMeals(
	meals []model.FavoriteMeal,
	inventory []model.InventoryItem,
	filters MealMatchFilters,
) []model.MealMatch {
	return RankFavoriteMealsAt(meals, inventory, filters, time.Now().UTC())
}

// RankFavoriteMealsAt scores and ranks favorite meals against inventory relative to now.
func RankFavoriteMealsAt(
	meals []model.FavoriteMeal,
	inventory []model.InventoryItem,
	filters MealMatchFilters,
	now time.Time,
) []model.MealMatch {
	invMap := make(map[string]model.InventoryItem, len(inventory))
	for _, item := range inventory {
		invMap[item.CanonicalName] = item
	}

	results := make([]model.MealMatch, 0, len(meals))
	for _, meal := range meals {
		score := meal.FavoriteScore
		breakdown := []map[string]any{
			{"reason": "favorite_score", "points": score},
		}
		availableRequired := []string{}
		missingRequired := []string{}
		availableOptional := []string{}
		useSoon := []string{}
		maybe := []string{}
		out := []string{}

		for _, ing := range meal.Ingredients {
			canonical := ing.CanonicalName
			display := ing.DisplayName
			role := ing.Role
			status := "missing"
			if inv, ok := invMap[canonical]; ok {
				status = inv.Status
			}

			if status == "use_soon" {
				score += 8
				breakdown = append(breakdown, map[string]any{
					"reason": "use_soon:" + canonical,
					"points": 8,
				})
				useSoon = append(useSoon, display)
			}

			if AvailableInventoryStatuses[status] {
				if role == "required" {
					score += 5
					breakdown = append(breakdown, map[string]any{
						"reason": "required_available:" + canonical,
						"points": 5,
					})
					availableRequired = append(availableRequired, display)
				} else {
					score += 2
					breakdown = append(breakdown, map[string]any{
						"reason": "optional_available:" + canonical,
						"points": 2,
					})
					availableOptional = append(availableOptional, display)
				}
			} else if status == "maybe" {
				score -= 2
				breakdown = append(breakdown, map[string]any{
					"reason": "maybe:" + canonical,
					"points": -2,
				})
				maybe = append(maybe, display)
			} else if status == "out" {
				points := -1
				if role == "required" {
					points = MissingRequiredPenalty
				}
				score += points
				breakdown = append(breakdown, map[string]any{
					"reason": "out:" + canonical,
					"points": points,
				})
				out = append(out, display)
				if role == "required" {
					missingRequired = append(missingRequired, display)
				}
			} else if role == "required" {
				score += MissingRequiredPenalty
				breakdown = append(breakdown, map[string]any{
					"reason": "missing_required:" + canonical,
					"points": MissingRequiredPenalty,
				})
				missingRequired = append(missingRequired, display)
			}
		}

		if filters.Effort != nil && *filters.Effort != "" {
			if meal.Effort == nil || *meal.Effort != *filters.Effort {
				score -= 3
				breakdown = append(breakdown, map[string]any{
					"reason": "effort_mismatch",
					"points": -3,
				})
			}
		}

		if filters.Tag != nil && *filters.Tag != "" {
			if !slices.Contains(meal.Tags, *filters.Tag) {
				score -= 4
				breakdown = append(breakdown, map[string]any{
					"reason": "missing_tag:" + *filters.Tag,
					"points": -4,
				})
			}
		}

		if days, ok := daysSince(meal.LastMadeAt, now); ok && days < 3 {
			score -= 4
			breakdown = append(breakdown, map[string]any{
				"reason": "recently_made",
				"points": -4,
			})
		}

		results = append(results, model.MealMatch{
			MealID:                       meal.ID,
			MealName:                     meal.Name,
			Score:                        score,
			AvailableRequiredIngredients: availableRequired,
			MissingRequiredIngredients:   missingRequired,
			AvailableOptionalIngredients: availableOptional,
			UseSoonIngredients:           useSoon,
			MaybeIngredients:             maybe,
			OutIngredients:               out,
			ScoreBreakdown:               breakdown,
		})
	}

	sort.SliceStable(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})
	return results
}

func daysSince(isoValue *string, now time.Time) (int, bool) {
	if isoValue == nil || strings.TrimSpace(*isoValue) == "" {
		return 0, false
	}
	raw := strings.TrimSpace(*isoValue)
	var then time.Time
	var parsed bool
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05.999999",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			then = t
			parsed = true
			break
		}
	}
	if !parsed {
		return 0, false
	}
	diff := now.UTC().Sub(then.UTC())
	if diff <= 0 {
		return 0, true
	}
	return int(diff / (24 * time.Hour)), true
}

// GenerateShoppingItemsForMeals returns required ingredients missing from available inventory, sorted by display name.
func GenerateShoppingItemsForMeals(
	meals []model.FavoriteMeal,
	inventory []model.InventoryItem,
) []GeneratedShoppingItem {
	invMap := make(map[string]model.InventoryItem, len(inventory))
	for _, item := range inventory {
		invMap[item.CanonicalName] = item
	}

	pending := make(map[string]*GeneratedShoppingItem)
	for _, meal := range meals {
		for _, ing := range meal.Ingredients {
			if ing.Role != "required" {
				continue
			}
			if inv, ok := invMap[ing.CanonicalName]; ok && AvailableInventoryStatuses[inv.Status] {
				continue
			}
			entry, exists := pending[ing.CanonicalName]
			if !exists {
				entry = &GeneratedShoppingItem{
					CanonicalName: ing.CanonicalName,
					DisplayName:   ing.DisplayName,
					Source:        "meal_plan",
					LinkedMealIDs: []int64{},
				}
				pending[ing.CanonicalName] = entry
			}
			if !slices.Contains(entry.LinkedMealIDs, meal.ID) {
				entry.LinkedMealIDs = append(entry.LinkedMealIDs, meal.ID)
			}
		}
	}

	out := make([]GeneratedShoppingItem, 0, len(pending))
	for _, item := range pending {
		out = append(out, *item)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].DisplayName) < strings.ToLower(out[j].DisplayName)
	})
	return out
}

// KitchenService coordinates kitchen repository operations with meal matching and shopping list generation.
type KitchenService struct {
	repo *repo.KitchenRepository
}

func NewKitchenService(kitchenRepo *repo.KitchenRepository) *KitchenService {
	return &KitchenService{repo: kitchenRepo}
}

// UpsertInventory validates and upserts an inventory item using its canonical name.
func (s *KitchenService) UpsertInventory(ctx context.Context, userID int64, input model.InventoryItemCreate) (*model.InventoryItem, error) {
	if err := input.NormalizeAndValidate(); err != nil {
		return nil, repo.Validation(err.Error())
	}
	return s.repo.UpsertInventoryItem(ctx, repo.InventoryUpsertParams{
		UserID:        userID,
		DisplayName:   strings.TrimSpace(input.Name),
		CanonicalName: CanonicalizeIngredientName(input.Name),
		Status:        input.Status,
		Location:      input.Location,
		Category:      input.Category,
		Notes:         input.Notes,
	})
}

// CreateFavoriteMeal validates and stores a favorite meal with canonicalized ingredients.
func (s *KitchenService) CreateFavoriteMeal(ctx context.Context, userID int64, input model.FavoriteMealCreate) (*model.FavoriteMeal, error) {
	if err := input.NormalizeAndValidate(); err != nil {
		return nil, repo.Validation(err.Error())
	}
	ings := make([]model.FavoriteMealIngredient, 0, len(input.Ingredients))
	for _, item := range input.Ingredients {
		ings = append(ings, model.FavoriteMealIngredient{
			CanonicalName: CanonicalizeIngredientName(item.Name),
			DisplayName:   strings.TrimSpace(item.Name),
			Role:          item.Role,
			Category:      item.Category,
		})
	}
	return s.repo.CreateFavoriteMeal(ctx, repo.FavoriteMealCreateParams{
		UserID:              userID,
		Name:                input.Name,
		IsPrivate:           input.IsPrivate,
		Tags:                input.Tags,
		PrepTimeMinutes:     input.PrepTimeMinutes,
		Effort:              input.Effort,
		FavoriteScore:       input.FavoriteScore,
		NutritionTemplateID: input.NutritionTemplateID,
		Ingredients:         ings,
	})
}

// MatchMeals loads a user's favorite meals and inventory and returns ranked meal matches.
func (s *KitchenService) MatchMeals(ctx context.Context, userID int64, filters MealMatchFilters) ([]model.MealMatch, error) {
	meals, err := s.repo.ListFavoriteMeals(ctx, userID)
	if err != nil {
		return nil, err
	}
	inventory, err := s.repo.ListInventory(ctx, userID, repo.InventoryFilter{})
	if err != nil {
		return nil, err
	}
	return RankFavoriteMeals(meals, inventory, filters), nil
}

// AddShoppingItem validates and upserts a shopping list item.
func (s *KitchenService) AddShoppingItem(ctx context.Context, userID int64, input model.ShoppingListItemCreate) (*model.ShoppingListItem, error) {
	if err := input.NormalizeAndValidate(); err != nil {
		return nil, repo.Validation(err.Error())
	}
	return s.repo.UpsertShoppingListItem(ctx, repo.ShoppingItemUpsertParams{
		UserID:        userID,
		DisplayName:   strings.TrimSpace(input.Name),
		CanonicalName: CanonicalizeIngredientName(input.Name),
		Source:        input.Source,
		LinkedMealIDs: input.LinkedMealIDs,
		Notes:         input.Notes,
	})
}

// GenerateShoppingList resolves the selected favorite meals, determines missing required ingredients, and upserts them into the shopping list.
func (s *KitchenService) GenerateShoppingList(ctx context.Context, userID int64, mealIDs []int64) ([]model.ShoppingListItem, error) {
	meals := make([]model.FavoriteMeal, 0, len(mealIDs))
	for _, mealID := range mealIDs {
		meal, err := s.repo.GetFavoriteMeal(ctx, userID, mealID)
		if err != nil {
			if errors.Is(err, repo.ErrNotFound) {
				return nil, repo.NotFound(fmt.Sprintf("Favorite meal %d not found", mealID))
			}
			return nil, err
		}
		meals = append(meals, *meal)
	}

	inventory, err := s.repo.ListInventory(ctx, userID, repo.InventoryFilter{})
	if err != nil {
		return nil, err
	}
	generated := GenerateShoppingItemsForMeals(meals, inventory)
	out := make([]model.ShoppingListItem, 0, len(generated))
	for _, item := range generated {
		saved, err := s.repo.UpsertShoppingListItem(ctx, repo.ShoppingItemUpsertParams{
			UserID:        userID,
			DisplayName:   item.DisplayName,
			CanonicalName: item.CanonicalName,
			Source:        item.Source,
			LinkedMealIDs: item.LinkedMealIDs,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, *saved)
	}
	return out, nil
}

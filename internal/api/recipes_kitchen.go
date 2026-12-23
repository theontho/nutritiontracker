package api

import (
	"net/http"
	"time"

	"github.com/theontho/nutritiontracker/internal/auth"
	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/repo"
	"github.com/theontho/nutritiontracker/internal/service"
)

// --- Recipes ---

func (s *Server) handleCreateRecipe(w http.ResponseWriter, r *http.Request) {
	var body model.RecipeCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	recipe, err := s.Recipes.CreateRecipe(r.Context(), auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, recipe)
}

func (s *Server) handleListRecipes(w http.ResponseWriter, r *http.Request) {
	limit, ok := parseIntQuery(w, r, "limit", 20)
	if !ok {
		return
	}
	offset, ok := parseIntQuery(w, r, "offset", 0)
	if !ok {
		return
	}
	recipes, err := s.RecipeRepo.List(r.Context(), auth.UserID(r.Context()), limit, offset)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if recipes == nil {
		recipes = []model.Recipe{}
	}
	writeJSON(w, http.StatusOK, recipes)
}

func (s *Server) handleGetRecipe(w http.ResponseWriter, r *http.Request) {
	recipeID, ok := parsePathID(w, r, "recipe_id")
	if !ok {
		return
	}
	recipe, err := s.RecipeRepo.GetByIDForUser(r.Context(), recipeID, auth.UserID(r.Context()))
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, recipe)
}

func (s *Server) handleUpdateRecipe(w http.ResponseWriter, r *http.Request) {
	recipeID, ok := parsePathID(w, r, "recipe_id")
	if !ok {
		return
	}
	var body model.RecipeUpdate
	if !decodeJSON(w, r, &body) {
		return
	}
	recipe, err := s.Recipes.UpdateRecipe(r.Context(), auth.UserID(r.Context()), recipeID, body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, recipe)
}

func (s *Server) handleDeleteRecipe(w http.ResponseWriter, r *http.Request) {
	recipeID, ok := parsePathID(w, r, "recipe_id")
	if !ok {
		return
	}
	if err := s.Recipes.DeleteRecipe(r.Context(), auth.UserID(r.Context()), recipeID); err != nil {
		writeRepoError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Kitchen ---

func (s *Server) handleUpsertInventory(w http.ResponseWriter, r *http.Request) {
	var body model.InventoryItemCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := body.NormalizeAndValidate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	item, err := s.Kitchen.UpsertInventory(r.Context(), auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleListInventory(w http.ResponseWriter, r *http.Request) {
	filter := repo.InventoryFilter{
		Status:   optionalQueryString(r, "status"),
		Location: optionalQueryString(r, "location"),
		Category: optionalQueryString(r, "category"),
		Query:    optionalQueryString(r, "q"),
	}
	items, err := s.KitchenRep.ListInventory(r.Context(), auth.UserID(r.Context()), filter)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if items == nil {
		items = []model.InventoryItem{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleDeleteInventory(w http.ResponseWriter, r *http.Request) {
	itemID, ok := parsePathID(w, r, "item_id")
	if !ok {
		return
	}
	if err := s.KitchenRep.DeleteInventoryItem(r.Context(), auth.UserID(r.Context()), itemID); err != nil {
		writeRepoError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCreateFavoriteMeal(w http.ResponseWriter, r *http.Request) {
	var body model.FavoriteMealCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := body.NormalizeAndValidate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	meal, err := s.Kitchen.CreateFavoriteMeal(r.Context(), auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, meal)
}

func (s *Server) handleListFavoriteMeals(w http.ResponseWriter, r *http.Request) {
	meals, err := s.KitchenRep.ListFavoriteMeals(r.Context(), auth.UserID(r.Context()))
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if meals == nil {
		meals = []model.FavoriteMeal{}
	}
	writeJSON(w, http.StatusOK, meals)
}

func (s *Server) handleUpdateFavoriteMeal(w http.ResponseWriter, r *http.Request) {
	mealID, ok := parsePathID(w, r, "meal_id")
	if !ok {
		return
	}
	var body model.FavoriteMealUpdate
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.IsPrivate == nil {
		writeError(w, http.StatusUnprocessableEntity, "is_private is required")
		return
	}
	meal, err := s.KitchenRep.UpdateFavoriteMealPrivacy(r.Context(), auth.UserID(r.Context()), mealID, *body.IsPrivate)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, meal)
}

func (s *Server) handleMarkMealMade(w http.ResponseWriter, r *http.Request) {
	mealID, ok := parsePathID(w, r, "meal_id")
	if !ok {
		return
	}
	madeAt := time.Now().UTC().Format(time.RFC3339Nano)
	meal, err := s.KitchenRep.MarkMealMade(r.Context(), auth.UserID(r.Context()), mealID, madeAt)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, meal)
}

func (s *Server) handleRankMeals(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Effort *string `json:"effort"`
		Tag    *string `json:"tag"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	matches, err := s.Kitchen.MatchMeals(r.Context(), auth.UserID(r.Context()), service.MealMatchFilters{
		Effort: body.Effort,
		Tag:    body.Tag,
	})
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if matches == nil {
		matches = []model.MealMatch{}
	}
	writeJSON(w, http.StatusOK, matches)
}

func (s *Server) handleAddShoppingItem(w http.ResponseWriter, r *http.Request) {
	var body model.ShoppingListItemCreate
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := body.NormalizeAndValidate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	item, err := s.Kitchen.AddShoppingItem(r.Context(), auth.UserID(r.Context()), body)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleListShoppingItems(w http.ResponseWriter, r *http.Request) {
	checked, ok := parseOptionalBoolQuery(w, r, "checked")
	if !ok {
		return
	}
	items, err := s.KitchenRep.ListShoppingItems(r.Context(), auth.UserID(r.Context()), checked)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if items == nil {
		items = []model.ShoppingListItem{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleGenerateShoppingList(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MealIDs []int64 `json:"meal_ids"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	items, err := s.Kitchen.GenerateShoppingList(r.Context(), auth.UserID(r.Context()), body.MealIDs)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	if items == nil {
		items = []model.ShoppingListItem{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handlePatchShoppingItem(w http.ResponseWriter, r *http.Request) {
	itemID, ok := parsePathID(w, r, "item_id")
	if !ok {
		return
	}
	var body struct {
		Checked *bool `json:"checked"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Checked == nil {
		writeError(w, http.StatusUnprocessableEntity, "checked is required")
		return
	}
	item, err := s.KitchenRep.SetShoppingItemChecked(r.Context(), auth.UserID(r.Context()), itemID, *body.Checked)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

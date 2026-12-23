package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/theontho/nutritiontracker/internal/model"
)

// CanonicalizeIngredientName trims, lowercases, and collapses runs of whitespace to a single space.
func CanonicalizeIngredientName(name string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(name))), " ")
}

// InventoryFilter filters kitchen inventory rows.
type InventoryFilter struct {
	Status   *string
	Location *string
	Category *string
	Query    *string
}

// InventoryUpsertParams holds parameters for creating or updating an inventory item.
type InventoryUpsertParams struct {
	UserID        int64
	DisplayName   string
	CanonicalName string
	Status        string
	Location      *string
	Category      *string
	Notes         *string
}

// FavoriteMealCreateParams holds parameters for creating a favorite meal and its ingredients.
type FavoriteMealCreateParams struct {
	UserID              int64
	Name                string
	IsPrivate           bool
	Tags                []string
	PrepTimeMinutes     *int
	Effort              *string
	FavoriteScore       int
	NutritionTemplateID *int64
	Ingredients         []model.FavoriteMealIngredient
}

// ShoppingItemUpsertParams holds parameters for creating or updating a shopping list item.
type ShoppingItemUpsertParams struct {
	UserID        int64
	DisplayName   string
	CanonicalName string
	Source        string
	LinkedMealIDs []int64
	Notes         *string
}

// KitchenRepository manages kitchen inventory, favorite meals, and shopping list persistence.
type KitchenRepository struct {
	db *sql.DB
}

func NewKitchenRepository(conn *sql.DB) *KitchenRepository {
	return &KitchenRepository{db: conn}
}

const inventorySelectSQL = `
	SELECT id, user_id, canonical_name, display_name, status, location,
	       category, notes, last_confirmed_at, created_at, updated_at
	FROM kitchen_inventory_items
`

const mealSelectSQL = `
	SELECT id, user_id, is_private, name, tags, prep_time_minutes, effort,
	       favorite_score, nutrition_template_id, last_made_at, times_made,
	       created_at, updated_at
	FROM favorite_meals
`

const shoppingSelectSQL = `
	SELECT id, user_id, canonical_name, display_name, checked, source,
	       linked_meal_ids, notes, created_at, updated_at
	FROM shopping_list_items
`

// UpsertInventoryItem creates or updates a kitchen inventory item keyed by (user_id, canonical_name).
func (r *KitchenRepository) UpsertInventoryItem(ctx context.Context, p InventoryUpsertParams) (*model.InventoryItem, error) {
	display := strings.TrimSpace(p.DisplayName)
	canonical := p.CanonicalName
	if canonical == "" {
		canonical = CanonicalizeIngredientName(display)
	}
	status := p.Status
	if status == "" {
		status = "have"
	}
	if !slices.Contains(model.ValidInventoryStatuses, status) {
		return nil, Validation(fmt.Sprintf("invalid inventory status %q", status))
	}
	if p.Location != nil && !slices.Contains(model.ValidKitchenLocations, *p.Location) {
		return nil, Validation(fmt.Sprintf("invalid location %q", *p.Location))
	}

	_, err := r.db.ExecContext(ctx, `
		INSERT INTO kitchen_inventory_items
			(user_id, canonical_name, display_name, status, location, category, notes)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, canonical_name) DO UPDATE SET
			display_name = excluded.display_name,
			status = excluded.status,
			location = excluded.location,
			category = excluded.category,
			notes = excluded.notes,
			last_confirmed_at = datetime('now'),
			updated_at = datetime('now')
	`, p.UserID, canonical, display, status, p.Location, p.Category, p.Notes)
	if err != nil {
		return nil, fmt.Errorf("upsert inventory item: %w", err)
	}
	return r.GetInventoryItem(ctx, p.UserID, canonical)
}

// GetInventoryItem fetches a user's inventory item by canonical name.
func (r *KitchenRepository) GetInventoryItem(ctx context.Context, userID int64, canonicalName string) (*model.InventoryItem, error) {
	item, err := scanInventoryItem(r.db.QueryRowContext(
		ctx,
		inventorySelectSQL+" WHERE user_id = ? AND canonical_name = ?",
		userID, canonicalName,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Inventory item not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get inventory item: %w", err)
	}
	return item, nil
}

// GetInventoryItemByID fetches a user's inventory item by ID.
func (r *KitchenRepository) GetInventoryItemByID(ctx context.Context, userID, itemID int64) (*model.InventoryItem, error) {
	item, err := scanInventoryItem(r.db.QueryRowContext(
		ctx,
		inventorySelectSQL+" WHERE user_id = ? AND id = ?",
		userID, itemID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Inventory item not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get inventory item %d: %w", itemID, err)
	}
	return item, nil
}

// UpdateInventoryItemStatus updates the status and confirmation timestamp of an inventory item.
func (r *KitchenRepository) UpdateInventoryItemStatus(ctx context.Context, userID, itemID int64, status string) (*model.InventoryItem, error) {
	if !slices.Contains(model.ValidInventoryStatuses, status) {
		return nil, Validation(fmt.Sprintf("invalid inventory status %q", status))
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE kitchen_inventory_items
		SET status = ?, last_confirmed_at = datetime('now'), updated_at = datetime('now')
		WHERE user_id = ? AND id = ?
	`, status, userID, itemID)
	if err != nil {
		return nil, fmt.Errorf("update inventory status: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("update inventory status rows affected: %w", err)
	}
	if n == 0 {
		return nil, NotFound("Inventory item not found")
	}
	return r.GetInventoryItemByID(ctx, userID, itemID)
}

// ListInventory returns filtered inventory items for a user, prioritizing use_soon then alphabetical display_name.
func (r *KitchenRepository) ListInventory(ctx context.Context, userID int64, filter InventoryFilter) ([]model.InventoryItem, error) {
	clauses := []string{"user_id = ?"}
	args := []any{userID}
	if filter.Status != nil && *filter.Status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, *filter.Status)
	}
	if filter.Location != nil && *filter.Location != "" {
		clauses = append(clauses, "location = ?")
		args = append(args, *filter.Location)
	}
	if filter.Category != nil && *filter.Category != "" {
		clauses = append(clauses, "category = ?")
		args = append(args, *filter.Category)
	}
	if filter.Query != nil && *filter.Query != "" {
		clauses = append(clauses, "LOWER(display_name) LIKE '%' || LOWER(?) || '%'")
		args = append(args, *filter.Query)
	}

	query := fmt.Sprintf(
		"%s WHERE %s ORDER BY status = 'use_soon' DESC, display_name ASC",
		inventorySelectSQL,
		strings.Join(clauses, " AND "),
	)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list inventory: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]model.InventoryItem, 0)
	for rows.Next() {
		item, err := scanInventoryItem(rows)
		if err != nil {
			return nil, fmt.Errorf("scan inventory item: %w", err)
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate inventory items: %w", err)
	}
	return items, nil
}

// DeleteInventoryItem removes an inventory item belonging to userID.
func (r *KitchenRepository) DeleteInventoryItem(ctx context.Context, userID, itemID int64) error {
	res, err := r.db.ExecContext(
		ctx,
		"DELETE FROM kitchen_inventory_items WHERE user_id = ? AND id = ?",
		userID, itemID,
	)
	if err != nil {
		return fmt.Errorf("delete inventory item %d: %w", itemID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete inventory rows affected: %w", err)
	}
	if n == 0 {
		return NotFound("Inventory item not found")
	}
	return nil
}

// CreateFavoriteMeal creates a favorite meal along with its ingredients in a transaction.
func (r *KitchenRepository) CreateFavoriteMeal(ctx context.Context, p FavoriteMealCreateParams) (*model.FavoriteMeal, error) {
	tags := p.Tags
	if tags == nil {
		tags = []string{}
	}
	tagsJSON, err := json.Marshal(tags)
	if err != nil {
		return nil, fmt.Errorf("marshal meal tags: %w", err)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin create favorite meal: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		INSERT INTO favorite_meals
			(user_id, name, is_private, tags, prep_time_minutes, effort,
			 favorite_score, nutrition_template_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`,
		p.UserID,
		p.Name,
		boolToInt(p.IsPrivate),
		string(tagsJSON),
		p.PrepTimeMinutes,
		p.Effort,
		p.FavoriteScore,
		p.NutritionTemplateID,
	)
	if err != nil {
		return nil, fmt.Errorf("insert favorite meal: %w", err)
	}
	mealID, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("favorite meal last insert id: %w", err)
	}

	for _, ing := range p.Ingredients {
		canonical := ing.CanonicalName
		if canonical == "" {
			canonical = CanonicalizeIngredientName(ing.DisplayName)
		}
		role := ing.Role
		if role == "" {
			role = "required"
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO favorite_meal_ingredients
				(meal_id, canonical_name, display_name, role, category)
			VALUES (?, ?, ?, ?, ?)
		`, mealID, canonical, strings.TrimSpace(ing.DisplayName), role, ing.Category); err != nil {
			return nil, fmt.Errorf("insert favorite meal ingredient: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit create favorite meal: %w", err)
	}
	return r.GetFavoriteMeal(ctx, p.UserID, mealID)
}

// GetFavoriteMeal fetches a favorite meal with its ingredients for userID.
func (r *KitchenRepository) GetFavoriteMeal(ctx context.Context, userID, mealID int64) (*model.FavoriteMeal, error) {
	meal, err := scanFavoriteMeal(r.db.QueryRowContext(
		ctx,
		mealSelectSQL+" WHERE user_id = ? AND id = ?",
		userID, mealID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Favorite meal not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get favorite meal %d: %w", mealID, err)
	}
	ingredients, err := r.ListMealIngredients(ctx, meal.ID)
	if err != nil {
		return nil, err
	}
	meal.Ingredients = ingredients
	return meal, nil
}

// ListFavoriteMeals returns all favorite meals for userID ordered by favorite_score DESC, name ASC.
func (r *KitchenRepository) ListFavoriteMeals(ctx context.Context, userID int64) ([]model.FavoriteMeal, error) {
	meals, err := r.listFavoriteMealsRaw(ctx, userID)
	if err != nil {
		return nil, err
	}
	for i := range meals {
		ings, err := r.ListMealIngredients(ctx, meals[i].ID)
		if err != nil {
			return nil, err
		}
		meals[i].Ingredients = ings
	}
	return meals, nil
}

func (r *KitchenRepository) listFavoriteMealsRaw(ctx context.Context, userID int64) ([]model.FavoriteMeal, error) {
	rows, err := r.db.QueryContext(
		ctx,
		mealSelectSQL+" WHERE user_id = ? ORDER BY favorite_score DESC, name ASC",
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list favorite meals: %w", err)
	}
	defer func() { _ = rows.Close() }()

	meals := make([]model.FavoriteMeal, 0)
	for rows.Next() {
		meal, err := scanFavoriteMeal(rows)
		if err != nil {
			return nil, fmt.Errorf("scan favorite meal: %w", err)
		}
		meals = append(meals, *meal)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate favorite meals: %w", err)
	}
	return meals, nil
}

// UpdateFavoriteMealPrivacy updates the is_private flag on a favorite meal.
func (r *KitchenRepository) UpdateFavoriteMealPrivacy(ctx context.Context, userID, mealID int64, isPrivate bool) (*model.FavoriteMeal, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE favorite_meals
		SET is_private = ?, updated_at = datetime('now')
		WHERE user_id = ? AND id = ?
	`, boolToInt(isPrivate), userID, mealID)
	if err != nil {
		return nil, fmt.Errorf("update favorite meal privacy: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("update favorite meal privacy rows affected: %w", err)
	}
	if n == 0 {
		return nil, NotFound("Favorite meal not found")
	}
	return r.GetFavoriteMeal(ctx, userID, mealID)
}

// DeleteFavoriteMeal removes a favorite meal belonging to userID (cascading its ingredients).
func (r *KitchenRepository) DeleteFavoriteMeal(ctx context.Context, userID, mealID int64) error {
	res, err := r.db.ExecContext(
		ctx,
		"DELETE FROM favorite_meals WHERE user_id = ? AND id = ?",
		userID, mealID,
	)
	if err != nil {
		return fmt.Errorf("delete favorite meal %d: %w", mealID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete favorite meal rows affected: %w", err)
	}
	if n == 0 {
		return NotFound("Favorite meal not found")
	}
	return nil
}

// ListMealIngredients lists ingredients for a meal ordered by role, display_name.
func (r *KitchenRepository) ListMealIngredients(ctx context.Context, mealID int64) ([]model.FavoriteMealIngredient, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, meal_id, canonical_name, display_name, role, category
		FROM favorite_meal_ingredients
		WHERE meal_id = ?
		ORDER BY role, display_name
	`, mealID)
	if err != nil {
		return nil, fmt.Errorf("list meal ingredients: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.FavoriteMealIngredient, 0)
	for rows.Next() {
		var ing model.FavoriteMealIngredient
		var id, mID int64
		if err := rows.Scan(&id, &mID, &ing.CanonicalName, &ing.DisplayName, &ing.Role, &ing.Category); err != nil {
			return nil, fmt.Errorf("scan meal ingredient: %w", err)
		}
		ing.ID = &id
		ing.MealID = &mID
		out = append(out, ing)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate meal ingredients: %w", err)
	}
	return out, nil
}

// MarkMealMade updates last_made_at and increments times_made for a favorite meal.
func (r *KitchenRepository) MarkMealMade(ctx context.Context, userID, mealID int64, madeAt string) (*model.FavoriteMeal, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE favorite_meals
		SET last_made_at = ?, times_made = times_made + 1, updated_at = datetime('now')
		WHERE user_id = ? AND id = ?
	`, madeAt, userID, mealID)
	if err != nil {
		return nil, fmt.Errorf("mark meal made: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("mark meal made rows affected: %w", err)
	}
	if n == 0 {
		return nil, NotFound("Favorite meal not found")
	}
	return r.GetFavoriteMeal(ctx, userID, mealID)
}

// UpsertShoppingListItem creates or updates a shopping list item keyed by (user_id, canonical_name).
func (r *KitchenRepository) UpsertShoppingListItem(ctx context.Context, p ShoppingItemUpsertParams) (*model.ShoppingListItem, error) {
	display := strings.TrimSpace(p.DisplayName)
	canonical := p.CanonicalName
	if canonical == "" {
		canonical = CanonicalizeIngredientName(display)
	}
	source := p.Source
	if source == "" {
		source = "manual"
	}
	if !slices.Contains(model.ValidShoppingSources, source) {
		return nil, Validation(fmt.Sprintf("invalid shopping source %q", source))
	}
	linked := p.LinkedMealIDs
	if linked == nil {
		linked = []int64{}
	}
	linkedJSON, err := json.Marshal(linked)
	if err != nil {
		return nil, fmt.Errorf("marshal linked_meal_ids: %w", err)
	}

	_, err = r.db.ExecContext(ctx, `
		INSERT INTO shopping_list_items
			(user_id, canonical_name, display_name, source, linked_meal_ids, notes)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, canonical_name) DO UPDATE SET
			display_name = excluded.display_name,
			source = excluded.source,
			linked_meal_ids = excluded.linked_meal_ids,
			notes = excluded.notes,
			checked = 0,
			updated_at = datetime('now')
	`, p.UserID, canonical, display, source, string(linkedJSON), p.Notes)
	if err != nil {
		return nil, fmt.Errorf("upsert shopping list item: %w", err)
	}
	return r.GetShoppingListItem(ctx, p.UserID, canonical)
}

// GetShoppingListItem fetches a shopping list item by canonical name.
func (r *KitchenRepository) GetShoppingListItem(ctx context.Context, userID int64, canonicalName string) (*model.ShoppingListItem, error) {
	item, err := scanShoppingListItem(r.db.QueryRowContext(
		ctx,
		shoppingSelectSQL+" WHERE user_id = ? AND canonical_name = ?",
		userID, canonicalName,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Shopping list item not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get shopping list item: %w", err)
	}
	return item, nil
}

// ListShoppingItems lists shopping list items for userID, optionally filtered by checked state.
func (r *KitchenRepository) ListShoppingItems(ctx context.Context, userID int64, checked *bool) ([]model.ShoppingListItem, error) {
	var rows *sql.Rows
	var err error
	if checked == nil {
		rows, err = r.db.QueryContext(
			ctx,
			shoppingSelectSQL+" WHERE user_id = ? ORDER BY checked ASC, display_name ASC",
			userID,
		)
	} else {
		rows, err = r.db.QueryContext(
			ctx,
			shoppingSelectSQL+" WHERE user_id = ? AND checked = ? ORDER BY display_name ASC",
			userID, boolToInt(*checked),
		)
	}
	if err != nil {
		return nil, fmt.Errorf("list shopping items: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.ShoppingListItem, 0)
	for rows.Next() {
		item, err := scanShoppingListItem(rows)
		if err != nil {
			return nil, fmt.Errorf("scan shopping item: %w", err)
		}
		out = append(out, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate shopping items: %w", err)
	}
	return out, nil
}

// SetShoppingItemChecked marks a shopping list item checked or unchecked.
func (r *KitchenRepository) SetShoppingItemChecked(ctx context.Context, userID, itemID int64, checked bool) (*model.ShoppingListItem, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE shopping_list_items
		SET checked = ?, updated_at = datetime('now')
		WHERE user_id = ? AND id = ?
	`, boolToInt(checked), userID, itemID)
	if err != nil {
		return nil, fmt.Errorf("set shopping item checked: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("set shopping item checked rows affected: %w", err)
	}
	if n == 0 {
		return nil, NotFound("Shopping list item not found")
	}
	item, err := scanShoppingListItem(r.db.QueryRowContext(
		ctx,
		shoppingSelectSQL+" WHERE user_id = ? AND id = ?",
		userID, itemID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Shopping list item not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get updated shopping item: %w", err)
	}
	return item, nil
}

// DeleteShoppingListItem deletes a single shopping list item belonging to userID.
func (r *KitchenRepository) DeleteShoppingListItem(ctx context.Context, userID, itemID int64) error {
	res, err := r.db.ExecContext(
		ctx,
		"DELETE FROM shopping_list_items WHERE user_id = ? AND id = ?",
		userID, itemID,
	)
	if err != nil {
		return fmt.Errorf("delete shopping item %d: %w", itemID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete shopping item rows affected: %w", err)
	}
	if n == 0 {
		return NotFound("Shopping list item not found")
	}
	return nil
}

// ClearCheckedShoppingItems deletes all checked shopping list items for userID and returns the count removed.
func (r *KitchenRepository) ClearCheckedShoppingItems(ctx context.Context, userID int64) (int64, error) {
	res, err := r.db.ExecContext(
		ctx,
		"DELETE FROM shopping_list_items WHERE user_id = ? AND checked = 1",
		userID,
	)
	if err != nil {
		return 0, fmt.Errorf("clear checked shopping items: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("clear checked rows affected: %w", err)
	}
	return n, nil
}

func scanInventoryItem(sc rowScanner) (*model.InventoryItem, error) {
	var item model.InventoryItem
	var lastConfirmedRaw, createdRaw, updatedRaw string
	if err := sc.Scan(
		&item.ID,
		&item.UserID,
		&item.CanonicalName,
		&item.DisplayName,
		&item.Status,
		&item.Location,
		&item.Category,
		&item.Notes,
		&lastConfirmedRaw,
		&createdRaw,
		&updatedRaw,
	); err != nil {
		return nil, err
	}
	item.LastConfirmedAt = model.FormatSQLiteTimestamp(lastConfirmedRaw)
	item.CreatedAt = model.FormatSQLiteTimestamp(createdRaw)
	item.UpdatedAt = model.FormatSQLiteTimestamp(updatedRaw)
	return &item, nil
}

func scanFavoriteMeal(sc rowScanner) (*model.FavoriteMeal, error) {
	var meal model.FavoriteMeal
	var isPrivate int
	var tagsRaw, createdRaw, updatedRaw string
	var lastMadeRaw *string
	if err := sc.Scan(
		&meal.ID,
		&meal.UserID,
		&isPrivate,
		&meal.Name,
		&tagsRaw,
		&meal.PrepTimeMinutes,
		&meal.Effort,
		&meal.FavoriteScore,
		&meal.NutritionTemplateID,
		&lastMadeRaw,
		&meal.TimesMade,
		&createdRaw,
		&updatedRaw,
	); err != nil {
		return nil, err
	}
	meal.IsPrivate = isPrivate != 0
	var err error
	if meal.Tags, err = decodeStringSlice(tagsRaw); err != nil {
		return nil, fmt.Errorf("decode meal tags: %w", err)
	}
	if lastMadeRaw != nil {
		formatted := model.FormatSQLiteTimestamp(*lastMadeRaw)
		meal.LastMadeAt = &formatted
	}
	meal.Ingredients = []model.FavoriteMealIngredient{}
	meal.CreatedAt = model.FormatSQLiteTimestamp(createdRaw)
	meal.UpdatedAt = model.FormatSQLiteTimestamp(updatedRaw)
	return &meal, nil
}

func scanShoppingListItem(sc rowScanner) (*model.ShoppingListItem, error) {
	var item model.ShoppingListItem
	var checked int
	var linkedRaw, createdRaw, updatedRaw string
	if err := sc.Scan(
		&item.ID,
		&item.UserID,
		&item.CanonicalName,
		&item.DisplayName,
		&checked,
		&item.Source,
		&linkedRaw,
		&item.Notes,
		&createdRaw,
		&updatedRaw,
	); err != nil {
		return nil, err
	}
	item.Checked = checked != 0
	var err error
	if item.LinkedMealIDs, err = decodeInt64Slice(linkedRaw); err != nil {
		return nil, fmt.Errorf("decode linked_meal_ids: %w", err)
	}
	item.CreatedAt = model.FormatSQLiteTimestamp(createdRaw)
	item.UpdatedAt = model.FormatSQLiteTimestamp(updatedRaw)
	return &item, nil
}

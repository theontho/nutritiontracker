package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/theontho/nutritiontracker/internal/db"
	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/sources"
)

// FoodSearchHit pairs a food record with its SQLite FTS5 bm25 relevance score.
// Lower bm25 values indicate stronger text relevance.
type FoodSearchHit struct {
	model.FoodOut
	Relevance float64
}

type foodExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// FoodRepository manages food catalog persistence and FTS5 queries.
type FoodRepository struct {
	db *sql.DB
}

func NewFoodRepository(conn *sql.DB) *FoodRepository {
	return &FoodRepository{db: conn}
}

var foodBaseSelectCols = []string{
	"id",
	"source",
	"source_code",
	"owner_user_id",
	"is_private",
	"name",
	"brand",
	"barcode",
	"image_url",
	"serving_quantity",
	"serving_unit",
	"serving_size_text",
	"ingredients_text",
	"allergens_tags",
	"dietary_tags",
	"categories_tags",
	"labels_tags",
	"countries_tags",
	"nutriscore_grade",
	"nova_group",
	"product_quantity",
	"product_quantity_unit",
	"base_quantity",
	"base_unit",
	"density_g_per_ml",
}

var foodInsertBaseCols = []string{
	"source",
	"source_code",
	"owner_user_id",
	"is_private",
	"name",
	"brand",
	"barcode",
	"image_url",
	"serving_quantity",
	"serving_unit",
	"serving_size_text",
	"ingredients_text",
	"allergens_tags",
	"dietary_tags",
	"categories_tags",
	"labels_tags",
	"countries_tags",
	"nutriscore_grade",
	"nova_group",
	"product_quantity",
	"product_quantity_unit",
	"base_quantity",
	"base_unit",
	"density_g_per_ml",
}

var (
	foodSelectColsSQL        string
	foodAliasedSelectColsSQL string
	foodInsertCols           []string
	foodInsertColsSQL        string
	foodInsertPlaceholders   string
	foodUpsertUpdateSQL      string
)

func init() {
	selectCols := make([]string, 0, len(foodBaseSelectCols)+len(model.NutrientFields)+2)
	selectCols = append(selectCols, foodBaseSelectCols...)
	selectCols = append(selectCols, model.NutrientFields...)
	selectCols = append(selectCols, "created_at", "updated_at")
	foodSelectColsSQL = strings.Join(selectCols, ", ")

	aliased := make([]string, len(selectCols))
	for i, c := range selectCols {
		aliased[i] = "f." + c
	}
	foodAliasedSelectColsSQL = strings.Join(aliased, ", ")

	foodInsertCols = make([]string, 0, len(foodInsertBaseCols)+len(model.NutrientFields))
	foodInsertCols = append(foodInsertCols, foodInsertBaseCols...)
	foodInsertCols = append(foodInsertCols, model.NutrientFields...)
	foodInsertColsSQL = strings.Join(foodInsertCols, ", ")

	ph := make([]string, len(foodInsertCols))
	for i := range ph {
		ph[i] = "?"
	}
	foodInsertPlaceholders = strings.Join(ph, ", ")

	updates := make([]string, 0, len(foodInsertCols))
	for _, col := range foodInsertCols {
		if col == "source" || col == "source_code" {
			continue
		}
		updates = append(updates, fmt.Sprintf("%s = excluded.%s", col, col))
	}
	foodUpsertUpdateSQL = strings.Join(updates, ", ")
}

// EnsureFTS ensures the foods_fts FTS5 virtual table and sync triggers exist.
func (r *FoodRepository) EnsureFTS(ctx context.Context) error {
	return db.EnsureFTS(ctx, r.db)
}

// BuildFTSQuery turns user input into an FTS5 prefix query, or "" if it has no terms.
// Each term is wrapped in an FTS5 string literal so punctuation is matched literally,
// and NUL bytes are stripped so SQLite's C parser does not truncate mid-literal.
func BuildFTSQuery(query string) string {
	cleaned := strings.ReplaceAll(query, "\x00", "")
	rawTerms := strings.Fields(strings.TrimSpace(cleaned))
	if len(rawTerms) == 0 {
		return ""
	}
	terms := make([]string, len(rawTerms))
	for i, term := range rawTerms {
		escaped := strings.ReplaceAll(term, `"`, `""`)
		terms[i] = `"` + escaped + `"*`
	}
	return strings.Join(terms, " ")
}

func buildFoodInsertValues(input model.FoodCreate, ownerUserID *int64) ([]any, error) {
	if err := input.NormalizeAndValidate(); err != nil {
		return nil, Validation(err.Error())
	}
	allergensJSON, err := json.Marshal(input.AllergensTags)
	if err != nil {
		return nil, fmt.Errorf("marshal allergens_tags: %w", err)
	}
	dietaryJSON, err := json.Marshal(input.DietaryTags)
	if err != nil {
		return nil, fmt.Errorf("marshal dietary_tags: %w", err)
	}
	categoriesJSON, err := json.Marshal(input.CategoriesTags)
	if err != nil {
		return nil, fmt.Errorf("marshal categories_tags: %w", err)
	}
	labelsJSON, err := json.Marshal(input.LabelsTags)
	if err != nil {
		return nil, fmt.Errorf("marshal labels_tags: %w", err)
	}
	countriesJSON, err := json.Marshal(input.CountriesTags)
	if err != nil {
		return nil, fmt.Errorf("marshal countries_tags: %w", err)
	}

	vals := make([]any, 0, len(foodInsertCols))
	vals = append(vals,
		input.Source,
		input.SourceCode,
		ownerUserID,
		boolToInt(input.IsPrivate),
		input.Name,
		input.Brand,
		input.Barcode,
		input.ImageURL,
		input.ServingQuantity,
		input.ServingUnit,
		input.ServingSizeText,
		input.IngredientsText,
		string(allergensJSON),
		string(dietaryJSON),
		string(categoriesJSON),
		string(labelsJSON),
		string(countriesJSON),
		input.NutriscoreGrade,
		input.NovaGroup,
		input.ProductQuantity,
		input.ProductQuantityUnit,
		*input.BaseQuantity,
		input.BaseUnit,
		input.DensityGPerML,
	)
	vals = append(vals, input.Nutrients.SQLValues()...)
	return vals, nil
}

// Create inserts a new food record and returns its ID.
func (r *FoodRepository) Create(ctx context.Context, input model.FoodCreate, ownerUserID *int64) (int64, error) {
	vals, err := buildFoodInsertValues(input, ownerUserID)
	if err != nil {
		return 0, err
	}
	res, err := r.db.ExecContext(
		ctx,
		fmt.Sprintf("INSERT INTO foods (%s) VALUES (%s)", foodInsertColsSQL, foodInsertPlaceholders),
		vals...,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return 0, Conflict("food with this source and source_code already exists")
		}
		return 0, fmt.Errorf("insert food: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("food last insert id: %w", err)
	}
	return id, nil
}

// Upsert inserts or updates a food record by (source, source_code) preserving its ID.
func (r *FoodRepository) Upsert(ctx context.Context, input model.FoodCreate, ownerUserID *int64) (int64, error) {
	return r.upsertWith(ctx, r.db, input, ownerUserID)
}

// UpsertTx performs an upsert within an existing transaction (matching create_no_commit for bulk imports).
func (r *FoodRepository) UpsertTx(ctx context.Context, tx *sql.Tx, input model.FoodCreate, ownerUserID *int64) (int64, error) {
	return r.upsertWith(ctx, tx, input, ownerUserID)
}

func (r *FoodRepository) upsertWith(ctx context.Context, ex foodExecer, input model.FoodCreate, ownerUserID *int64) (int64, error) {
	vals, err := buildFoodInsertValues(input, ownerUserID)
	if err != nil {
		return 0, err
	}
	conflictClause := ""
	if input.SourceCode != nil {
		conflictClause = fmt.Sprintf(
			" ON CONFLICT(source, source_code) WHERE source_code IS NOT NULL DO UPDATE SET %s, updated_at = datetime('now')",
			foodUpsertUpdateSQL,
		)
	}
	query := fmt.Sprintf(
		"INSERT INTO foods (%s) VALUES (%s)%s RETURNING id",
		foodInsertColsSQL,
		foodInsertPlaceholders,
		conflictClause,
	)
	var id int64
	if err := ex.QueryRowContext(ctx, query, vals...).Scan(&id); err != nil {
		return 0, fmt.Errorf("upsert food: %w", err)
	}
	return id, nil
}

// GetByID fetches a food by ID, enforcing user visibility when userID is non-nil.
func (r *FoodRepository) GetByID(ctx context.Context, foodID int64, userID *int64) (*model.FoodOut, error) {
	return r.getByIDWith(ctx, r.db, foodID, userID)
}

// GetByIDTx fetches a food by ID within an existing transaction.
func (r *FoodRepository) GetByIDTx(ctx context.Context, tx *sql.Tx, foodID int64, userID *int64) (*model.FoodOut, error) {
	return r.getByIDWith(ctx, tx, foodID, userID)
}

func (r *FoodRepository) getByIDWith(ctx context.Context, ex foodExecer, foodID int64, userID *int64) (*model.FoodOut, error) {
	query := "SELECT " + foodSelectColsSQL + " FROM foods WHERE id = ?"
	args := []any{foodID}
	if userID != nil {
		query += " AND (owner_user_id IS NULL OR owner_user_id = ?)"
		args = append(args, *userID)
	}
	food, err := scanFoodRow(ex.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Food not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get food %d: %w", foodID, err)
	}
	return food, nil
}

// GetByBarcode fetches a food by barcode, enforcing user visibility when userID is non-nil.
func (r *FoodRepository) GetByBarcode(ctx context.Context, barcode string, userID *int64) (*model.FoodOut, error) {
	query := "SELECT " + foodSelectColsSQL + " FROM foods WHERE barcode = ?"
	args := []any{barcode}
	if userID != nil {
		query += " AND (owner_user_id IS NULL OR owner_user_id = ?)"
		args = append(args, *userID)
	}
	food, err := scanFoodRow(r.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Food not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get food by barcode %q: %w", barcode, err)
	}
	return food, nil
}

// GetBySourceCode fetches a food by (source, source_code), enforcing user visibility when userID is non-nil.
func (r *FoodRepository) GetBySourceCode(ctx context.Context, source, sourceCode string, userID *int64) (*model.FoodOut, error) {
	query := "SELECT " + foodSelectColsSQL + " FROM foods WHERE source = ? AND source_code = ?"
	args := []any{source, sourceCode}
	if userID != nil {
		query += " AND (owner_user_id IS NULL OR owner_user_id = ?)"
		args = append(args, *userID)
	}
	food, err := scanFoodRow(r.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Food not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get food by source_code (%s, %s): %w", source, sourceCode, err)
	}
	return food, nil
}

// List lists foods visible to userID with optional source filter and pagination.
func (r *FoodRepository) List(ctx context.Context, userID *int64, sourceFilter []string, limit, offset int) ([]model.FoodOut, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	clauses := make([]string, 0, 2)
	args := make([]any, 0, len(sourceFilter)+3)
	if len(sourceFilter) > 0 {
		ph := make([]string, len(sourceFilter))
		for i, s := range sourceFilter {
			ph[i] = "?"
			args = append(args, s)
		}
		clauses = append(clauses, fmt.Sprintf("source IN (%s)", strings.Join(ph, ", ")))
	}
	if userID != nil {
		clauses = append(clauses, "(owner_user_id IS NULL OR owner_user_id = ?)")
		args = append(args, *userID)
	}
	query := "SELECT " + foodSelectColsSQL + " FROM foods"
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY id ASC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list foods: %w", err)
	}
	defer func() { _ = rows.Close() }()

	results := make([]model.FoodOut, 0)
	for rows.Next() {
		food, err := scanFoodRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scan food row: %w", err)
		}
		results = append(results, *food)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate foods: %w", err)
	}
	return results, nil
}

// SearchFTS runs a full-text search ordered by FTS5 rank, returning each row's bm25 relevance score.
func (r *FoodRepository) SearchFTS(
	ctx context.Context,
	query string,
	sourceFilter []string,
	userID *int64,
	limit, offset int,
) ([]FoodSearchHit, error) {
	ftsQuery := BuildFTSQuery(query)
	if ftsQuery == "" {
		return []FoodSearchHit{}, nil
	}
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	var filters strings.Builder
	args := make([]any, 0, len(sourceFilter)+4)
	args = append(args, ftsQuery)
	if len(sourceFilter) > 0 {
		ph := make([]string, len(sourceFilter))
		for i, s := range sourceFilter {
			ph[i] = "?"
			args = append(args, s)
		}
		fmt.Fprintf(&filters, " AND f.source IN (%s)", strings.Join(ph, ", "))
	}
	if userID != nil {
		filters.WriteString(" AND (f.owner_user_id IS NULL OR f.owner_user_id = ?)")
		args = append(args, *userID)
	}
	args = append(args, limit, offset)

	sqlQuery := fmt.Sprintf(
		`SELECT %s, bm25(foods_fts) AS relevance
		 FROM foods_fts fts
		 JOIN foods f ON f.id = fts.rowid
		 WHERE foods_fts MATCH ?%s
		 ORDER BY rank
		 LIMIT ? OFFSET ?`,
		foodAliasedSelectColsSQL,
		filters.String(),
	)

	rows, err := r.db.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("search foods fts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	hits := make([]FoodSearchHit, 0)
	for rows.Next() {
		hit, err := scanFoodSearchHit(rows)
		if err != nil {
			return nil, fmt.Errorf("scan food search hit: %w", err)
		}
		hits = append(hits, *hit)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate food search hits: %w", err)
	}
	return hits, nil
}

// SearchLike searches foods by case-insensitive substring match on name or brand.
// Used as a fallback when FTS5 is unavailable.
func (r *FoodRepository) SearchLike(
	ctx context.Context,
	query string,
	sourceFilter []string,
	userID *int64,
	limit, offset int,
) ([]FoodSearchHit, error) {
	trimmed := strings.TrimSpace(strings.ReplaceAll(query, "\x00", ""))
	if trimmed == "" {
		return []FoodSearchHit{}, nil
	}
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	clauses := []string{"(LOWER(name) LIKE '%' || LOWER(?) || '%' OR LOWER(COALESCE(brand, '')) LIKE '%' || LOWER(?) || '%')"}
	args := []any{trimmed, trimmed}
	if len(sourceFilter) > 0 {
		ph := make([]string, len(sourceFilter))
		for i, s := range sourceFilter {
			ph[i] = "?"
			args = append(args, s)
		}
		clauses = append(clauses, fmt.Sprintf("source IN (%s)", strings.Join(ph, ", ")))
	}
	if userID != nil {
		clauses = append(clauses, "(owner_user_id IS NULL OR owner_user_id = ?)")
		args = append(args, *userID)
	}
	args = append(args, limit, offset)

	sqlQuery := fmt.Sprintf(
		"SELECT %s FROM foods WHERE %s ORDER BY id ASC LIMIT ? OFFSET ?",
		foodSelectColsSQL,
		strings.Join(clauses, " AND "),
	)
	rows, err := r.db.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("search foods like: %w", err)
	}
	defer func() { _ = rows.Close() }()

	hits := make([]FoodSearchHit, 0)
	for rows.Next() {
		food, err := scanFoodRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scan food like hit: %w", err)
		}
		hits = append(hits, FoodSearchHit{FoodOut: *food, Relevance: 0})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate food like hits: %w", err)
	}
	return hits, nil
}

// Update applies a partial FoodUpdate to an existing food record.
func (r *FoodRepository) Update(ctx context.Context, foodID int64, upd model.FoodUpdate) error {
	sets := make([]string, 0, 16)
	args := make([]any, 0, 16)

	addOpt := func(col string, valid bool, val any) {
		sets = append(sets, col+" = ?")
		if valid {
			args = append(args, val)
		} else {
			args = append(args, nil)
		}
	}

	if upd.IsPrivate.Set {
		addOpt("is_private", upd.IsPrivate.Valid, boolToInt(upd.IsPrivate.Value))
	}
	if upd.Name.Set {
		addOpt("name", upd.Name.Valid, upd.Name.Value)
	}
	if upd.Brand.Set {
		addOpt("brand", upd.Brand.Valid, upd.Brand.Value)
	}
	if upd.Barcode.Set {
		addOpt("barcode", upd.Barcode.Valid, upd.Barcode.Value)
	}
	if upd.ImageURL.Set {
		addOpt("image_url", upd.ImageURL.Valid, upd.ImageURL.Value)
	}
	if upd.ServingQuantity.Set {
		addOpt("serving_quantity", upd.ServingQuantity.Valid, upd.ServingQuantity.Value)
	}
	if upd.ServingUnit.Set {
		addOpt("serving_unit", upd.ServingUnit.Valid, upd.ServingUnit.Value)
	}
	if upd.ServingSizeText.Set {
		addOpt("serving_size_text", upd.ServingSizeText.Valid, upd.ServingSizeText.Value)
	}
	if upd.IngredientsText.Set {
		addOpt("ingredients_text", upd.IngredientsText.Valid, upd.IngredientsText.Value)
	}
	addTags := func(col string, opt model.Optional[[]string]) error {
		if !opt.Set {
			return nil
		}
		tags := opt.Value
		if !opt.Valid || tags == nil {
			tags = []string{}
		}
		raw, err := json.Marshal(tags)
		if err != nil {
			return fmt.Errorf("marshal %s: %w", col, err)
		}
		sets = append(sets, col+" = ?")
		args = append(args, string(raw))
		return nil
	}
	if err := addTags("allergens_tags", upd.AllergensTags); err != nil {
		return err
	}
	if err := addTags("dietary_tags", upd.DietaryTags); err != nil {
		return err
	}
	if err := addTags("categories_tags", upd.CategoriesTags); err != nil {
		return err
	}
	if err := addTags("labels_tags", upd.LabelsTags); err != nil {
		return err
	}
	if err := addTags("countries_tags", upd.CountriesTags); err != nil {
		return err
	}
	if upd.NutriscoreGrade.Set {
		addOpt("nutriscore_grade", upd.NutriscoreGrade.Valid, upd.NutriscoreGrade.Value)
	}
	if upd.NovaGroup.Set {
		addOpt("nova_group", upd.NovaGroup.Valid, upd.NovaGroup.Value)
	}
	if upd.ProductQuantity.Set {
		addOpt("product_quantity", upd.ProductQuantity.Valid, upd.ProductQuantity.Value)
	}
	if upd.ProductQuantityUnit.Set {
		addOpt("product_quantity_unit", upd.ProductQuantityUnit.Valid, upd.ProductQuantityUnit.Value)
	}
	if upd.DensityGPerML.Set {
		addOpt("density_g_per_ml", upd.DensityGPerML.Valid, upd.DensityGPerML.Value)
	}
	if upd.Nutrients.Set && upd.Nutrients.Valid {
		for _, col := range model.NutrientFields {
			val, ok := upd.Nutrients.Value[col]
			if !ok {
				continue
			}
			sets = append(sets, col+" = ?")
			if val == nil {
				args = append(args, nil)
			} else {
				args = append(args, *val)
			}
		}
	}

	if len(sets) == 0 {
		return nil
	}
	args = append(args, foodID)
	query := fmt.Sprintf("UPDATE foods SET %s, updated_at = datetime('now') WHERE id = ?", strings.Join(sets, ", "))
	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("update food %d: %w", foodID, err)
	}
	return nil
}

// UpdateNutrients updates explicit nutrient columns by canonical name (supports writing measured zeros and NULLs).
func (r *FoodRepository) UpdateNutrients(ctx context.Context, foodID int64, updates map[string]*float64) error {
	if len(updates) == 0 {
		return nil
	}
	sets := make([]string, 0, len(updates))
	args := make([]any, 0, len(updates)+1)
	for _, col := range model.NutrientFields {
		val, ok := updates[col]
		if !ok {
			continue
		}
		sets = append(sets, col+" = ?")
		if val == nil {
			args = append(args, nil)
		} else {
			args = append(args, *val)
		}
	}
	if len(sets) == 0 {
		return nil
	}
	args = append(args, foodID)
	query := fmt.Sprintf("UPDATE foods SET %s, updated_at = datetime('now') WHERE id = ?", strings.Join(sets, ", "))
	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("update food nutrients %d: %w", foodID, err)
	}
	return nil
}

// UpdateOwned verifies the food is owned by userID, updates it, and returns the refreshed food.
func (r *FoodRepository) UpdateOwned(ctx context.Context, foodID, userID int64, upd model.FoodUpdate) (*model.FoodOut, error) {
	existing, err := r.GetByID(ctx, foodID, &userID)
	if err != nil {
		return nil, err
	}
	if existing.OwnerUserID == nil || *existing.OwnerUserID != userID {
		return nil, NotFound("Food not found")
	}
	if err := r.Update(ctx, foodID, upd); err != nil {
		return nil, err
	}
	return r.GetByID(ctx, foodID, &userID)
}

// Delete removes a food by ID.
func (r *FoodRepository) Delete(ctx context.Context, foodID int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM foods WHERE id = ?", foodID)
	if err != nil {
		return fmt.Errorf("delete food %d: %w", foodID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete food rows affected: %w", err)
	}
	if n == 0 {
		return NotFound("Food not found")
	}
	return nil
}

// DeleteOwned verifies the food is owned by userID and deletes it.
func (r *FoodRepository) DeleteOwned(ctx context.Context, foodID, userID int64) error {
	existing, err := r.GetByID(ctx, foodID, &userID)
	if err != nil {
		return err
	}
	if existing.OwnerUserID == nil || *existing.OwnerUserID != userID {
		return NotFound("Food not found")
	}
	return r.Delete(ctx, foodID)
}

// ListSourcesWithCounts returns all registered data sources with the number of foods each contributes.
func (r *FoodRepository) ListSourcesWithCounts(ctx context.Context) ([]model.FoodSourceOut, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT s.code, s.label, s.publisher, s.tier, s.data_method,
		       s.license, s.url, s.citation, s.dataset_version,
		       (SELECT COUNT(*) FROM foods f WHERE f.source = s.code) AS food_count
		FROM food_sources s
		ORDER BY s.tier, s.code
	`)
	if err != nil {
		return nil, fmt.Errorf("list food sources: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.FoodSourceOut, 0)
	for rows.Next() {
		var item model.FoodSourceOut
		var dataMethod string
		if err := rows.Scan(
			&item.Code,
			&item.Label,
			&item.Publisher,
			&item.Tier,
			&dataMethod,
			&item.License,
			&item.URL,
			&item.Citation,
			&item.DatasetVersion,
			&item.FoodCount,
		); err != nil {
			return nil, fmt.Errorf("scan food source: %w", err)
		}
		item.DataMethod = sources.FoodDataMethod(dataMethod)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate food sources: %w", err)
	}
	return out, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanFoodCore(sc rowScanner, extraDest ...any) (*model.FoodOut, error) {
	var f model.FoodOut
	var isPrivate int
	var allergensRaw, dietaryRaw, categoriesRaw, labelsRaw, countriesRaw string
	var createdRaw, updatedRaw string

	dests := make([]any, 0, len(foodBaseSelectCols)+len(model.NutrientFields)+2+len(extraDest))
	dests = append(dests,
		&f.ID,
		&f.Source,
		&f.SourceCode,
		&f.OwnerUserID,
		&isPrivate,
		&f.Name,
		&f.Brand,
		&f.Barcode,
		&f.ImageURL,
		&f.ServingQuantity,
		&f.ServingUnit,
		&f.ServingSizeText,
		&f.IngredientsText,
		&allergensRaw,
		&dietaryRaw,
		&categoriesRaw,
		&labelsRaw,
		&countriesRaw,
		&f.NutriscoreGrade,
		&f.NovaGroup,
		&f.ProductQuantity,
		&f.ProductQuantityUnit,
		&f.BaseQuantity,
		&f.BaseUnit,
		&f.DensityGPerML,
	)
	dests = append(dests, f.ScanDests()...)
	dests = append(dests, &createdRaw, &updatedRaw)
	dests = append(dests, extraDest...)

	if err := sc.Scan(dests...); err != nil {
		return nil, err
	}

	f.IsPrivate = isPrivate != 0
	var err error
	if f.AllergensTags, err = decodeStringSlice(allergensRaw); err != nil {
		return nil, fmt.Errorf("decode allergens_tags: %w", err)
	}
	if f.DietaryTags, err = decodeStringSlice(dietaryRaw); err != nil {
		return nil, fmt.Errorf("decode dietary_tags: %w", err)
	}
	if f.CategoriesTags, err = decodeStringSlice(categoriesRaw); err != nil {
		return nil, fmt.Errorf("decode categories_tags: %w", err)
	}
	if f.LabelsTags, err = decodeStringSlice(labelsRaw); err != nil {
		return nil, fmt.Errorf("decode labels_tags: %w", err)
	}
	if f.CountriesTags, err = decodeStringSlice(countriesRaw); err != nil {
		return nil, fmt.Errorf("decode countries_tags: %w", err)
	}
	f.CreatedAt = model.FormatSQLiteTimestamp(createdRaw)
	f.UpdatedAt = model.FormatSQLiteTimestamp(updatedRaw)
	return &f, nil
}

func scanFoodRow(sc rowScanner) (*model.FoodOut, error) {
	return scanFoodCore(sc)
}

func scanFoodSearchHit(sc rowScanner) (*FoodSearchHit, error) {
	var relevance float64
	food, err := scanFoodCore(sc, &relevance)
	if err != nil {
		return nil, err
	}
	return &FoodSearchHit{
		FoodOut:   *food,
		Relevance: relevance,
	}, nil
}

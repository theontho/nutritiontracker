package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/theontho/nutritiontracker/internal/model"
)

// DiaryCreateParams holds persistence parameters for creating a diary entry.
type DiaryCreateParams struct {
	UserID         int64
	Date           string
	MealType       string
	FoodID         int64
	FoodSnapshot   map[string]any
	FoodName       string
	Amount         float64
	Unit           string
	Grams          float64
	AmountMethod   string
	CustomQuantity *float64
	CustomUnitName *string
	NutrientsTotal map[string]any
	CreatedAt      *time.Time
}

// DiaryUpdateParams holds partial update fields for a diary entry.
type DiaryUpdateParams struct {
	Date           model.Optional[string]
	MealType       model.Optional[string]
	Amount         model.Optional[float64]
	Unit           model.Optional[string]
	Grams          model.Optional[float64]
	AmountMethod   model.Optional[string]
	CustomQuantity model.Optional[float64]
	CustomUnitName model.Optional[string]
	FoodSnapshot   model.Optional[map[string]any]
	FoodName       model.Optional[string]
	NutrientsTotal model.Optional[map[string]any]
	CreatedAt      model.Optional[time.Time]
}

// DiaryRepository manages diary_entries persistence.
type DiaryRepository struct {
	db *sql.DB
}

func NewDiaryRepository(conn *sql.DB) *DiaryRepository {
	return &DiaryRepository{db: conn}
}

const diarySelectSQL = `
	SELECT d.id, d.user_id, d.date, d.meal_type, d.food_id,
	       f.is_private AS food_is_private,
	       d.food_snapshot, d.food_name, d.amount, d.unit, d.grams,
	       d.amount_method, d.custom_quantity, d.custom_unit_name,
	       d.nutrients_total, d.created_at, d.updated_at
	FROM diary_entries d
	JOIN foods f ON f.id = d.food_id
`

func storageTimestampUTC(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05")
}

// Create inserts a new diary entry and returns its ID.
func (r *DiaryRepository) Create(ctx context.Context, p DiaryCreateParams) (int64, error) {
	if p.AmountMethod == "" {
		p.AmountMethod = "unspecified"
	}
	snapshot := p.FoodSnapshot
	if snapshot == nil {
		snapshot = map[string]any{}
	}
	nutrients := p.NutrientsTotal
	if nutrients == nil {
		nutrients = map[string]any{}
	}
	snapshotJSON, err := json.Marshal(snapshot)
	if err != nil {
		return 0, fmt.Errorf("marshal food_snapshot: %w", err)
	}
	nutrientsJSON, err := json.Marshal(nutrients)
	if err != nil {
		return 0, fmt.Errorf("marshal nutrients_total: %w", err)
	}
	var createdAtVal any
	if p.CreatedAt != nil {
		createdAtVal = storageTimestampUTC(*p.CreatedAt)
	}

	res, err := r.db.ExecContext(ctx, `
		INSERT INTO diary_entries
			(user_id, date, meal_type, food_id, food_snapshot, food_name,
			 amount, unit, grams, amount_method, custom_quantity,
			 custom_unit_name, nutrients_total, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, COALESCE(?, datetime('now')))
	`,
		p.UserID,
		p.Date,
		p.MealType,
		p.FoodID,
		string(snapshotJSON),
		p.FoodName,
		p.Amount,
		p.Unit,
		p.Grams,
		p.AmountMethod,
		p.CustomQuantity,
		p.CustomUnitName,
		string(nutrientsJSON),
		createdAtVal,
	)
	if err != nil {
		return 0, fmt.Errorf("insert diary entry: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("diary entry last insert id: %w", err)
	}
	return id, nil
}

// GetByID retrieves a single diary entry by ID.
func (r *DiaryRepository) GetByID(ctx context.Context, entryID int64) (*model.DiaryEntry, error) {
	entry, err := scanDiaryEntry(r.db.QueryRowContext(ctx, diarySelectSQL+" WHERE d.id = ?", entryID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Entry not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get diary entry %d: %w", entryID, err)
	}
	return entry, nil
}

// ListByDate returns all diary entries for a user on a single date ordered by created_at.
func (r *DiaryRepository) ListByDate(ctx context.Context, userID int64, date string) ([]model.DiaryEntry, error) {
	rows, err := r.db.QueryContext(
		ctx,
		diarySelectSQL+" WHERE d.user_id = ? AND d.date = ? ORDER BY d.created_at",
		userID, date,
	)
	if err != nil {
		return nil, fmt.Errorf("list diary by date: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return collectDiaryEntries(rows)
}

// ListByDateRange returns all diary entries for a user between start and end (inclusive).
func (r *DiaryRepository) ListByDateRange(ctx context.Context, userID int64, start, end string) ([]model.DiaryEntry, error) {
	rows, err := r.db.QueryContext(
		ctx,
		diarySelectSQL+" WHERE d.user_id = ? AND d.date >= ? AND d.date <= ? ORDER BY d.date, d.created_at",
		userID, start, end,
	)
	if err != nil {
		return nil, fmt.Errorf("list diary by date range: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return collectDiaryEntries(rows)
}

// ListDistinctDates returns distinct dates with diary entries for a user in [start, end] ascending.
func (r *DiaryRepository) ListDistinctDates(ctx context.Context, userID int64, start, end string) ([]string, error) {
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT DISTINCT date FROM diary_entries
		 WHERE user_id = ? AND date >= ? AND date <= ?
		 ORDER BY date`,
		userID, start, end,
	)
	if err != nil {
		return nil, fmt.Errorf("list distinct diary dates: %w", err)
	}
	defer func() { _ = rows.Close() }()

	dates := make([]string, 0)
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, fmt.Errorf("scan diary date: %w", err)
		}
		dates = append(dates, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate diary dates: %w", err)
	}
	return dates, nil
}

// DiaryDateNutrients holds minimal diary row fields needed for range statistics.
type DiaryDateNutrients struct {
	Date           string
	NutrientsTotal model.NutrientsPer100
}

// ListNutrientsByDateRange fetches date and nutrients_total in one query for fast range stats.
func (r *DiaryRepository) ListNutrientsByDateRange(ctx context.Context, userID int64, start, end string) ([]DiaryDateNutrients, error) {
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT date, nutrients_total FROM diary_entries
		 WHERE user_id = ? AND date >= ? AND date <= ?
		 ORDER BY date, id`,
		userID, start, end,
	)
	if err != nil {
		return nil, fmt.Errorf("list diary nutrients range: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]DiaryDateNutrients, 0)
	for rows.Next() {
		var date, raw string
		if err := rows.Scan(&date, &raw); err != nil {
			return nil, fmt.Errorf("scan diary nutrients row: %w", err)
		}
		nutrients, err := model.UnmarshalNutrientsJSON(raw)
		if err != nil {
			return nil, fmt.Errorf("unmarshal diary nutrients_total: %w", err)
		}
		out = append(out, DiaryDateNutrients{Date: date, NutrientsTotal: nutrients})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate diary nutrients range: %w", err)
	}
	return out, nil
}

// SearchByFoodName returns diary entries whose food_name contains query (case-insensitive), newest first.
func (r *DiaryRepository) SearchByFoodName(ctx context.Context, userID int64, query string) ([]model.DiaryEntry, error) {
	rows, err := r.db.QueryContext(
		ctx,
		diarySelectSQL+`
		WHERE d.user_id = ?
		  AND LOWER(d.food_name) LIKE '%' || LOWER(?) || '%'
		ORDER BY d.date DESC, d.created_at DESC`,
		userID, query,
	)
	if err != nil {
		return nil, fmt.Errorf("search diary by food name: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return collectDiaryEntries(rows)
}

// Update applies partial updates to a diary entry.
func (r *DiaryRepository) Update(ctx context.Context, entryID int64, p DiaryUpdateParams) error {
	sets := make([]string, 0, 12)
	args := make([]any, 0, 13)

	addOpt := func(col string, valid bool, val any) {
		sets = append(sets, col+" = ?")
		if valid {
			args = append(args, val)
		} else {
			args = append(args, nil)
		}
	}

	if p.Date.Set {
		addOpt("date", p.Date.Valid, p.Date.Value)
	}
	if p.MealType.Set {
		addOpt("meal_type", p.MealType.Valid, p.MealType.Value)
	}
	if p.Amount.Set {
		addOpt("amount", p.Amount.Valid, p.Amount.Value)
	}
	if p.Unit.Set {
		addOpt("unit", p.Unit.Valid, p.Unit.Value)
	}
	if p.Grams.Set {
		addOpt("grams", p.Grams.Valid, p.Grams.Value)
	}
	if p.AmountMethod.Set {
		addOpt("amount_method", p.AmountMethod.Valid, p.AmountMethod.Value)
	}
	if p.CustomQuantity.Set {
		addOpt("custom_quantity", p.CustomQuantity.Valid, p.CustomQuantity.Value)
	}
	if p.CustomUnitName.Set {
		addOpt("custom_unit_name", p.CustomUnitName.Valid, p.CustomUnitName.Value)
	}
	if p.FoodName.Set {
		addOpt("food_name", p.FoodName.Valid, p.FoodName.Value)
	}
	if p.FoodSnapshot.Set && p.FoodSnapshot.Valid {
		raw, err := json.Marshal(p.FoodSnapshot.Value)
		if err != nil {
			return fmt.Errorf("marshal food_snapshot: %w", err)
		}
		sets = append(sets, "food_snapshot = ?")
		args = append(args, string(raw))
	}
	if p.NutrientsTotal.Set && p.NutrientsTotal.Valid {
		raw, err := json.Marshal(p.NutrientsTotal.Value)
		if err != nil {
			return fmt.Errorf("marshal nutrients_total: %w", err)
		}
		sets = append(sets, "nutrients_total = ?")
		args = append(args, string(raw))
	}
	if p.CreatedAt.Set && p.CreatedAt.Valid {
		sets = append(sets, "created_at = ?")
		args = append(args, storageTimestampUTC(p.CreatedAt.Value))
	}

	if len(sets) == 0 {
		return nil
	}
	args = append(args, entryID)
	query := fmt.Sprintf("UPDATE diary_entries SET %s, updated_at = datetime('now') WHERE id = ?", strings.Join(sets, ", "))
	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("update diary entry %d: %w", entryID, err)
	}
	return nil
}

// Delete removes a diary entry by ID.
func (r *DiaryRepository) Delete(ctx context.Context, entryID int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM diary_entries WHERE id = ?", entryID)
	if err != nil {
		return fmt.Errorf("delete diary entry %d: %w", entryID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete diary entry rows affected: %w", err)
	}
	if n == 0 {
		return NotFound("Entry not found")
	}
	return nil
}

func scanDiaryEntry(sc rowScanner) (*model.DiaryEntry, error) {
	var e model.DiaryEntry
	var foodIsPrivate int
	var snapshotRaw, nutrientsRaw, createdRaw, updatedRaw string
	if err := sc.Scan(
		&e.ID,
		&e.UserID,
		&e.Date,
		&e.MealType,
		&e.FoodID,
		&foodIsPrivate,
		&snapshotRaw,
		&e.FoodName,
		&e.Amount,
		&e.Unit,
		&e.Grams,
		&e.AmountMethod,
		&e.CustomQuantity,
		&e.CustomUnitName,
		&nutrientsRaw,
		&createdRaw,
		&updatedRaw,
	); err != nil {
		return nil, err
	}
	e.FoodIsPrivate = foodIsPrivate != 0
	if err := json.Unmarshal([]byte(snapshotRaw), &e.FoodSnapshot); err != nil {
		return nil, fmt.Errorf("unmarshal food_snapshot: %w", err)
	}
	if e.FoodSnapshot == nil {
		e.FoodSnapshot = map[string]any{}
	}
	if err := json.Unmarshal([]byte(nutrientsRaw), &e.NutrientsTotal); err != nil {
		return nil, fmt.Errorf("unmarshal nutrients_total: %w", err)
	}
	if e.NutrientsTotal == nil {
		e.NutrientsTotal = map[string]any{}
	}
	e.CreatedAt = model.FormatUTCTimestamp(createdRaw)
	e.UpdatedAt = model.FormatUTCTimestamp(updatedRaw)
	return &e, nil
}

func collectDiaryEntries(rows *sql.Rows) ([]model.DiaryEntry, error) {
	out := make([]model.DiaryEntry, 0)
	for rows.Next() {
		entry, err := scanDiaryEntry(rows)
		if err != nil {
			return nil, fmt.Errorf("scan diary entry: %w", err)
		}
		out = append(out, *entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate diary entries: %w", err)
	}
	return out, nil
}

package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/theontho/nutritiontracker/internal/model"
)

// WeightRepository manages weight_entries persistence.
type WeightRepository struct {
	db *sql.DB
}

func NewWeightRepository(conn *sql.DB) *WeightRepository {
	return &WeightRepository{db: conn}
}

const weightSelectSQL = `
	SELECT id, user_id, date, weight_kg, notes, created_at, updated_at
	FROM weight_entries
`

// Create logs a new weight entry and returns the stored record.
func (r *WeightRepository) Create(ctx context.Context, userID int64, input model.WeightEntryCreate) (*model.WeightEntry, error) {
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO weight_entries (user_id, date, weight_kg, notes)
		VALUES (?, ?, ?, ?)
	`, userID, input.Date, input.WeightKg, input.Notes)
	if err != nil {
		return nil, fmt.Errorf("insert weight entry: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("weight entry last insert id: %w", err)
	}
	return r.GetByID(ctx, id)
}

// GetByID retrieves a weight entry by ID.
func (r *WeightRepository) GetByID(ctx context.Context, entryID int64) (*model.WeightEntry, error) {
	entry, err := scanWeightEntry(r.db.QueryRowContext(
		ctx,
		weightSelectSQL+" WHERE id = ?",
		entryID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Weight entry not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get weight entry %d: %w", entryID, err)
	}
	return entry, nil
}

// GetByIDForUser retrieves a weight entry by ID only if it belongs to userID.
func (r *WeightRepository) GetByIDForUser(ctx context.Context, entryID, userID int64) (*model.WeightEntry, error) {
	entry, err := r.GetByID(ctx, entryID)
	if err != nil {
		return nil, err
	}
	if entry.UserID != userID {
		return nil, NotFound("Weight entry not found")
	}
	return entry, nil
}

// ListByDateRange lists weight entries for userID between start and end (inclusive), ordered by date.
func (r *WeightRepository) ListByDateRange(ctx context.Context, userID int64, start, end string) ([]model.WeightEntry, error) {
	rows, err := r.db.QueryContext(
		ctx,
		weightSelectSQL+" WHERE user_id = ? AND date >= ? AND date <= ? ORDER BY date",
		userID, start, end,
	)
	if err != nil {
		return nil, fmt.Errorf("list weight by date range: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.WeightEntry, 0)
	for rows.Next() {
		entry, err := scanWeightEntry(rows)
		if err != nil {
			return nil, fmt.Errorf("scan weight entry: %w", err)
		}
		out = append(out, *entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate weight entries: %w", err)
	}
	return out, nil
}

// GetLatest retrieves the most recent weight entry for userID.
func (r *WeightRepository) GetLatest(ctx context.Context, userID int64) (*model.WeightEntry, error) {
	entry, err := scanWeightEntry(r.db.QueryRowContext(
		ctx,
		weightSelectSQL+" WHERE user_id = ? ORDER BY date DESC, id DESC LIMIT 1",
		userID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Weight entry not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get latest weight entry: %w", err)
	}
	return entry, nil
}

// Update partially updates a weight entry belonging to userID.
func (r *WeightRepository) Update(ctx context.Context, entryID, userID int64, upd model.WeightEntryUpdate) (*model.WeightEntry, error) {
	if _, err := r.GetByIDForUser(ctx, entryID, userID); err != nil {
		return nil, err
	}

	sets := make([]string, 0, 2)
	args := make([]any, 0, 3)
	if upd.WeightKg.Set && upd.WeightKg.Valid {
		sets = append(sets, "weight_kg = ?")
		args = append(args, upd.WeightKg.Value)
	}
	if upd.Notes.Set {
		sets = append(sets, "notes = ?")
		if upd.Notes.Valid {
			args = append(args, upd.Notes.Value)
		} else {
			args = append(args, nil)
		}
	}
	if len(sets) > 0 {
		args = append(args, entryID)
		query := fmt.Sprintf("UPDATE weight_entries SET %s, updated_at = datetime('now') WHERE id = ?", strings.Join(sets, ", "))
		if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
			return nil, fmt.Errorf("update weight entry %d: %w", entryID, err)
		}
	}
	return r.GetByID(ctx, entryID)
}

// Delete removes a weight entry belonging to userID.
func (r *WeightRepository) Delete(ctx context.Context, entryID, userID int64) error {
	if _, err := r.GetByIDForUser(ctx, entryID, userID); err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, "DELETE FROM weight_entries WHERE id = ?", entryID)
	if err != nil {
		return fmt.Errorf("delete weight entry %d: %w", entryID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete weight entry rows affected: %w", err)
	}
	if n == 0 {
		return NotFound("Weight entry not found")
	}
	return nil
}

func scanWeightEntry(sc rowScanner) (*model.WeightEntry, error) {
	var e model.WeightEntry
	var createdRaw, updatedRaw string
	if err := sc.Scan(
		&e.ID,
		&e.UserID,
		&e.Date,
		&e.WeightKg,
		&e.Notes,
		&createdRaw,
		&updatedRaw,
	); err != nil {
		return nil, err
	}
	e.CreatedAt = model.FormatSQLiteTimestamp(createdRaw)
	e.UpdatedAt = model.FormatSQLiteTimestamp(updatedRaw)
	return &e, nil
}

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

// JournalRepository manages journal_entries persistence.
type JournalRepository struct {
	db *sql.DB
}

func NewJournalRepository(conn *sql.DB) *JournalRepository {
	return &JournalRepository{db: conn}
}

const journalSelectSQL = `
	SELECT id, user_id, date, body, tags, mood_score, stress_score, sleep_quality,
	       created_at, updated_at
	FROM journal_entries
`

// Create inserts a new journal entry and returns the stored record.
func (r *JournalRepository) Create(ctx context.Context, userID int64, input model.JournalEntryCreate) (*model.JournalEntry, error) {
	if err := input.NormalizeAndValidate(); err != nil {
		return nil, Validation(err.Error())
	}
	tagsJSON, err := json.Marshal(input.Tags)
	if err != nil {
		return nil, fmt.Errorf("marshal journal tags: %w", err)
	}
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO journal_entries
			(user_id, date, body, tags, mood_score, stress_score, sleep_quality)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, userID, input.Date, input.Body, string(tagsJSON), input.MoodScore, input.StressScore, input.SleepQuality)
	if err != nil {
		return nil, fmt.Errorf("insert journal entry: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("journal entry last insert id: %w", err)
	}
	return r.GetByID(ctx, id)
}

// GetByID retrieves a journal entry by ID.
func (r *JournalRepository) GetByID(ctx context.Context, entryID int64) (*model.JournalEntry, error) {
	entry, err := scanJournalEntry(r.db.QueryRowContext(
		ctx,
		journalSelectSQL+" WHERE id = ?",
		entryID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Journal entry not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get journal entry %d: %w", entryID, err)
	}
	return entry, nil
}

// GetByIDForUser retrieves a journal entry by ID only if it belongs to userID.
func (r *JournalRepository) GetByIDForUser(ctx context.Context, entryID, userID int64) (*model.JournalEntry, error) {
	entry, err := r.GetByID(ctx, entryID)
	if err != nil {
		return nil, err
	}
	if entry.UserID != userID {
		return nil, NotFound("Journal entry not found")
	}
	return entry, nil
}

// ListByDate returns all journal entries for userID on date ordered by created_at.
func (r *JournalRepository) ListByDate(ctx context.Context, userID int64, date string) ([]model.JournalEntry, error) {
	rows, err := r.db.QueryContext(
		ctx,
		journalSelectSQL+" WHERE user_id = ? AND date = ? ORDER BY created_at",
		userID, date,
	)
	if err != nil {
		return nil, fmt.Errorf("list journal by date: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return collectJournalEntries(rows)
}

// ListByDateRange returns all journal entries for userID between start and end (inclusive).
func (r *JournalRepository) ListByDateRange(ctx context.Context, userID int64, start, end string) ([]model.JournalEntry, error) {
	rows, err := r.db.QueryContext(
		ctx,
		journalSelectSQL+" WHERE user_id = ? AND date >= ? AND date <= ? ORDER BY date, created_at",
		userID, start, end,
	)
	if err != nil {
		return nil, fmt.Errorf("list journal by date range: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return collectJournalEntries(rows)
}

// ListByTag returns all journal entries for userID containing the specified tag (case-insensitive).
func (r *JournalRepository) ListByTag(ctx context.Context, userID int64, tag string) ([]model.JournalEntry, error) {
	rows, err := r.db.QueryContext(
		ctx,
		journalSelectSQL+" WHERE user_id = ? ORDER BY date DESC, created_at DESC",
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list journal by tag: %w", err)
	}
	defer func() { _ = rows.Close() }()

	all, err := collectJournalEntries(rows)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(tag))
	filtered := make([]model.JournalEntry, 0)
	for _, entry := range all {
		if slices.ContainsFunc(entry.Tags, func(t string) bool {
			return strings.ToLower(strings.TrimSpace(t)) == needle
		}) {
			filtered = append(filtered, entry)
		}
	}
	return filtered, nil
}

// Update partially updates a journal entry belonging to userID.
func (r *JournalRepository) Update(ctx context.Context, entryID, userID int64, upd model.JournalEntryUpdate) (*model.JournalEntry, error) {
	if !upd.Body.Set && !upd.Tags.Set && !upd.MoodScore.Set && !upd.StressScore.Set && !upd.SleepQuality.Set {
		return nil, BadRequest("No fields to update")
	}
	if err := upd.Validate(); err != nil {
		return nil, Validation(err.Error())
	}
	if _, err := r.GetByIDForUser(ctx, entryID, userID); err != nil {
		return nil, err
	}

	sets := make([]string, 0, 5)
	args := make([]any, 0, 6)
	addOpt := func(col string, valid bool, val any) {
		sets = append(sets, col+" = ?")
		if valid {
			args = append(args, val)
		} else {
			args = append(args, nil)
		}
	}
	if upd.Body.Set {
		addOpt("body", upd.Body.Valid, upd.Body.Value)
	}
	if upd.Tags.Set {
		tags := upd.Tags.Value
		if !upd.Tags.Valid || tags == nil {
			tags = []string{}
		}
		raw, err := json.Marshal(tags)
		if err != nil {
			return nil, fmt.Errorf("marshal journal tags: %w", err)
		}
		sets = append(sets, "tags = ?")
		args = append(args, string(raw))
	}
	if upd.MoodScore.Set {
		addOpt("mood_score", upd.MoodScore.Valid, upd.MoodScore.Value)
	}
	if upd.StressScore.Set {
		addOpt("stress_score", upd.StressScore.Valid, upd.StressScore.Value)
	}
	if upd.SleepQuality.Set {
		addOpt("sleep_quality", upd.SleepQuality.Valid, upd.SleepQuality.Value)
	}

	args = append(args, entryID)
	query := fmt.Sprintf("UPDATE journal_entries SET %s, updated_at = datetime('now') WHERE id = ?", strings.Join(sets, ", "))
	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		return nil, fmt.Errorf("update journal entry %d: %w", entryID, err)
	}
	return r.GetByID(ctx, entryID)
}

// Delete deletes a journal entry belonging to userID.
func (r *JournalRepository) Delete(ctx context.Context, entryID, userID int64) error {
	if _, err := r.GetByIDForUser(ctx, entryID, userID); err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, "DELETE FROM journal_entries WHERE id = ?", entryID)
	if err != nil {
		return fmt.Errorf("delete journal entry %d: %w", entryID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete journal entry rows affected: %w", err)
	}
	if n == 0 {
		return NotFound("Journal entry not found")
	}
	return nil
}

func scanJournalEntry(sc rowScanner) (*model.JournalEntry, error) {
	var e model.JournalEntry
	var tagsRaw string
	if err := sc.Scan(
		&e.ID,
		&e.UserID,
		&e.Date,
		&e.Body,
		&tagsRaw,
		&e.MoodScore,
		&e.StressScore,
		&e.SleepQuality,
		&e.CreatedAt,
		&e.UpdatedAt,
	); err != nil {
		return nil, err
	}
	var err error
	if e.Tags, err = decodeStringSlice(tagsRaw); err != nil {
		return nil, fmt.Errorf("decode journal tags: %w", err)
	}
	return &e, nil
}

func collectJournalEntries(rows *sql.Rows) ([]model.JournalEntry, error) {
	out := make([]model.JournalEntry, 0)
	for rows.Next() {
		entry, err := scanJournalEntry(rows)
		if err != nil {
			return nil, fmt.Errorf("scan journal entry: %w", err)
		}
		out = append(out, *entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate journal entries: %w", err)
	}
	return out, nil
}

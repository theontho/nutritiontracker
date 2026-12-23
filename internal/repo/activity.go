package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/theontho/nutritiontracker/internal/model"
)

// StepObservationParams holds fields for inserting a raw step observation.
type StepObservationParams struct {
	UserID          int64
	Source          string
	ObservedAt      string
	LocalDate       string
	PeriodStart     string
	PeriodEnd       string
	StepsTotalToday int
	Timezone        string
	RawPayload      any
}

// ActivityRepository manages step_observations and daily_activity persistence.
type ActivityRepository struct {
	db *sql.DB
}

func NewActivityRepository(conn *sql.DB) *ActivityRepository {
	return &ActivityRepository{db: conn}
}

const dailyActivitySelectSQL = `
	SELECT id, user_id, date, source, steps, last_observed_at,
	       anomaly_flag, created_at, updated_at
	FROM daily_activity
`

// CreateObservation records a raw step observation and returns its ID.
func (r *ActivityRepository) CreateObservation(ctx context.Context, p StepObservationParams) (int64, error) {
	rawJSON, err := json.Marshal(p.RawPayload)
	if err != nil {
		return 0, fmt.Errorf("marshal raw_payload: %w", err)
	}
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO step_observations
			(user_id, source, observed_at, local_date, period_start, period_end,
			 steps_total_today, timezone, raw_payload)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		p.UserID,
		p.Source,
		p.ObservedAt,
		p.LocalDate,
		p.PeriodStart,
		p.PeriodEnd,
		p.StepsTotalToday,
		p.Timezone,
		string(rawJSON),
	)
	if err != nil {
		return 0, fmt.Errorf("insert step observation: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("step observation last insert id: %w", err)
	}
	return id, nil
}

// GetDaily retrieves the latest daily activity record for a user on date (optionally filtered by source).
func (r *ActivityRepository) GetDaily(ctx context.Context, userID int64, date string, source *string) (*model.DailyActivity, error) {
	var row *sql.Row
	if source != nil && *source != "" {
		row = r.db.QueryRowContext(
			ctx,
			dailyActivitySelectSQL+" WHERE user_id = ? AND date = ? AND source = ? ORDER BY last_observed_at DESC LIMIT 1",
			userID, date, *source,
		)
	} else {
		row = r.db.QueryRowContext(
			ctx,
			dailyActivitySelectSQL+" WHERE user_id = ? AND date = ? ORDER BY last_observed_at DESC LIMIT 1",
			userID, date,
		)
	}
	act, err := scanDailyActivity(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("No activity data for this date")
	}
	if err != nil {
		return nil, fmt.Errorf("get daily activity: %w", err)
	}
	return act, nil
}

// UpsertDaily inserts or updates a daily_activity record keyed by (user_id, date, source).
func (r *ActivityRepository) UpsertDaily(
	ctx context.Context,
	userID int64,
	date, source string,
	steps int,
	lastObservedAt string,
	anomalyFlag bool,
) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO daily_activity
			(user_id, date, source, steps, last_observed_at, anomaly_flag)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, date, source) DO UPDATE SET
			steps = excluded.steps,
			last_observed_at = excluded.last_observed_at,
			anomaly_flag = excluded.anomaly_flag,
			updated_at = datetime('now')
	`, userID, date, source, steps, lastObservedAt, boolToInt(anomalyFlag))
	if err != nil {
		return fmt.Errorf("upsert daily activity: %w", err)
	}
	return nil
}

// ListByDateRange lists daily_activity rows for a user between start and end (inclusive), ordered by date.
func (r *ActivityRepository) ListByDateRange(ctx context.Context, userID int64, start, end string) ([]model.DailyActivity, error) {
	rows, err := r.db.QueryContext(
		ctx,
		dailyActivitySelectSQL+" WHERE user_id = ? AND date >= ? AND date <= ? ORDER BY date",
		userID, start, end,
	)
	if err != nil {
		return nil, fmt.Errorf("list daily activity by date range: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.DailyActivity, 0)
	for rows.Next() {
		act, err := scanDailyActivity(rows)
		if err != nil {
			return nil, fmt.Errorf("scan daily activity: %w", err)
		}
		out = append(out, *act)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate daily activity: %w", err)
	}
	return out, nil
}

func scanDailyActivity(sc rowScanner) (*model.DailyActivity, error) {
	var a model.DailyActivity
	var anomaly int
	if err := sc.Scan(
		&a.ID,
		&a.UserID,
		&a.Date,
		&a.Source,
		&a.Steps,
		&a.LastObservedAt,
		&anomaly,
		&a.CreatedAt,
		&a.UpdatedAt,
	); err != nil {
		return nil, err
	}
	a.AnomalyFlag = anomaly != 0
	return &a, nil
}

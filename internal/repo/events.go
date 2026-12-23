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

// EventTypeRepository manages user-defined event_types persistence.
type EventTypeRepository struct {
	db *sql.DB
}

func NewEventTypeRepository(conn *sql.DB) *EventTypeRepository {
	return &EventTypeRepository{db: conn}
}

const eventTypeSelectSQL = `
	SELECT id, user_id, name, unit, notes, is_private, measurement_kind,
	       created_at, updated_at
	FROM event_types
`

// Create defines a new event type for userID.
func (r *EventTypeRepository) Create(ctx context.Context, userID int64, input model.EventTypeCreate) (*model.EventType, error) {
	if err := input.NormalizeAndValidate(); err != nil {
		return nil, Validation(err.Error())
	}
	if input.MeasurementKind == "mood" && input.Unit != nil {
		return nil, Validation("Mood event types do not use a numeric unit")
	}

	res, err := r.db.ExecContext(ctx, `
		INSERT INTO event_types
			(user_id, name, unit, notes, is_private, measurement_kind)
		VALUES (?, ?, ?, ?, ?, ?)
	`, userID, input.Name, input.Unit, input.Notes, boolToInt(input.IsPrivate), input.MeasurementKind)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return nil, Conflict(fmt.Sprintf("Event type '%s' already exists", input.Name))
		}
		return nil, fmt.Errorf("insert event type: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("event type last insert id: %w", err)
	}
	return r.GetByID(ctx, id, userID)
}

// GetByID retrieves an event type belonging to userID.
func (r *EventTypeRepository) GetByID(ctx context.Context, typeID, userID int64) (*model.EventType, error) {
	et, err := scanEventType(r.db.QueryRowContext(
		ctx,
		eventTypeSelectSQL+" WHERE id = ? AND user_id = ?",
		typeID, userID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Event type not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get event type %d: %w", typeID, err)
	}
	return et, nil
}

// GetByName retrieves an event type by name for userID.
func (r *EventTypeRepository) GetByName(ctx context.Context, name string, userID int64) (*model.EventType, error) {
	et, err := scanEventType(r.db.QueryRowContext(
		ctx,
		eventTypeSelectSQL+" WHERE user_id = ? AND name = ?",
		userID, name,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Event type not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get event type by name %q: %w", name, err)
	}
	return et, nil
}

// List returns all event types defined by userID ordered by name.
func (r *EventTypeRepository) List(ctx context.Context, userID int64) ([]model.EventType, error) {
	rows, err := r.db.QueryContext(
		ctx,
		eventTypeSelectSQL+" WHERE user_id = ? ORDER BY name",
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list event types: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.EventType, 0)
	for rows.Next() {
		et, err := scanEventType(rows)
		if err != nil {
			return nil, fmt.Errorf("scan event type: %w", err)
		}
		out = append(out, *et)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate event types: %w", err)
	}
	return out, nil
}

// Update partially updates an event type, enforcing measurement_kind and uniqueness rules.
func (r *EventTypeRepository) Update(ctx context.Context, typeID, userID int64, upd model.EventTypeUpdate) (*model.EventType, error) {
	if !upd.Name.Set && !upd.Unit.Set && !upd.Notes.Set && !upd.IsPrivate.Set && !upd.MeasurementKind.Set {
		return nil, BadRequest("No fields to update")
	}
	if err := upd.Validate(); err != nil {
		return nil, Validation(err.Error())
	}

	existing, err := r.GetByID(ctx, typeID, userID)
	if err != nil {
		return nil, err
	}

	nextKind := existing.MeasurementKind
	if upd.MeasurementKind.Set && upd.MeasurementKind.Valid {
		nextKind = upd.MeasurementKind.Value
	}
	nextUnit := existing.Unit
	if upd.Unit.Set {
		if upd.Unit.Valid {
			v := upd.Unit.Value
			nextUnit = &v
		} else {
			nextUnit = nil
		}
	}
	if nextKind == "mood" && nextUnit != nil {
		return nil, Validation("Mood event types do not use a numeric unit")
	}
	if upd.MeasurementKind.Set && upd.MeasurementKind.Valid && upd.MeasurementKind.Value != existing.MeasurementKind {
		logged, err := r.CountEvents(ctx, typeID, userID)
		if err != nil {
			return nil, err
		}
		if logged > 0 {
			return nil, Conflict("Cannot change measurement kind after events have been logged")
		}
	}

	sets := make([]string, 0, 5)
	args := make([]any, 0, 7)
	addOpt := func(col string, valid bool, val any) {
		sets = append(sets, col+" = ?")
		if valid {
			args = append(args, val)
		} else {
			args = append(args, nil)
		}
	}
	if upd.Name.Set {
		addOpt("name", upd.Name.Valid, upd.Name.Value)
	}
	if upd.Unit.Set {
		addOpt("unit", upd.Unit.Valid, upd.Unit.Value)
	}
	if upd.Notes.Set {
		addOpt("notes", upd.Notes.Valid, upd.Notes.Value)
	}
	if upd.IsPrivate.Set {
		addOpt("is_private", upd.IsPrivate.Valid, boolToInt(upd.IsPrivate.Value))
	}
	if upd.MeasurementKind.Set {
		addOpt("measurement_kind", upd.MeasurementKind.Valid, upd.MeasurementKind.Value)
	}

	args = append(args, typeID, userID)
	query := fmt.Sprintf(
		"UPDATE event_types SET %s, updated_at = datetime('now') WHERE id = ? AND user_id = ?",
		strings.Join(sets, ", "),
	)
	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		if isUniqueConstraintErr(err) {
			return nil, Conflict(fmt.Sprintf("Event type '%s' already exists", upd.Name.Value))
		}
		return nil, fmt.Errorf("update event type %d: %w", typeID, err)
	}
	return r.GetByID(ctx, typeID, userID)
}

// CountEvents counts logged events referencing typeID for userID.
func (r *EventTypeRepository) CountEvents(ctx context.Context, typeID, userID int64) (int64, error) {
	var count int64
	if err := r.db.QueryRowContext(
		ctx,
		"SELECT COUNT(*) FROM events WHERE event_type_id = ? AND user_id = ?",
		typeID, userID,
	).Scan(&count); err != nil {
		return 0, fmt.Errorf("count events for type %d: %w", typeID, err)
	}
	return count, nil
}

// Delete removes an event type. Refuses with ErrConflict when events exist unless cascade is true.
func (r *EventTypeRepository) Delete(ctx context.Context, typeID, userID int64, cascade bool) error {
	if _, err := r.GetByID(ctx, typeID, userID); err != nil {
		return err
	}
	logged, err := r.CountEvents(ctx, typeID, userID)
	if err != nil {
		return err
	}
	if logged > 0 && !cascade {
		return Conflict(fmt.Sprintf(
			"Event type still has %d event(s). Delete them first, or pass cascade=true to remove them with it.",
			logged,
		))
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete event type: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if cascade {
		if _, err := tx.ExecContext(
			ctx,
			"DELETE FROM events WHERE event_type_id = ? AND user_id = ?",
			typeID, userID,
		); err != nil {
			return fmt.Errorf("cascade delete events for type %d: %w", typeID, err)
		}
	}
	if _, err := tx.ExecContext(
		ctx,
		"DELETE FROM event_types WHERE id = ? AND user_id = ?",
		typeID, userID,
	); err != nil {
		return fmt.Errorf("delete event type %d: %w", typeID, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete event type: %w", err)
	}
	return nil
}

// EventListFilter filters events in EventRepository.List.
type EventListFilter struct {
	Start       *string
	End         *string
	EventTypeID *int64
	Limit       int
	Offset      int
}

// EventRepository manages events persistence and summary aggregation.
type EventRepository struct {
	db    *sql.DB
	types *EventTypeRepository
}

func NewEventRepository(conn *sql.DB) *EventRepository {
	return &EventRepository{
		db:    conn,
		types: NewEventTypeRepository(conn),
	}
}

const eventSelectSQL = `
	SELECT e.id, e.user_id, e.event_type_id,
	       t.name AS event_type_name,
	       t.is_private AS event_type_is_private,
	       t.measurement_kind AS event_type_measurement_kind,
	       e.date, e.at, e.value, e.unit, e.notes, e.mood,
	       e.created_at, e.updated_at
	FROM events e
	JOIN event_types t ON t.id = e.event_type_id
`

// Create logs a new event, inheriting unit from the event type when input.Unit is unset.
func (r *EventRepository) Create(ctx context.Context, userID int64, input model.EventCreate) (*model.Event, error) {
	if err := input.NormalizeAndValidate(); err != nil {
		return nil, Validation(err.Error())
	}

	eventType, err := r.types.GetByID(ctx, input.EventTypeID, userID)
	if err != nil {
		return nil, err
	}

	var unitPtr *string
	if input.Unit.Set {
		if input.Unit.Valid {
			v := input.Unit.Value
			unitPtr = &v
		}
	}
	var moodPtr *model.MoodState
	if input.Mood.Set && input.Mood.Valid {
		ms := input.Mood.Value
		moodPtr = &ms
	}

	if err := validateEventForKind(eventType.MeasurementKind, input.Value, unitPtr, moodPtr, input.Mood.Set); err != nil {
		return nil, err
	}

	if !input.Unit.Set {
		unitPtr = eventType.Unit
	}

	var moodVal any
	if moodPtr != nil {
		raw, err := json.Marshal(moodPtr)
		if err != nil {
			return nil, fmt.Errorf("marshal event mood: %w", err)
		}
		moodVal = string(raw)
	}

	res, err := r.db.ExecContext(ctx, `
		INSERT INTO events
			(user_id, event_type_id, date, at, value, unit, notes, mood)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, userID, input.EventTypeID, input.Date, input.At, input.Value, unitPtr, input.Notes, moodVal)
	if err != nil {
		return nil, fmt.Errorf("insert event: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("event last insert id: %w", err)
	}
	return r.GetByID(ctx, id, userID)
}

func validateEventForKind(kind string, value *float64, unit *string, mood *model.MoodState, moodExplicit bool) error {
	switch kind {
	case "mood":
		if value != nil || unit != nil {
			return Validation("Mood events do not use value or unit")
		}
		if mood == nil {
			return Validation("Mood events require structured mood data")
		}
	case "generic", "bristol_stool", "urine_color":
		if moodExplicit || mood != nil {
			return Validation("Structured mood data requires a mood event type")
		}
	default:
		return Validation(fmt.Sprintf("invalid measurement_kind %q", kind))
	}
	return nil
}

// GetByID retrieves a single event belonging to userID.
func (r *EventRepository) GetByID(ctx context.Context, eventID, userID int64) (*model.Event, error) {
	ev, err := scanEvent(r.db.QueryRowContext(
		ctx,
		eventSelectSQL+" WHERE e.id = ? AND e.user_id = ?",
		eventID, userID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("Event not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get event %d: %w", eventID, err)
	}
	return ev, nil
}

// List lists events for userID ordered by date DESC, at DESC, id DESC.
func (r *EventRepository) List(ctx context.Context, userID int64, filter EventListFilter) ([]model.Event, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	clauses := []string{"e.user_id = ?"}
	args := []any{userID}
	if filter.Start != nil && *filter.Start != "" {
		clauses = append(clauses, "e.date >= ?")
		args = append(args, *filter.Start)
	}
	if filter.End != nil && *filter.End != "" {
		clauses = append(clauses, "e.date <= ?")
		args = append(args, *filter.End)
	}
	if filter.EventTypeID != nil {
		clauses = append(clauses, "e.event_type_id = ?")
		args = append(args, *filter.EventTypeID)
	}
	args = append(args, limit, offset)

	query := fmt.Sprintf(
		"%s WHERE %s ORDER BY e.date DESC, e.at DESC, e.id DESC LIMIT ? OFFSET ?",
		eventSelectSQL,
		strings.Join(clauses, " AND "),
	)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.Event, 0)
	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		out = append(out, *ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate events: %w", err)
	}
	return out, nil
}

// Update partially updates a logged event, enforcing measurement_kind rules.
func (r *EventRepository) Update(ctx context.Context, eventID, userID int64, upd model.EventUpdate) (*model.Event, error) {
	if !upd.Date.Set && !upd.At.Set && !upd.Value.Set && !upd.Unit.Set && !upd.Notes.Set && !upd.Mood.Set {
		return nil, BadRequest("No fields to update")
	}
	if err := upd.Validate(); err != nil {
		return nil, Validation(err.Error())
	}

	existing, err := r.GetByID(ctx, eventID, userID)
	if err != nil {
		return nil, err
	}

	if existing.EventTypeMeasurementKind == "mood" {
		if upd.Mood.Set && !upd.Mood.Valid {
			return nil, Validation("Mood events require structured mood data")
		}
		if (upd.Value.Set && upd.Value.Valid) || (upd.Unit.Set && upd.Unit.Valid) {
			return nil, Validation("Mood events do not use value or unit")
		}
	} else if upd.Mood.Set {
		return nil, Validation("Structured mood data requires a mood event type")
	}

	sets := make([]string, 0, 6)
	args := make([]any, 0, 8)
	addOpt := func(col string, valid bool, val any) {
		sets = append(sets, col+" = ?")
		if valid {
			args = append(args, val)
		} else {
			args = append(args, nil)
		}
	}

	if upd.Date.Set {
		addOpt("date", upd.Date.Valid, upd.Date.Value)
	}
	if upd.At.Set {
		addOpt("at", upd.At.Valid, upd.At.Value)
	}
	if upd.Value.Set {
		addOpt("value", upd.Value.Valid, upd.Value.Value)
	}
	if upd.Unit.Set {
		addOpt("unit", upd.Unit.Valid, upd.Unit.Value)
	}
	if upd.Notes.Set {
		addOpt("notes", upd.Notes.Valid, upd.Notes.Value)
	}
	if upd.Mood.Set {
		if upd.Mood.Valid {
			raw, err := json.Marshal(&upd.Mood.Value)
			if err != nil {
				return nil, fmt.Errorf("marshal event mood: %w", err)
			}
			sets = append(sets, "mood = ?")
			args = append(args, string(raw))
		} else {
			sets = append(sets, "mood = ?")
			args = append(args, nil)
		}
	}

	args = append(args, eventID, userID)
	query := fmt.Sprintf(
		"UPDATE events SET %s, updated_at = datetime('now') WHERE id = ? AND user_id = ?",
		strings.Join(sets, ", "),
	)
	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		return nil, fmt.Errorf("update event %d: %w", eventID, err)
	}
	return r.GetByID(ctx, eventID, userID)
}

// Delete deletes a logged event belonging to userID.
func (r *EventRepository) Delete(ctx context.Context, eventID, userID int64) error {
	res, err := r.db.ExecContext(
		ctx,
		"DELETE FROM events WHERE id = ? AND user_id = ?",
		eventID, userID,
	)
	if err != nil {
		return fmt.Errorf("delete event %d: %w", eventID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete event rows affected: %w", err)
	}
	if n == 0 {
		return NotFound("Event not found")
	}
	return nil
}

// Summary aggregates events per type and unit over an optional date range.
func (r *EventRepository) Summary(ctx context.Context, userID int64, start, end *string) ([]model.EventSummaryRow, error) {
	clauses := []string{"e.user_id = ?"}
	args := []any{userID}
	if start != nil && *start != "" {
		clauses = append(clauses, "e.date >= ?")
		args = append(args, *start)
	}
	if end != nil && *end != "" {
		clauses = append(clauses, "e.date <= ?")
		args = append(args, *end)
	}

	query := fmt.Sprintf(`
		SELECT
			e.event_type_id                                  AS event_type_id,
			t.name                                           AS event_type_name,
			t.is_private                                     AS event_type_is_private,
			e.unit                                           AS unit,
			COUNT(*)                                         AS count,
			SUM(CASE WHEN e.value IS NULL THEN 1 ELSE 0 END) AS unmeasured_count,
			SUM(e.value)                                     AS total_value
		FROM events e
		JOIN event_types t ON t.id = e.event_type_id
		WHERE %s
		GROUP BY e.event_type_id, t.is_private, e.unit
		ORDER BY t.name, e.unit
	`, strings.Join(clauses, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("summarize events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.EventSummaryRow, 0)
	for rows.Next() {
		var row model.EventSummaryRow
		var isPrivate int
		if err := rows.Scan(
			&row.EventTypeID,
			&row.EventTypeName,
			&isPrivate,
			&row.Unit,
			&row.Count,
			&row.UnmeasuredCount,
			&row.TotalValue,
		); err != nil {
			return nil, fmt.Errorf("scan event summary row: %w", err)
		}
		row.EventTypeIsPrivate = isPrivate != 0
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate event summary: %w", err)
	}
	return out, nil
}

func scanEventType(sc rowScanner) (*model.EventType, error) {
	var et model.EventType
	var isPrivate int
	if err := sc.Scan(
		&et.ID,
		&et.UserID,
		&et.Name,
		&et.Unit,
		&et.Notes,
		&isPrivate,
		&et.MeasurementKind,
		&et.CreatedAt,
		&et.UpdatedAt,
	); err != nil {
		return nil, err
	}
	et.IsPrivate = isPrivate != 0
	return &et, nil
}

func scanEvent(sc rowScanner) (*model.Event, error) {
	var ev model.Event
	var isPrivate int
	var moodRaw *string
	if err := sc.Scan(
		&ev.ID,
		&ev.UserID,
		&ev.EventTypeID,
		&ev.EventTypeName,
		&isPrivate,
		&ev.EventTypeMeasurementKind,
		&ev.Date,
		&ev.At,
		&ev.Value,
		&ev.Unit,
		&ev.Notes,
		&moodRaw,
		&ev.CreatedAt,
		&ev.UpdatedAt,
	); err != nil {
		return nil, err
	}
	ev.EventTypeIsPrivate = isPrivate != 0
	if moodRaw != nil && *moodRaw != "" {
		var ms model.MoodState
		if err := json.Unmarshal([]byte(*moodRaw), &ms); err != nil {
			return nil, fmt.Errorf("unmarshal event mood: %w", err)
		}
		ev.Mood = &ms
	}
	return &ev, nil
}

package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/repo"
)

// ActivityService handles importing cumulative step observations and updating daily activity totals.
type ActivityService struct {
	repo *repo.ActivityRepository
}

func NewActivityService(activityRepo *repo.ActivityRepository) *ActivityService {
	return &ActivityService{repo: activityRepo}
}

// DeriveLocalDate extracts the local YYYY-MM-DD date from observedAt.
// observed_at is sent as the client's local timestamp (e.g. Apple Shortcuts "2026-05-19T14:00:00-07:00"),
// so its leading YYYY-MM-DD date prefix is the authoritative local date.
// If observedAt is UTC ("Z") and timezone is a valid IANA zone, the date prefix is still preserved when
// it matches Python's observed_at[:10] contract; invalid date prefixes are rejected.
func DeriveLocalDate(observedAt, timezone string) (string, error) {
	trimmed := strings.TrimSpace(observedAt)
	if len(trimmed) < 10 {
		return "", repo.Validation("observed_at must start with YYYY-MM-DD")
	}
	localDate := trimmed[:10]
	if err := model.ValidateISODate(localDate); err != nil {
		return "", repo.Validation("observed_at must start with YYYY-MM-DD")
	}
	if tz := strings.TrimSpace(timezone); tz != "" {
		// Validate IANA timezone if provided (best-effort parse; accept UTC/IANA names).
		if _, err := time.LoadLocation(tz); err != nil {
			return "", repo.Validation("invalid timezone: " + tz)
		}
	}
	return localDate, nil
}

// ImportSteps stores every raw step observation and updates daily_activity monotonically.
// If a newer observation reports fewer steps than the existing daily total, anomaly_flag is set to true
// while keeping the previous step count and last_observed_at unchanged.
// Older observations are recorded in step_observations without modifying daily_activity.
func (s *ActivityService) ImportSteps(
	ctx context.Context,
	userID int64,
	req model.StepImportRequest,
) (*model.DailyActivity, error) {
	if strings.TrimSpace(req.Source) == "" {
		return nil, repo.Validation("source is required")
	}
	localDate, err := DeriveLocalDate(req.ObservedAt, req.Timezone)
	if err != nil {
		return nil, err
	}

	if _, err := s.repo.CreateObservation(ctx, repo.StepObservationParams{
		UserID:          userID,
		Source:          req.Source,
		ObservedAt:      req.ObservedAt,
		LocalDate:       localDate,
		PeriodStart:     req.PeriodStart,
		PeriodEnd:       req.PeriodEnd,
		StepsTotalToday: req.StepsTotalToday,
		Timezone:        req.Timezone,
		RawPayload:      req,
	}); err != nil {
		return nil, err
	}

	existing, err := s.repo.GetDaily(ctx, userID, localDate, &req.Source)
	if errors.Is(err, repo.ErrNotFound) {
		if err := s.repo.UpsertDaily(ctx, userID, localDate, req.Source, req.StepsTotalToday, req.ObservedAt, false); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else if req.ObservedAt > existing.LastObservedAt {
		anomaly := req.StepsTotalToday < existing.Steps
		newSteps := req.StepsTotalToday
		newLastObserved := req.ObservedAt
		if anomaly {
			newSteps = existing.Steps
			newLastObserved = existing.LastObservedAt
		}
		if err := s.repo.UpsertDaily(ctx, userID, localDate, req.Source, newSteps, newLastObserved, anomaly); err != nil {
			return nil, err
		}
	}

	return s.repo.GetDaily(ctx, userID, localDate, nil)
}

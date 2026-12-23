package service

import (
	"context"
	"errors"
	"math"

	"github.com/theontho/nutritiontracker/internal/model"
	"github.com/theontho/nutritiontracker/internal/repo"
)

// NetCarbDeductions are subtracted from carbs_g when deriving missing net_carbs_g.
var NetCarbDeductions = []string{"fiber_g", "sugar_alcohol_g", "allulose_g"}

func round2(v float64) float64 {
	r := math.Round(v*100) / 100
	if r == 0 {
		return 0
	}
	return r
}

func nutrientValue(values *model.NutrientsPer100, field string) *float64 {
	val := values.Get(field)
	if field != "net_carbs_g" || val != nil {
		return val
	}
	if values.CarbsG == nil {
		return nil
	}
	var deductions float64
	for _, name := range NetCarbDeductions {
		if d := values.Get(name); d != nil {
			deductions += *d
		}
	}
	derived := *values.CarbsG - deductions
	if derived < 0 {
		derived = 0
	}
	return &derived
}

// ScaleNutrients scales all 169 nutrient values by factor, rounding each known value to 2 decimal places.
// Missing net_carbs_g is derived from carbs_g minus fiber, sugar alcohols, and allulose (clamped at 0).
func ScaleNutrients(values model.NutrientsPer100, factor float64) model.NutrientsPer100 {
	var out model.NutrientsPer100
	dstPtrs := out.FieldPtrs()
	for i, field := range model.NutrientFields {
		val := nutrientValue(&values, field)
		if val == nil {
			continue
		}
		scaled := round2(*val * factor)
		*dstPtrs[i] = &scaled
	}
	return out
}

// ScaleNutrientsMap scales a map of nutrient values by factor and returns a map with all 169 keys.
func ScaleNutrientsMap(values map[string]any, factor float64) map[string]any {
	scaled := ScaleNutrients(model.NutrientsFromMap(values), factor)
	return nutrientsToAnyMap(scaled)
}

func nutrientsToAnyMap(n model.NutrientsPer100) map[string]any {
	ptrs := n.FieldPtrs()
	out := make(map[string]any, len(model.NutrientFields))
	for i, field := range model.NutrientFields {
		if *ptrs[i] == nil {
			out[field] = nil
		} else {
			out[field] = **ptrs[i]
		}
	}
	return out
}

// SumNutrients sums each nutrient across items, rounding to 2 decimal places.
// When emptyIsZero is true and items is empty, every nutrient is set to 0.0.
// When items is non-empty, nutrients that are nil in every item remain nil (unknown).
func SumNutrients(items []model.NutrientsPer100, emptyIsZero bool) model.NutrientsPer100 {
	var out model.NutrientsPer100
	dstPtrs := out.FieldPtrs()

	if len(items) == 0 {
		if emptyIsZero {
			for i := range dstPtrs {
				z := 0.0
				*dstPtrs[i] = &z
			}
		}
		return out
	}

	itemPtrs := make([][]**float64, len(items))
	for j := range items {
		itemPtrs[j] = items[j].FieldPtrs()
	}

	for i := range model.NutrientFields {
		var sum float64
		var found bool
		for j := range items {
			if p := *itemPtrs[j][i]; p != nil {
				sum += *p
				found = true
			}
		}
		if found {
			rounded := round2(sum)
			*dstPtrs[i] = &rounded
		}
	}
	return out
}

// SumNutrientsMaps converts each map into NutrientsPer100 and sums them.
func SumNutrientsMaps(items []map[string]any, emptyIsZero bool) model.NutrientsPer100 {
	parsed := make([]model.NutrientsPer100, len(items))
	for i, m := range items {
		parsed[i] = model.NutrientsFromMap(m)
	}
	return SumNutrients(parsed, emptyIsZero)
}

// StatsService computes daily and multi-day nutrition summaries.
type StatsService struct {
	diary    *repo.DiaryRepository
	activity *repo.ActivityRepository
}

func NewStatsService(diaryRepo *repo.DiaryRepository, activityRepo *repo.ActivityRepository) *StatsService {
	return &StatsService{
		diary:    diaryRepo,
		activity: activityRepo,
	}
}

// ComputeDailyStats aggregates diary entries for a single date into total and per-meal totals.
func ComputeDailyStats(entries []model.DiaryEntry, date string) model.DailyStats {
	meals := make(map[string]model.NutrientsPer100, len(model.ValidMealTypes))
	allMaps := make([]map[string]any, 0, len(entries))
	byMeal := make(map[string][]map[string]any, len(model.ValidMealTypes))

	for _, e := range entries {
		allMaps = append(allMaps, e.NutrientsTotal)
		byMeal[e.MealType] = append(byMeal[e.MealType], e.NutrientsTotal)
	}
	for _, meal := range model.ValidMealTypes {
		meals[meal] = SumNutrientsMaps(byMeal[meal], true)
	}

	return model.DailyStats{
		Date:       date,
		Total:      SumNutrientsMaps(allMaps, true),
		Meals:      meals,
		EntryCount: len(entries),
	}
}

// DailyStats returns daily nutrition totals, meal breakdown, and optional activity summary for date.
func (s *StatsService) DailyStats(ctx context.Context, userID int64, date string) (model.DailyStats, error) {
	entries, err := s.diary.ListByDate(ctx, userID, date)
	if err != nil {
		return model.DailyStats{}, err
	}
	stats := ComputeDailyStats(entries, date)

	if s.activity != nil {
		act, err := s.activity.GetDaily(ctx, userID, date, nil)
		if err == nil && act != nil {
			stats.Activity = &model.ActivitySummary{
				Steps:          act.Steps,
				Source:         act.Source,
				LastObservedAt: act.LastObservedAt,
				AnomalyFlag:    act.AnomalyFlag,
			}
		} else if err != nil && !errors.Is(err, repo.ErrNotFound) {
			return model.DailyStats{}, err
		}
	}
	return stats, nil
}

// RangeStats returns daily nutrition totals for every date in [start, end] that has diary entries.
func (s *StatsService) RangeStats(ctx context.Context, userID int64, start, end string) ([]model.RangeDailyStats, error) {
	rows, err := s.diary.ListNutrientsByDateRange(ctx, userID, start, end)
	if err != nil {
		return nil, err
	}
	results := make([]model.RangeDailyStats, 0)
	var currentDate string
	var batch []model.NutrientsPer100
	flush := func() {
		if currentDate == "" {
			return
		}
		results = append(results, model.RangeDailyStats{
			Date:       currentDate,
			Total:      SumNutrients(batch, true),
			EntryCount: len(batch),
		})
	}
	for _, row := range rows {
		if row.Date != currentDate {
			flush()
			currentDate = row.Date
			batch = batch[:0]
		}
		batch = append(batch, row.NutrientsTotal)
	}
	flush()
	return results, nil
}

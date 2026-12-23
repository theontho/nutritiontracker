package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/theontho/nutritiontracker/internal/sources"
)

// Optional tracks whether a JSON field was omitted, set to null, or set to a value.
type Optional[T any] struct {
	Set   bool
	Valid bool
	Value T
}

func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		o.Valid = false
		var zero T
		o.Value = zero
		return nil
	}
	if err := json.Unmarshal(trimmed, &o.Value); err != nil {
		return err
	}
	o.Valid = true
	return nil
}

// Some constructs a set, non-null Optional.
func Some[T any](v T) Optional[T] {
	return Optional[T]{Set: true, Valid: true, Value: v}
}

// Null constructs a set, explicit-null Optional.
func Null[T any]() Optional[T] {
	return Optional[T]{Set: true, Valid: false}
}

// FormatSQLiteTimestamp converts a SQLite datetime string ('YYYY-MM-DD HH:MM:SS' or ISO-8601)
// into an ISO-8601 string matching FastAPI's datetime serialization.
func FormatSQLiteTimestamp(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05.999999",
		"2006-01-02T15:04:05",
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			if strings.ContainsAny(raw, "Zz") || strings.Contains(raw[10:], "+") || strings.Contains(raw[10:], "-") {
				return t.Format(time.RFC3339Nano)
			}
			return t.Format("2006-01-02T15:04:05")
		}
	}
	return strings.Replace(raw, " ", "T", 1)
}

// FormatUTCTimestamp formats a timestamp as UTC RFC3339 (matching DiaryEntry's timestamps_are_utc).
func FormatUTCTimestamp(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05.999999",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05.999999",
		"2006-01-02T15:04:05",
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return raw
}

// ValidateISODate checks that s is a valid YYYY-MM-DD calendar date.
func ValidateISODate(s string) error {
	if len(s) != 10 {
		return errors.New("date must be YYYY-MM-DD")
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return errors.New("date must be YYYY-MM-DD")
	}
	return nil
}

// ParseOffsetTimestamp parses an RFC3339 timestamp and ensures it has an explicit UTC offset.
func ParseOffsetTimestamp(raw string) (time.Time, string, error) {
	// Reject naive timestamps without Z or +/-HH:MM
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		// Also try space separator with offset
		t, err = time.Parse("2006-01-02 15:04:05.999999999Z07:00", raw)
		if err != nil {
			t, err = time.Parse("2006-01-02 15:04:05Z07:00", raw)
			if err != nil {
				return time.Time{}, "", errors.New("eaten_at must include a UTC offset")
			}
		}
	}
	localDate := t.Format("2006-01-02")
	return t, localDate, nil
}

// ValidateTimeOfDay accepts HH:MM or HH:MM:SS and normalizes to HH:MM:SS (matching Python time.fromisoformat().isoformat()).
func ValidateTimeOfDay(raw string) (string, error) {
	for _, layout := range []string{"15:04:05", "15:04", "15:04:05.999999"} {
		if t, err := time.Parse(layout, raw); err == nil {
			if strings.Contains(raw, ".") {
				return t.Format("15:04:05.000000"), nil
			}
			return t.Format("15:04:05"), nil
		}
	}
	return "", errors.New("at must be a local time, HH:MM or HH:MM:SS")
}

// --- Food Models ---

type FoodCreate struct {
	Source              string          `json:"source"`
	SourceCode          *string         `json:"source_code"`
	IsPrivate           bool            `json:"is_private"`
	Name                string          `json:"name"`
	Brand               *string         `json:"brand"`
	Barcode             *string         `json:"barcode"`
	ImageURL            *string         `json:"image_url"`
	ServingQuantity     *float64        `json:"serving_quantity"`
	ServingUnit         *string         `json:"serving_unit"`
	ServingSizeText     *string         `json:"serving_size_text"`
	IngredientsText     *string         `json:"ingredients_text"`
	AllergensTags       []string        `json:"allergens_tags"`
	DietaryTags         []string        `json:"dietary_tags"`
	CategoriesTags      []string        `json:"categories_tags"`
	LabelsTags          []string        `json:"labels_tags"`
	CountriesTags       []string        `json:"countries_tags"`
	NutriscoreGrade     *string         `json:"nutriscore_grade"`
	NovaGroup           *int            `json:"nova_group"`
	ProductQuantity     *float64        `json:"product_quantity"`
	ProductQuantityUnit *string         `json:"product_quantity_unit"`
	BaseQuantity        *float64        `json:"base_quantity"`
	BaseUnit            string          `json:"base_unit"`
	DensityGPerML       *float64        `json:"density_g_per_ml"`
	Nutrients           NutrientsPer100 `json:"nutrients"`
}

func (f *FoodCreate) NormalizeAndValidate() error {
	if f.Source == "" {
		f.Source = "custom"
	}
	if !sources.IsValidSource(f.Source) {
		return fmt.Errorf("invalid food source %q", f.Source)
	}
	if f.Name == "" {
		return errors.New("name is required")
	}
	if f.BaseQuantity == nil {
		q := 100.0
		f.BaseQuantity = &q
	}
	if f.BaseUnit == "" {
		f.BaseUnit = "g"
	}
	if f.AllergensTags == nil {
		f.AllergensTags = []string{}
	}
	if f.DietaryTags == nil {
		f.DietaryTags = []string{}
	}
	if f.CategoriesTags == nil {
		f.CategoriesTags = []string{}
	}
	if f.LabelsTags == nil {
		f.LabelsTags = []string{}
	}
	if f.CountriesTags == nil {
		f.CountriesTags = []string{}
	}
	return nil
}

type FoodUpdate struct {
	IsPrivate           Optional[bool]                `json:"is_private"`
	Name                Optional[string]              `json:"name"`
	Brand               Optional[string]              `json:"brand"`
	Barcode             Optional[string]              `json:"barcode"`
	ImageURL            Optional[string]              `json:"image_url"`
	ServingQuantity     Optional[float64]             `json:"serving_quantity"`
	ServingUnit         Optional[string]              `json:"serving_unit"`
	ServingSizeText     Optional[string]              `json:"serving_size_text"`
	IngredientsText     Optional[string]              `json:"ingredients_text"`
	AllergensTags       Optional[[]string]            `json:"allergens_tags"`
	DietaryTags         Optional[[]string]            `json:"dietary_tags"`
	CategoriesTags      Optional[[]string]            `json:"categories_tags"`
	LabelsTags          Optional[[]string]            `json:"labels_tags"`
	CountriesTags       Optional[[]string]            `json:"countries_tags"`
	NutriscoreGrade     Optional[string]              `json:"nutriscore_grade"`
	NovaGroup           Optional[int]                 `json:"nova_group"`
	ProductQuantity     Optional[float64]             `json:"product_quantity"`
	ProductQuantityUnit Optional[string]              `json:"product_quantity_unit"`
	DensityGPerML       Optional[float64]             `json:"density_g_per_ml"`
	Nutrients           Optional[map[string]*float64] `json:"nutrients"`
}

type FoodSourceOut struct {
	Code           string                 `json:"code"`
	Label          string                 `json:"label"`
	Publisher      string                 `json:"publisher"`
	Tier           int                    `json:"tier"`
	DataMethod     sources.FoodDataMethod `json:"data_method"`
	License        string                 `json:"license"`
	URL            string                 `json:"url"`
	Citation       *string                `json:"citation"`
	DatasetVersion *string                `json:"dataset_version"`
	FoodCount      int64                  `json:"food_count"`
}

type FoodOut struct {
	ID                  int64    `json:"id"`
	Source              string   `json:"source"`
	SourceCode          *string  `json:"source_code"`
	OwnerUserID         *int64   `json:"-"`
	IsPrivate           bool     `json:"is_private"`
	Name                string   `json:"name"`
	Brand               *string  `json:"brand"`
	Barcode             *string  `json:"barcode"`
	ImageURL            *string  `json:"image_url"`
	ServingQuantity     *float64 `json:"serving_quantity"`
	ServingUnit         *string  `json:"serving_unit"`
	ServingSizeText     *string  `json:"serving_size_text"`
	IngredientsText     *string  `json:"ingredients_text"`
	AllergensTags       []string `json:"allergens_tags"`
	DietaryTags         []string `json:"dietary_tags"`
	CategoriesTags      []string `json:"categories_tags"`
	LabelsTags          []string `json:"labels_tags"`
	CountriesTags       []string `json:"countries_tags"`
	NutriscoreGrade     *string  `json:"nutriscore_grade"`
	NovaGroup           *int     `json:"nova_group"`
	ProductQuantity     *float64 `json:"product_quantity"`
	ProductQuantityUnit *string  `json:"product_quantity_unit"`
	BaseQuantity        float64  `json:"base_quantity"`
	BaseUnit            string   `json:"base_unit"`
	DensityGPerML       *float64 `json:"density_g_per_ml"`
	NutrientsPer100
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// --- Diary Models ---

var ValidMealTypes = []string{"breakfast", "lunch", "dinner", "snack"}
var ValidAmountMethods = []string{"measured", "estimated", "unspecified"}

type DiaryEntryCreate struct {
	FoodID         int64    `json:"food_id"`
	Amount         float64  `json:"amount"`
	Unit           string   `json:"unit"`
	MealType       string   `json:"meal_type"`
	AmountMethod   string   `json:"amount_method"`
	CustomQuantity *float64 `json:"custom_quantity"`
	CustomUnitName *string  `json:"custom_unit_name"`
	EatenAt        *string  `json:"eaten_at"`
}

func (d *DiaryEntryCreate) Validate() (*time.Time, error) {
	if d.FoodID <= 0 {
		return nil, errors.New("food_id is required")
	}
	if d.Unit == "" {
		return nil, errors.New("unit is required")
	}
	if !slices.Contains(ValidMealTypes, d.MealType) {
		return nil, fmt.Errorf("invalid meal_type %q", d.MealType)
	}
	if d.AmountMethod == "" {
		d.AmountMethod = "unspecified"
	}
	if !slices.Contains(ValidAmountMethods, d.AmountMethod) {
		return nil, fmt.Errorf("invalid amount_method %q", d.AmountMethod)
	}
	if d.CustomQuantity != nil {
		if math.IsNaN(*d.CustomQuantity) || math.IsInf(*d.CustomQuantity, 0) || *d.CustomQuantity <= 0 {
			return nil, errors.New("custom_quantity must be greater than 0")
		}
	}
	if d.CustomUnitName != nil {
		trimmed := strings.TrimSpace(*d.CustomUnitName)
		if trimmed == "" {
			return nil, errors.New("custom_unit_name must not be blank")
		}
		if len([]rune(trimmed)) > 64 {
			return nil, errors.New("custom_unit_name must be at most 64 characters")
		}
		d.CustomUnitName = &trimmed
	}
	if (d.CustomQuantity == nil) != (d.CustomUnitName == nil) {
		return nil, errors.New("custom_quantity and custom_unit_name must be provided together")
	}
	var eatenAt *time.Time
	if d.EatenAt != nil {
		t, _, err := ParseOffsetTimestamp(*d.EatenAt)
		if err != nil {
			return nil, err
		}
		eatenAt = &t
	}
	return eatenAt, nil
}

type DiaryEntryUpdate struct {
	Date           Optional[string]  `json:"date"`
	Amount         Optional[float64] `json:"amount"`
	Unit           Optional[string]  `json:"unit"`
	MealType       Optional[string]  `json:"meal_type"`
	AmountMethod   Optional[string]  `json:"amount_method"`
	CustomQuantity Optional[float64] `json:"custom_quantity"`
	CustomUnitName Optional[string]  `json:"custom_unit_name"`
	EatenAt        Optional[string]  `json:"eaten_at"`
}

func (u *DiaryEntryUpdate) Validate() (*time.Time, error) {
	if u.Date.Set && u.Date.Valid {
		if err := ValidateISODate(u.Date.Value); err != nil {
			return nil, err
		}
	}
	if u.MealType.Set && u.MealType.Valid {
		if !slices.Contains(ValidMealTypes, u.MealType.Value) {
			return nil, fmt.Errorf("invalid meal_type %q", u.MealType.Value)
		}
	}
	if u.AmountMethod.Set && u.AmountMethod.Valid {
		if !slices.Contains(ValidAmountMethods, u.AmountMethod.Value) {
			return nil, fmt.Errorf("invalid amount_method %q", u.AmountMethod.Value)
		}
	}
	if u.CustomQuantity.Set && u.CustomQuantity.Valid {
		v := u.CustomQuantity.Value
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return nil, errors.New("custom_quantity must be greater than 0")
		}
	}
	if u.CustomUnitName.Set && u.CustomUnitName.Valid {
		trimmed := strings.TrimSpace(u.CustomUnitName.Value)
		if trimmed == "" {
			return nil, errors.New("custom_unit_name must not be blank")
		}
		if len([]rune(trimmed)) > 64 {
			return nil, errors.New("custom_unit_name must be at most 64 characters")
		}
		u.CustomUnitName.Value = trimmed
	}
	if u.CustomQuantity.Set != u.CustomUnitName.Set {
		return nil, errors.New("custom_quantity and custom_unit_name must be updated together")
	}
	if u.CustomQuantity.Set && (u.CustomQuantity.Valid != u.CustomUnitName.Valid) {
		return nil, errors.New("custom_quantity and custom_unit_name must both have values or both be null")
	}
	var eatenAt *time.Time
	if u.EatenAt.Set && u.EatenAt.Valid {
		t, localDate, err := ParseOffsetTimestamp(u.EatenAt.Value)
		if err != nil {
			return nil, err
		}
		if u.Date.Set && u.Date.Valid && u.Date.Value != localDate {
			return nil, errors.New("date must match the local date in eaten_at")
		}
		eatenAt = &t
	}
	return eatenAt, nil
}

type DiaryEntry struct {
	ID             int64          `json:"id"`
	UserID         int64          `json:"user_id"`
	Date           string         `json:"date"`
	MealType       string         `json:"meal_type"`
	FoodID         int64          `json:"food_id"`
	FoodIsPrivate  bool           `json:"food_is_private"`
	FoodSnapshot   map[string]any `json:"food_snapshot"`
	FoodName       string         `json:"food_name"`
	Amount         float64        `json:"amount"`
	Unit           string         `json:"unit"`
	Grams          float64        `json:"grams"`
	AmountMethod   string         `json:"amount_method"`
	CustomQuantity *float64       `json:"custom_quantity"`
	CustomUnitName *string        `json:"custom_unit_name"`
	NutrientsTotal map[string]any `json:"nutrients_total"`
	CreatedAt      string         `json:"created_at"`
	UpdatedAt      string         `json:"updated_at"`
}

// --- Recipe Models ---

type RecipeIngredientInput struct {
	FoodID int64   `json:"food_id"`
	Amount float64 `json:"amount"`
	Unit   string  `json:"unit"`
}

type RecipeIngredient struct {
	FoodID       int64          `json:"food_id"`
	Amount       float64        `json:"amount"`
	Unit         string         `json:"unit"`
	FoodSnapshot map[string]any `json:"food_snapshot"`
	Grams        float64        `json:"grams"`
}

type RecipeCreate struct {
	Name         string                  `json:"name"`
	IsPrivate    bool                    `json:"is_private"`
	Servings     float64                 `json:"servings"`
	TotalWeightG float64                 `json:"total_weight_g"`
	Ingredients  []RecipeIngredientInput `json:"ingredients"`
}

type RecipeUpdate struct {
	Name         Optional[string]                  `json:"name"`
	IsPrivate    Optional[bool]                    `json:"is_private"`
	Servings     Optional[float64]                 `json:"servings"`
	TotalWeightG Optional[float64]                 `json:"total_weight_g"`
	Ingredients  Optional[[]RecipeIngredientInput] `json:"ingredients"`
}

type Recipe struct {
	ID                  int64              `json:"id"`
	UserID              int64              `json:"user_id"`
	IsPrivate           bool               `json:"is_private"`
	Name                string             `json:"name"`
	Servings            float64            `json:"servings"`
	TotalWeightG        float64            `json:"total_weight_g"`
	Ingredients         []RecipeIngredient `json:"ingredients"`
	NutrientsPer100     map[string]any     `json:"nutrients_per_100"`
	NutrientsPerServing map[string]any     `json:"nutrients_per_serving"`
	CreatedAt           string             `json:"created_at"`
	UpdatedAt           string             `json:"updated_at"`
}

// --- Kitchen Models ---

var ValidInventoryStatuses = []string{"have", "use_soon", "maybe", "out", "staple"}
var ValidKitchenLocations = []string{"fridge", "freezer", "pantry", "other"}
var ValidIngredientRoles = []string{"required", "optional", "substitution"}
var ValidEffortLevels = []string{"low", "medium", "high"}
var ValidShoppingSources = []string{"manual", "meal_plan", "inventory", "staple_refresh", "suggestion"}

type InventoryItemCreate struct {
	Name     string  `json:"name"`
	Status   string  `json:"status"`
	Location *string `json:"location"`
	Category *string `json:"category"`
	Notes    *string `json:"notes"`
}

func (c *InventoryItemCreate) NormalizeAndValidate() error {
	if c.Name == "" {
		return errors.New("name is required")
	}
	if c.Status == "" {
		c.Status = "have"
	}
	if !slices.Contains(ValidInventoryStatuses, c.Status) {
		return fmt.Errorf("invalid inventory status %q", c.Status)
	}
	if c.Location != nil && !slices.Contains(ValidKitchenLocations, *c.Location) {
		return fmt.Errorf("invalid location %q", *c.Location)
	}
	return nil
}

type InventoryItem struct {
	ID              int64   `json:"id"`
	UserID          int64   `json:"user_id"`
	CanonicalName   string  `json:"canonical_name"`
	DisplayName     string  `json:"display_name"`
	Status          string  `json:"status"`
	Location        *string `json:"location"`
	Category        *string `json:"category"`
	Notes           *string `json:"notes"`
	LastConfirmedAt string  `json:"last_confirmed_at"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
}

type FavoriteMealIngredientInput struct {
	Name     string  `json:"name"`
	Role     string  `json:"role"`
	Category *string `json:"category"`
}

type FavoriteMealIngredient struct {
	ID            *int64  `json:"id"`
	MealID        *int64  `json:"meal_id"`
	CanonicalName string  `json:"canonical_name"`
	DisplayName   string  `json:"display_name"`
	Role          string  `json:"role"`
	Category      *string `json:"category"`
}

type FavoriteMealCreate struct {
	Name                string                        `json:"name"`
	IsPrivate           bool                          `json:"is_private"`
	Tags                []string                      `json:"tags"`
	PrepTimeMinutes     *int                          `json:"prep_time_minutes"`
	Effort              *string                       `json:"effort"`
	FavoriteScore       int                           `json:"favorite_score"`
	NutritionTemplateID *int64                        `json:"nutrition_template_id"`
	Ingredients         []FavoriteMealIngredientInput `json:"ingredients"`
}

func (c *FavoriteMealCreate) NormalizeAndValidate() error {
	if c.Name == "" {
		return errors.New("name is required")
	}
	if c.Tags == nil {
		c.Tags = []string{}
	}
	if c.Effort != nil && !slices.Contains(ValidEffortLevels, *c.Effort) {
		return fmt.Errorf("invalid effort %q", *c.Effort)
	}
	for i := range c.Ingredients {
		if c.Ingredients[i].Role == "" {
			c.Ingredients[i].Role = "required"
		}
		if !slices.Contains(ValidIngredientRoles, c.Ingredients[i].Role) {
			return fmt.Errorf("invalid ingredient role %q", c.Ingredients[i].Role)
		}
	}
	return nil
}

type FavoriteMealUpdate struct {
	IsPrivate *bool `json:"is_private"`
}

type FavoriteMeal struct {
	ID                  int64                    `json:"id"`
	UserID              int64                    `json:"user_id"`
	IsPrivate           bool                     `json:"is_private"`
	Name                string                   `json:"name"`
	Tags                []string                 `json:"tags"`
	PrepTimeMinutes     *int                     `json:"prep_time_minutes"`
	Effort              *string                  `json:"effort"`
	FavoriteScore       int                      `json:"favorite_score"`
	NutritionTemplateID *int64                   `json:"nutrition_template_id"`
	LastMadeAt          *string                  `json:"last_made_at"`
	TimesMade           int                      `json:"times_made"`
	Ingredients         []FavoriteMealIngredient `json:"ingredients"`
	CreatedAt           string                   `json:"created_at"`
	UpdatedAt           string                   `json:"updated_at"`
}

type MealMatch struct {
	MealID                       int64            `json:"meal_id"`
	MealName                     string           `json:"meal_name"`
	Score                        int              `json:"score"`
	AvailableRequiredIngredients []string         `json:"available_required_ingredients"`
	MissingRequiredIngredients   []string         `json:"missing_required_ingredients"`
	AvailableOptionalIngredients []string         `json:"available_optional_ingredients"`
	UseSoonIngredients           []string         `json:"use_soon_ingredients"`
	MaybeIngredients             []string         `json:"maybe_ingredients"`
	OutIngredients               []string         `json:"out_ingredients"`
	ScoreBreakdown               []map[string]any `json:"score_breakdown"`
}

type ShoppingListItemCreate struct {
	Name          string  `json:"name"`
	Source        string  `json:"source"`
	LinkedMealIDs []int64 `json:"linked_meal_ids"`
	Notes         *string `json:"notes"`
}

func (c *ShoppingListItemCreate) NormalizeAndValidate() error {
	if c.Name == "" {
		return errors.New("name is required")
	}
	if c.Source == "" {
		c.Source = "manual"
	}
	if !slices.Contains(ValidShoppingSources, c.Source) {
		return fmt.Errorf("invalid shopping source %q", c.Source)
	}
	if c.LinkedMealIDs == nil {
		c.LinkedMealIDs = []int64{}
	}
	return nil
}

type ShoppingListItem struct {
	ID            int64   `json:"id"`
	UserID        int64   `json:"user_id"`
	CanonicalName string  `json:"canonical_name"`
	DisplayName   string  `json:"display_name"`
	Checked       bool    `json:"checked"`
	Source        string  `json:"source"`
	LinkedMealIDs []int64 `json:"linked_meal_ids"`
	Notes         *string `json:"notes"`
	CreatedAt     string  `json:"created_at"`
	UpdatedAt     string  `json:"updated_at"`
}

// --- Event & Mood Models ---

var ValidEventMeasurementKinds = []string{"generic", "bristol_stool", "urine_color", "mood"}

var MoodCategories = []string{
	"happy", "amused", "excited", "hopeful", "inspired", "proud",
	"calm", "content", "grateful", "relieved",
	"affectionate", "connected", "compassionate",
	"sad", "disappointed", "grieving", "low", "tired", "lonely", "bored",
	"anxious", "afraid", "insecure",
	"angry", "frustrated", "resentful", "overwhelmed",
	"disgusted", "embarrassed", "ashamed", "guilty",
	"surprised", "awed", "confused",
}

var ValidMoodCaptureModes = []string{"spontaneous", "scheduled", "reconstructed"}
var ValidMoodDimensionSources = []string{"reported", "legacy_inferred"}
var ValidMoodRegulations = []string{
	"situation_selection",
	"situation_change",
	"attention_shift",
	"reappraisal",
	"response_support",
}

type legacyDim struct {
	pleasantness int
	energy       int
}

var legacyMoodDimensions = map[string]legacyDim{
	"happy":       {2, 1},
	"excited":     {2, 2},
	"hopeful":     {2, 1},
	"proud":       {2, 1},
	"calm":        {2, -1},
	"content":     {2, -1},
	"grateful":    {2, -1},
	"relieved":    {2, -1},
	"sad":         {-2, -1},
	"low":         {-2, -2},
	"tired":       {-1, -2},
	"lonely":      {-2, -1},
	"bored":       {-1, -2},
	"anxious":     {-2, 2},
	"angry":       {-2, 2},
	"overwhelmed": {-2, 2},
	"disgusted":   {-2, 1},
	"surprised":   {0, 2},
	"confused":    {-1, -1},
}

type MoodLabel struct {
	Category  string `json:"category"`
	Intensity int    `json:"intensity"`
}

type MoodState struct {
	Version          int         `json:"version"`
	Pleasantness     int         `json:"pleasantness"`
	Energy           int         `json:"energy"`
	CaptureMode      string      `json:"capture_mode"`
	DimensionSource  string      `json:"dimension_source"`
	Labels           []MoodLabel `json:"labels"`
	Stress           *int        `json:"stress"`
	Motivation       *int        `json:"motivation"`
	FunctionalImpact *int        `json:"functional_impact"`
	ContextTags      []string    `json:"context_tags"`
	BodyCues         []string    `json:"body_cues"`
	Regulation       []string    `json:"regulation"`
	DurationMinutes  *int        `json:"duration_minutes"`
}

// UnmarshalJSON supports both v2 MoodState and legacy v1 {"primary": ..., "secondary": ..., "intensity": ...}.
func (m *MoodState) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if primaryRaw, hasPrimary := raw["primary"]; hasPrimary {
		var primary string
		if err := json.Unmarshal(primaryRaw, &primary); err == nil {
			if dim, ok := legacyMoodDimensions[primary]; ok {
				intensity := 2
				if intRaw, hasInt := raw["intensity"]; hasInt {
					if err := json.Unmarshal(intRaw, &intensity); err != nil {
						return errors.New("invalid legacy mood intensity")
					}
				}
				labels := []MoodLabel{{Category: primary, Intensity: intensity}}
				if secRaw, hasSec := raw["secondary"]; hasSec && !bytes.Equal(bytes.TrimSpace(secRaw), []byte("null")) {
					var sec string
					if err := json.Unmarshal(secRaw, &sec); err != nil {
						return errors.New("invalid legacy mood secondary")
					}
					labels = append(labels, MoodLabel{Category: sec, Intensity: intensity})
				}
				*m = MoodState{
					Version:         2,
					Pleasantness:    dim.pleasantness,
					Energy:          dim.energy,
					CaptureMode:     "spontaneous",
					DimensionSource: "legacy_inferred",
					Labels:          labels,
					ContextTags:     []string{},
					BodyCues:        []string{},
					Regulation:      []string{},
				}
				return m.Validate()
			}
		}
	}

	// Required v2 fields check
	if _, ok := raw["pleasantness"]; !ok {
		return errors.New("pleasantness is required")
	}
	if _, ok := raw["energy"]; !ok {
		return errors.New("energy is required")
	}

	type rawMoodLabel struct {
		Category  string `json:"category"`
		Intensity *int   `json:"intensity"`
	}
	type moodAlias struct {
		Version          *int           `json:"version"`
		Pleasantness     int            `json:"pleasantness"`
		Energy           int            `json:"energy"`
		CaptureMode      string         `json:"capture_mode"`
		DimensionSource  string         `json:"dimension_source"`
		Labels           []rawMoodLabel `json:"labels"`
		Stress           *int           `json:"stress"`
		Motivation       *int           `json:"motivation"`
		FunctionalImpact *int           `json:"functional_impact"`
		ContextTags      []string       `json:"context_tags"`
		BodyCues         []string       `json:"body_cues"`
		Regulation       []string       `json:"regulation"`
		DurationMinutes  *int           `json:"duration_minutes"`
	}

	var a moodAlias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	ver := 2
	if a.Version != nil {
		ver = *a.Version
	}
	if a.CaptureMode == "" {
		a.CaptureMode = "spontaneous"
	}
	if a.DimensionSource == "" {
		a.DimensionSource = "reported"
	}
	labels := make([]MoodLabel, len(a.Labels))
	for i, l := range a.Labels {
		intensity := 2
		if l.Intensity != nil {
			intensity = *l.Intensity
		}
		labels[i] = MoodLabel{Category: l.Category, Intensity: intensity}
	}
	if a.ContextTags == nil {
		a.ContextTags = []string{}
	}
	if a.BodyCues == nil {
		a.BodyCues = []string{}
	}
	if a.Regulation == nil {
		a.Regulation = []string{}
	}
	*m = MoodState{
		Version:          ver,
		Pleasantness:     a.Pleasantness,
		Energy:           a.Energy,
		CaptureMode:      a.CaptureMode,
		DimensionSource:  a.DimensionSource,
		Labels:           labels,
		Stress:           a.Stress,
		Motivation:       a.Motivation,
		FunctionalImpact: a.FunctionalImpact,
		ContextTags:      a.ContextTags,
		BodyCues:         a.BodyCues,
		Regulation:       a.Regulation,
		DurationMinutes:  a.DurationMinutes,
	}
	return m.Validate()
}

func (m *MoodState) Validate() error {
	if m.Version != 2 {
		return errors.New("mood version must be 2")
	}
	if m.Pleasantness < -3 || m.Pleasantness > 3 {
		return errors.New("pleasantness must be between -3 and 3")
	}
	if m.Energy < -2 || m.Energy > 2 {
		return errors.New("energy must be between -2 and 2")
	}
	if !slices.Contains(ValidMoodCaptureModes, m.CaptureMode) {
		return fmt.Errorf("invalid capture_mode %q", m.CaptureMode)
	}
	if !slices.Contains(ValidMoodDimensionSources, m.DimensionSource) {
		return fmt.Errorf("invalid dimension_source %q", m.DimensionSource)
	}
	if len(m.Labels) > 6 {
		return errors.New("labels must have at most 6 items")
	}
	seenCats := make(map[string]struct{}, len(m.Labels))
	for _, l := range m.Labels {
		if !slices.Contains(MoodCategories, l.Category) {
			return fmt.Errorf("invalid mood category %q", l.Category)
		}
		if l.Intensity < 1 || l.Intensity > 3 {
			return errors.New("mood label intensity must be 1, 2, or 3")
		}
		if _, dup := seenCats[l.Category]; dup {
			return errors.New("mood labels must be unique")
		}
		seenCats[l.Category] = struct{}{}
	}
	if m.Stress != nil && (*m.Stress < 0 || *m.Stress > 4) {
		return errors.New("stress must be between 0 and 4")
	}
	if m.Motivation != nil && (*m.Motivation < -2 || *m.Motivation > 2) {
		return errors.New("motivation must be between -2 and 2")
	}
	if m.FunctionalImpact != nil && (*m.FunctionalImpact < 0 || *m.FunctionalImpact > 3) {
		return errors.New("functional_impact must be between 0 and 3")
	}
	if err := normalizeUniqueTags(&m.ContextTags, "context_tags", 8, 40); err != nil {
		return err
	}
	if err := normalizeUniqueTags(&m.BodyCues, "body_cues", 8, 40); err != nil {
		return err
	}
	if len(m.Regulation) > 5 {
		return errors.New("regulation must have at most 5 items")
	}
	seenReg := make(map[string]struct{}, len(m.Regulation))
	for _, r := range m.Regulation {
		if !slices.Contains(ValidMoodRegulations, r) {
			return fmt.Errorf("invalid regulation strategy %q", r)
		}
		if _, dup := seenReg[r]; dup {
			return errors.New("regulation strategies must be unique")
		}
		seenReg[r] = struct{}{}
	}
	if m.DurationMinutes != nil && (*m.DurationMinutes < 1 || *m.DurationMinutes > 1440) {
		return errors.New("duration_minutes must be between 1 and 1440")
	}
	return nil
}

func normalizeUniqueTags(items *[]string, field string, maxItems, maxLen int) error {
	if *items == nil {
		*items = []string{}
		return nil
	}
	if len(*items) > maxItems {
		return fmt.Errorf("%s must have at most %d items", field, maxItems)
	}
	seen := make(map[string]struct{}, len(*items))
	normalized := make([]string, len(*items))
	for i, raw := range *items {
		if len([]rune(raw)) > maxLen {
			return fmt.Errorf("%s entries must be at most %d characters", field, maxLen)
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return fmt.Errorf("%s must not contain blank values", field)
		}
		key := strings.ToLower(trimmed)
		if _, dup := seen[key]; dup {
			return fmt.Errorf("%s must contain unique values", field)
		}
		seen[key] = struct{}{}
		normalized[i] = trimmed
	}
	*items = normalized
	return nil
}

type EventTypeCreate struct {
	Name            string  `json:"name"`
	Unit            *string `json:"unit"`
	Notes           *string `json:"notes"`
	IsPrivate       bool    `json:"is_private"`
	MeasurementKind string  `json:"measurement_kind"`
}

func (c *EventTypeCreate) NormalizeAndValidate() error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return errors.New("name must not be blank")
	}
	if len([]rune(c.Name)) > 200 {
		return errors.New("name must be at most 200 characters")
	}
	if c.Unit != nil {
		trimmed := strings.TrimSpace(*c.Unit)
		if trimmed == "" {
			return errors.New("unit must not be blank")
		}
		if len([]rune(trimmed)) > 50 {
			return errors.New("unit must be at most 50 characters")
		}
		c.Unit = &trimmed
	}
	if c.MeasurementKind == "" {
		c.MeasurementKind = "generic"
	}
	if !slices.Contains(ValidEventMeasurementKinds, c.MeasurementKind) {
		return fmt.Errorf("invalid measurement_kind %q", c.MeasurementKind)
	}
	return nil
}

type EventTypeUpdate struct {
	Name            Optional[string] `json:"name"`
	Unit            Optional[string] `json:"unit"`
	Notes           Optional[string] `json:"notes"`
	IsPrivate       Optional[bool]   `json:"is_private"`
	MeasurementKind Optional[string] `json:"measurement_kind"`
}

func (u *EventTypeUpdate) Validate() error {
	if u.Name.Set && u.Name.Valid {
		trimmed := strings.TrimSpace(u.Name.Value)
		if trimmed == "" {
			return errors.New("name must not be blank")
		}
		if len([]rune(trimmed)) > 200 {
			return errors.New("name must be at most 200 characters")
		}
		u.Name.Value = trimmed
	}
	if u.Unit.Set && u.Unit.Valid && len([]rune(u.Unit.Value)) > 50 {
		return errors.New("unit must be at most 50 characters")
	}
	if u.MeasurementKind.Set && u.MeasurementKind.Valid {
		if !slices.Contains(ValidEventMeasurementKinds, u.MeasurementKind.Value) {
			return fmt.Errorf("invalid measurement_kind %q", u.MeasurementKind.Value)
		}
	}
	return nil
}

type EventType struct {
	ID              int64   `json:"id"`
	UserID          int64   `json:"user_id"`
	Name            string  `json:"name"`
	Unit            *string `json:"unit"`
	Notes           *string `json:"notes"`
	IsPrivate       bool    `json:"is_private"`
	MeasurementKind string  `json:"measurement_kind"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
}

type EventCreate struct {
	EventTypeID int64               `json:"event_type_id"`
	Date        string              `json:"date"`
	At          *string             `json:"at"`
	Value       *float64            `json:"value"`
	Unit        Optional[string]    `json:"unit"`
	Notes       *string             `json:"notes"`
	Mood        Optional[MoodState] `json:"mood"`
}

func (c *EventCreate) NormalizeAndValidate() error {
	if c.EventTypeID <= 0 {
		return errors.New("event_type_id is required")
	}
	if err := ValidateISODate(c.Date); err != nil {
		return err
	}
	if c.At != nil {
		norm, err := ValidateTimeOfDay(*c.At)
		if err != nil {
			return err
		}
		c.At = &norm
	}
	if c.Unit.Set && c.Unit.Valid && len([]rune(c.Unit.Value)) > 50 {
		return errors.New("unit must be at most 50 characters")
	}
	if c.Mood.Set && c.Mood.Valid {
		if err := c.Mood.Value.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type EventUpdate struct {
	Date  Optional[string]    `json:"date"`
	At    Optional[string]    `json:"at"`
	Value Optional[float64]   `json:"value"`
	Unit  Optional[string]    `json:"unit"`
	Notes Optional[string]    `json:"notes"`
	Mood  Optional[MoodState] `json:"mood"`
}

func (u *EventUpdate) Validate() error {
	if u.Date.Set && u.Date.Valid {
		if err := ValidateISODate(u.Date.Value); err != nil {
			return err
		}
	}
	if u.At.Set && u.At.Valid {
		norm, err := ValidateTimeOfDay(u.At.Value)
		if err != nil {
			return err
		}
		u.At.Value = norm
	}
	if u.Unit.Set && u.Unit.Valid && len([]rune(u.Unit.Value)) > 50 {
		return errors.New("unit must be at most 50 characters")
	}
	if u.Mood.Set && u.Mood.Valid {
		if err := u.Mood.Value.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type Event struct {
	ID                       int64      `json:"id"`
	UserID                   int64      `json:"user_id"`
	EventTypeID              int64      `json:"event_type_id"`
	EventTypeName            string     `json:"event_type_name"`
	EventTypeIsPrivate       bool       `json:"event_type_is_private"`
	EventTypeMeasurementKind string     `json:"event_type_measurement_kind"`
	Date                     string     `json:"date"`
	At                       *string    `json:"at"`
	Value                    *float64   `json:"value"`
	Unit                     *string    `json:"unit"`
	Notes                    *string    `json:"notes"`
	Mood                     *MoodState `json:"mood"`
	CreatedAt                string     `json:"created_at"`
	UpdatedAt                string     `json:"updated_at"`
}

type EventSummaryRow struct {
	EventTypeID        int64    `json:"event_type_id"`
	EventTypeName      string   `json:"event_type_name"`
	EventTypeIsPrivate bool     `json:"event_type_is_private"`
	Unit               *string  `json:"unit"`
	Count              int64    `json:"count"`
	UnmeasuredCount    int64    `json:"unmeasured_count"`
	TotalValue         *float64 `json:"total_value"`
}

// --- Journal Models ---

type JournalEntryCreate struct {
	Date         string   `json:"date"`
	Body         string   `json:"body"`
	Tags         []string `json:"tags"`
	MoodScore    *int     `json:"mood_score"`
	StressScore  *int     `json:"stress_score"`
	SleepQuality *int     `json:"sleep_quality"`
}

func (c *JournalEntryCreate) NormalizeAndValidate() error {
	if c.Date == "" {
		return errors.New("date is required")
	}
	if c.Body == "" {
		return errors.New("body is required")
	}
	if c.Tags == nil {
		c.Tags = []string{}
	}
	if err := validateScore1To10(c.MoodScore, "mood_score"); err != nil {
		return err
	}
	if err := validateScore1To10(c.StressScore, "stress_score"); err != nil {
		return err
	}
	return validateScore1To10(c.SleepQuality, "sleep_quality")
}

type JournalEntryUpdate struct {
	Body         Optional[string]   `json:"body"`
	Tags         Optional[[]string] `json:"tags"`
	MoodScore    Optional[int]      `json:"mood_score"`
	StressScore  Optional[int]      `json:"stress_score"`
	SleepQuality Optional[int]      `json:"sleep_quality"`
}

func (u *JournalEntryUpdate) Validate() error {
	if u.MoodScore.Set && u.MoodScore.Valid {
		if err := validateScore1To10(&u.MoodScore.Value, "mood_score"); err != nil {
			return err
		}
	}
	if u.StressScore.Set && u.StressScore.Valid {
		if err := validateScore1To10(&u.StressScore.Value, "stress_score"); err != nil {
			return err
		}
	}
	if u.SleepQuality.Set && u.SleepQuality.Valid {
		if err := validateScore1To10(&u.SleepQuality.Value, "sleep_quality"); err != nil {
			return err
		}
	}
	return nil
}

func validateScore1To10(v *int, field string) error {
	if v != nil && (*v < 1 || *v > 10) {
		return fmt.Errorf("%s must be between 1 and 10", field)
	}
	return nil
}

type JournalEntry struct {
	ID           int64    `json:"id"`
	UserID       int64    `json:"user_id"`
	Date         string   `json:"date"`
	Body         string   `json:"body"`
	Tags         []string `json:"tags"`
	MoodScore    *int     `json:"mood_score"`
	StressScore  *int     `json:"stress_score"`
	SleepQuality *int     `json:"sleep_quality"`
	CreatedAt    string   `json:"created_at"`
	UpdatedAt    string   `json:"updated_at"`
}

// --- Weight Models ---

type WeightEntryCreate struct {
	Date     string  `json:"date"`
	WeightKg float64 `json:"weight_kg"`
	Notes    *string `json:"notes"`
}

type WeightEntryUpdate struct {
	WeightKg Optional[float64] `json:"weight_kg"`
	Notes    Optional[string]  `json:"notes"`
}

type WeightEntry struct {
	ID        int64   `json:"id"`
	UserID    int64   `json:"user_id"`
	Date      string  `json:"date"`
	WeightKg  float64 `json:"weight_kg"`
	Notes     *string `json:"notes"`
	CreatedAt string  `json:"created_at"`
	UpdatedAt string  `json:"updated_at"`
}

// --- Activity Models ---

type StepImportRequest struct {
	Source          string `json:"source"`
	ObservedAt      string `json:"observed_at"`
	PeriodStart     string `json:"period_start"`
	PeriodEnd       string `json:"period_end"`
	StepsTotalToday int    `json:"steps_total_today"`
	Timezone        string `json:"timezone"`
}

type DailyActivity struct {
	ID             int64  `json:"id"`
	UserID         int64  `json:"user_id"`
	Date           string `json:"date"`
	Source         string `json:"source"`
	Steps          int    `json:"steps"`
	LastObservedAt string `json:"last_observed_at"`
	AnomalyFlag    bool   `json:"anomaly_flag"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

type ActivitySummary struct {
	Steps          int    `json:"steps"`
	Source         string `json:"source"`
	LastObservedAt string `json:"last_observed_at"`
	AnomalyFlag    bool   `json:"anomaly_flag"`
}

// --- Stats Models ---

type DailyStats struct {
	Date       string                     `json:"date"`
	Total      NutrientsPer100            `json:"total"`
	Activity   *ActivitySummary           `json:"activity"`
	Meals      map[string]NutrientsPer100 `json:"meals"`
	EntryCount int                        `json:"entry_count"`
}

type RangeDailyStats struct {
	Date       string          `json:"date"`
	Total      NutrientsPer100 `json:"total"`
	EntryCount int             `json:"entry_count"`
}

// --- User Models ---

type UserCreate struct {
	Name string `json:"name"`
}

func (c *UserCreate) Validate() error {
	if len(c.Name) < 1 || len([]rune(c.Name)) > 100 {
		return errors.New("name must be between 1 and 100 characters")
	}
	return nil
}

type User struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type UserWithToken struct {
	User
	Token string `json:"token"`
}

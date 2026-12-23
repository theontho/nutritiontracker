package provider

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/theontho/nutritiontracker/internal/model"
)

const (
	// FridaSource is the registered food source code for the Danish Frida database.
	FridaSource = "frida"

	fridaDataSheet      = "Data_Normalised"
	fridaParameterSheet = "Parameter"
	fridaFoodSheet      = "Food"
)

// FridaFieldParameters maps canonical nutrient column names to Frida ParameterIDs, best first.
var FridaFieldParameters = map[string][]string{
	"calories_kcal":         {"356"},
	"protein_g":             {"218"},
	"fat_g":                 {"141"},
	"carbs_g":               {"172", "170"},
	"sugar_g":               {"245"},
	"added_sugar_g":         {"417"},
	"fiber_g":               {"168"},
	"saturated_fat_g":       {"248"},
	"monounsaturated_fat_g": {"247"},
	"polyunsaturated_fat_g": {"251"},
	"trans_fat_g":           {"261"},
	"cholesterol_mg":        {"115"},
	"caffeine_mg":           {"121"},
	"choline_mg":            {"116"},
	"sodium_mg":             {"201"},
	"potassium_mg":          {"165"},
	"calcium_mg":            {"108"},
	"magnesium_mg":          {"184"},
	"phosphorus_mg":         {"214"},
	"iron_mg":               {"162"},
	"copper_mg":             {"166"},
	"zinc_mg":               {"274"},
	"manganese_mg":          {"187"},
	"selenium_ug":           {"230"},
	"iodine_ug":             {"163"},
	"chromium_ug":           {"117"},
	"vitamin_a_ug":          {"12"},
	"vitamin_d_ug":          {"126"},
	"vitamin_e_mg":          {"135"},
	"vitamin_k_ug":          {"442", "164"},
	"thiamin_mg":            {"37", "36"},
	"riboflavin_mg":         {"39"},
	"niacin_mg":             {"294"},
	"vitamin_b6_mg":         {"40"},
	"vitamin_b12_ug":        {"38"},
	"folate_ug":             {"143"},
	"pantothenic_acid_mg":   {"210"},
	"biotin_ug":             {"42"},
	"vitamin_c_mg":          {"47"},
}

var fridaEquivalenceUnits = map[string]string{
	"alfa-te": "mg",
	"ne":      "mg",
	"re":      "ug",
}

var fridaUnitTokens = []string{"kcal", "kj", "mg", "ug", "g"}

// ParseFridaValue converts one Frida ResVal string into *float64, or nil when absent/NULL.
func ParseFridaValue(raw string) *float64 {
	text := strings.TrimSpace(raw)
	if text == "" || strings.EqualFold(text, "NULL") {
		return nil
	}
	return ParseStrictFloat(text)
}

// NormalizeFridaUnit reduces a Frida published unit string to its bare unit.
func NormalizeFridaUnit(unit string) string {
	text := NormalizeUnitString(unit)
	if text == "" {
		return ""
	}
	if eq, ok := fridaEquivalenceUnits[text]; ok {
		return eq
	}
	for _, token := range fridaUnitTokens {
		if strings.Contains(text, token+"/100") {
			return token
		}
	}
	return text
}

func fridaFieldUnit(field string) string {
	idx := strings.LastIndex(field, "_")
	if idx < 0 {
		return ""
	}
	return field[idx+1:]
}

// RequireFridaPublishedUnit fails if an imported Frida parameter has no unit in the Parameter sheet.
func RequireFridaPublishedUnit(parameterID string, unitsByID map[string]string) error {
	if _, ok := unitsByID[parameterID]; !ok {
		return fmt.Errorf(
			"frida parameter %s has no unit in the '%s' sheet; refusing to import a value whose unit cannot be verified",
			parameterID, fridaParameterSheet,
		)
	}
	return nil
}

// CheckFridaParameterUnits verifies that all mapped Frida parameters use expected units.
func CheckFridaParameterUnits(unitsByID map[string]string) error {
	for field, paramIDs := range FridaFieldParameters {
		expected := fridaFieldUnit(field)
		for _, pid := range paramIDs {
			published, ok := unitsByID[pid]
			if !ok {
				continue
			}
			actual := NormalizeFridaUnit(published)
			if actual != expected {
				if actual == "" {
					actual = "unknown"
				}
				return fmt.Errorf(
					"frida parameter %s for %s is reported in %q (%s), expected %q",
					pid, field, published, actual, expected,
				)
			}
		}
	}
	return nil
}

// NormalizeFridaFood builds a model.FoodCreate from one food's Frida parameter measurements.
func NormalizeFridaFood(measurements map[string]*float64, foodID, name, group string) model.FoodCreate {
	var nutrients model.NutrientsPer100
	for field, paramIDs := range FridaFieldParameters {
		for _, pid := range paramIDs {
			if val, ok := measurements[pid]; ok && val != nil {
				nutrients.Set(field, val)
				break
			}
		}
	}

	var tags []string
	if group != "" {
		tags = []string{"frida:" + group}
	} else {
		tags = []string{}
	}

	return model.FoodCreate{
		Source:         FridaSource,
		SourceCode:     StrPtr(foodID),
		Name:           name,
		BaseQuantity:   FloatPtr(100),
		BaseUnit:       "g",
		CategoriesTags: tags,
		Nutrients:      nutrients,
	}
}

func readExcelSheetMaps(wb *excelize.File, sheetName string) ([]map[string]string, error) {
	sheetList := wb.GetSheetList()
	if !slices.Contains(sheetList, sheetName) {
		return nil, fmt.Errorf("frida workbook is missing the '%s' sheet; found %v", sheetName, sheetList)
	}
	rows, err := wb.GetRows(sheetName)
	if err != nil {
		return nil, fmt.Errorf("read Frida sheet %q: %w", sheetName, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	header := make([]string, len(rows[0]))
	for i, c := range rows[0] {
		header[i] = strings.TrimSpace(c)
	}
	out := make([]map[string]string, 0, len(rows)-1)
	for _, row := range rows[1:] {
		m := make(map[string]string, len(header))
		for i, col := range header {
			if col == "" {
				continue
			}
			if i < len(row) {
				m[col] = row[i]
			} else {
				m[col] = ""
			}
		}
		out = append(out, m)
	}
	return out, nil
}

// ReadFridaWorkbook reads and normalizes all foods from a Frida .xlsx workbook.
func ReadFridaWorkbook(path string) ([]model.FoodCreate, error) {
	wb, err := excelize.OpenFile(path)
	if err != nil {
		return nil, fmt.Errorf("open Frida workbook %s: %w", path, err)
	}
	defer func() { _ = wb.Close() }()

	paramRows, err := readExcelSheetMaps(wb, fridaParameterSheet)
	if err != nil {
		return nil, err
	}
	unitsByID := make(map[string]string, len(paramRows))
	for _, row := range paramRows {
		pid := strings.TrimSpace(row["ParameterID"])
		if pid != "" {
			unitsByID[pid] = row["Unit"]
		}
	}
	if err := CheckFridaParameterUnits(unitsByID); err != nil {
		return nil, err
	}

	foodRows, err := readExcelSheetMaps(wb, fridaFoodSheet)
	if err != nil {
		return nil, err
	}
	groupsByFood := make(map[string]string, len(foodRows))
	for _, row := range foodRows {
		fid := strings.TrimSpace(row["FoodID"])
		if fid != "" {
			groupsByFood[fid] = strings.TrimSpace(row["FoodGroupID"])
		}
	}

	dataRows, err := readExcelSheetMaps(wb, fridaDataSheet)
	if err != nil {
		return nil, err
	}

	wanted := make(map[string]bool)
	for _, ids := range FridaFieldParameters {
		for _, id := range ids {
			wanted[id] = true
		}
	}

	names := make(map[string]string)
	var order []string
	measurements := make(map[string]map[string]*float64)

	for _, row := range dataRows {
		foodID := strings.TrimSpace(row["FoodID"])
		if foodID == "" {
			continue
		}
		if _, seen := names[foodID]; !seen {
			name := strings.TrimSpace(row["FoodName"])
			if name == "" {
				continue
			}
			names[foodID] = name
			order = append(order, foodID)
		}
		paramID := strings.TrimSpace(row["ParameterID"])
		if !wanted[paramID] {
			continue
		}
		if err := RequireFridaPublishedUnit(paramID, unitsByID); err != nil {
			return nil, err
		}
		val := ParseFridaValue(row["ResVal"])
		if val == nil {
			continue
		}
		if measurements[foodID] == nil {
			measurements[foodID] = make(map[string]*float64)
		}
		measurements[foodID][paramID] = val
	}

	foods := make([]model.FoodCreate, 0, len(order))
	for _, foodID := range order {
		foods = append(foods, NormalizeFridaFood(
			measurements[foodID],
			foodID,
			names[foodID],
			groupsByFood[foodID],
		))
	}
	return foods, nil
}

// ImportFrida imports a Danish Frida .xlsx workbook into conn.
func ImportFrida(ctx context.Context, conn *sql.DB, filePath string, opts ImportOptions) (ImportStats, error) {
	var stats ImportStats
	foods, err := ReadFridaWorkbook(filePath)
	if err != nil {
		return stats, err
	}

	if opts.BatchSize <= 0 {
		opts.BatchSize = 500
	}
	upserter, err := NewFoodUpserter(ctx, conn, opts)
	if err != nil {
		return stats, err
	}
	committed := false
	defer func() {
		if !committed {
			upserter.Abort(ctx)
		}
	}()

	for i := range foods {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		_, updated, err := upserter.Upsert(ctx, &foods[i])
		if err != nil {
			return stats, err
		}
		stats.recordWrite(foods[i].Source, updated)
		if opts.Progress != nil && stats.TotalWritten()%opts.BatchSize == 0 {
			opts.Progress(stats)
		}
	}

	if err := upserter.Close(ctx); err != nil {
		return stats, err
	}
	committed = true
	return stats, nil
}

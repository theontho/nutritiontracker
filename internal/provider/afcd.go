package provider

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/theontho/nutritiontracker/internal/model"
)

const (
	// AFCDSource is the registered food source code for Australian AFCD.
	AFCDSource = "afcd"

	// AFCDNutrientSheet is the per-100g sheet in the AFCD Release 3 workbook.
	AFCDNutrientSheet = "All solids & liquids per 100 g"

	afcdHeaderRow            = 3 // 1-indexed
	afcdFirstDataRow         = 4 // 1-indexed
	afcdFoodKeyHeader        = "Public Food Key"
	afcdNameHeader           = "Food Name"
	afcdClassificationHeader = "Classification"

	// AFCDEnergyHeader is the kJ energy column heading in AFCD.
	AFCDEnergyHeader = "Energy with dietary fibre, equated (kJ)"

	// AFCDTransFatHeader is the milligram trans fat column heading in AFCD.
	AFCDTransFatHeader = "Total trans fatty acids, imputed (mg)"
)

// AFCDFieldHeaders maps canonical nutrient column names to normalized AFCD
// column headings, best first.
var AFCDFieldHeaders = map[string][]string{
	"protein_g":             {"Protein (g)"},
	"fat_g":                 {"Fat, total (g)"},
	"carbs_g":               {"Available carbohydrate, without sugar alcohols (g)", "Available carbohydrate, with sugar alcohols (g)"},
	"sugar_g":               {"Total sugars (g)"},
	"added_sugar_g":         {"Added sugars (g)"},
	"fiber_g":               {"Total dietary fibre (g)"},
	"saturated_fat_g":       {"Total saturated fatty acids, equated (g)"},
	"monounsaturated_fat_g": {"Total monounsaturated fatty acids, equated (g)"},
	"polyunsaturated_fat_g": {"Total polyunsaturated fatty acids, equated (g)"},
	"cholesterol_mg":        {"Cholesterol (mg)"},
	"caffeine_mg":           {"Caffeine (mg)"},
	"sodium_mg":             {"Sodium (Na) (mg)"},
	"potassium_mg":          {"Potassium (K) (mg)"},
	"calcium_mg":            {"Calcium (Ca) (mg)"},
	"magnesium_mg":          {"Magnesium (Mg) (mg)"},
	"phosphorus_mg":         {"Phosphorus (P) (mg)"},
	"iron_mg":               {"Iron (Fe) (mg)"},
	"copper_mg":             {"Copper (Cu) (mg)"},
	"zinc_mg":               {"Zinc (Zn) (mg)"},
	"manganese_mg":          {"Manganese (Mn) (mg)"},
	"selenium_ug":           {"Selenium (Se) (ug)"},
	"iodine_ug":             {"Iodine (I) (ug)"},
	"chromium_ug":           {"Chromium (Cr) (ug)"},
	"vitamin_a_ug":          {"Vitamin A retinol equivalents (ug)"},
	"retinol_ug":            {"Retinol (ug)"},
	"beta_carotene_ug":      {"Beta-carotene (ug)"},
	"alpha_carotene_ug":     {"Alpha-carotene (ug)"},
	"beta_cryptoxanthin_ug": {"Beta-cryptoxanthin (ug)"},
	"lycopene_ug":           {"Lycopene (ug)"},
	"lutein_zeaxanthin_ug":  {"Lutein and zeaxanthin (ug)"},
	"vitamin_d_ug":          {"Vitamin D3 equivalents (ug)"},
	"vitamin_d2_ug":         {"Vitamin D2 (ug)"},
	"vitamin_d3_ug":         {"Vitamin D3 (ug)"},
	"vitamin_e_mg":          {"Vitamin E (mg)"},
	"thiamin_mg":            {"Thiamin (B1) (mg)"},
	"riboflavin_mg":         {"Riboflavin (B2) (mg)"},
	"niacin_mg":             {"Niacin (B3) (mg)"},
	"vitamin_b6_mg":         {"Pyridoxine (B6) (mg)"},
	"vitamin_b12_ug":        {"Cobalamin (B12) (ug)"},
	"folate_ug":             {"Dietary folate equivalents (ug)", "Total folates (ug)"},
	"folic_acid_ug":         {"Folic acid (ug)"},
	"pantothenic_acid_mg":   {"Pantothenic acid (B5) (mg)"},
	"biotin_ug":             {"Biotin (B7) (ug)"},
	"vitamin_c_mg":          {"Vitamin C (mg)"},
}

// afcdOptionalSubformFields are supplementary vitamin sub-form columns present
// in full AFCD Release 3 workbooks but absent in minimal test layouts.
// They are imported whenever present without rejecting workbooks that omit them.
var afcdOptionalSubformFields = map[string]bool{
	"retinol_ug":            true,
	"beta_carotene_ug":      true,
	"alpha_carotene_ug":     true,
	"beta_cryptoxanthin_ug": true,
	"lycopene_ug":           true,
	"lutein_zeaxanthin_ug":  true,
	"vitamin_d2_ug":         true,
	"vitamin_d3_ug":         true,
}

// NormalizeAFCDHeader collapses irregular whitespace and normalizes micro signs
// so AFCD workbook headings compare equal.
func NormalizeAFCDHeader(text string) string {
	s := strings.ReplaceAll(text, "\u00b5", "u")
	s = strings.ReplaceAll(s, "\u03bc", "u")
	return strings.Join(strings.Fields(s), " ")
}

// ParseAFCDValue converts one AFCD cell string into *float64, or nil when unmeasured.
func ParseAFCDValue(raw string) *float64 {
	return ParseStrictFloat(raw)
}

// NormalizeAFCDFood builds a model.FoodCreate from one food's normalized heading -> value map.
func NormalizeAFCDFood(values map[string]string, foodKey, name, classification string) model.FoodCreate {
	var nutrients model.NutrientsPer100
	for field, headers := range AFCDFieldHeaders {
		for _, h := range headers {
			raw, ok := values[h]
			if !ok {
				continue
			}
			if val := ParseAFCDValue(raw); val != nil {
				nutrients.Set(field, val)
				break
			}
		}
	}

	if kj := ParseAFCDValue(values[AFCDEnergyHeader]); kj != nil {
		nutrients.SetFloat("calories_kcal", KJToKcal(*kj))
	}

	if transMg := ParseAFCDValue(values[AFCDTransFatHeader]); transMg != nil {
		nutrients.SetFloat("trans_fat_g", *transMg/1000.0)
	}

	var tags []string
	if classification != "" {
		tags = []string{"afcd:" + classification}
	} else {
		tags = []string{}
	}

	return model.FoodCreate{
		Source:         AFCDSource,
		SourceCode:     StrPtr(foodKey),
		Name:           name,
		BaseQuantity:   FloatPtr(100),
		BaseUnit:       "g",
		CategoriesTags: tags,
		Nutrients:      nutrients,
	}
}

func afcdExpectedHeaders() []string {
	set := map[string]struct{}{
		afcdFoodKeyHeader:  {},
		afcdNameHeader:     {},
		AFCDEnergyHeader:   {},
		AFCDTransFatHeader: {},
	}
	for field, headers := range AFCDFieldHeaders {
		if afcdOptionalSubformFields[field] || len(headers) == 0 {
			continue
		}
		set[headers[0]] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for h := range set {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

func afcdHeaderColumns(headerRow []string) (map[string]int, error) {
	columns := make(map[string]int, len(headerRow))
	for idx, cell := range headerRow {
		heading := NormalizeAFCDHeader(cell)
		if heading != "" {
			if _, exists := columns[heading]; !exists {
				columns[heading] = idx
			}
		}
	}

	var missing []string
	for _, expected := range afcdExpectedHeaders() {
		if _, ok := columns[expected]; !ok {
			missing = append(missing, expected)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf(
			"AFCD sheet is missing expected columns: %v. The release layout may have changed",
			missing,
		)
	}
	return columns, nil
}

// ReadAFCDWorkbook reads and normalizes all foods from an AFCD .xlsx workbook.
func ReadAFCDWorkbook(path string) ([]model.FoodCreate, error) {
	wb, err := excelize.OpenFile(path)
	if err != nil {
		return nil, fmt.Errorf("open AFCD workbook %s: %w", path, err)
	}
	defer func() { _ = wb.Close() }()

	sheetList := wb.GetSheetList()
	if !slices.Contains(sheetList, AFCDNutrientSheet) {
		return nil, fmt.Errorf(
			"AFCD workbook is missing the '%s' sheet; found %v",
			AFCDNutrientSheet, sheetList,
		)
	}

	rows, err := wb.GetRows(AFCDNutrientSheet)
	if err != nil {
		return nil, fmt.Errorf("read AFCD sheet %q: %w", AFCDNutrientSheet, err)
	}
	if len(rows) < afcdHeaderRow {
		return nil, fmt.Errorf("AFCD sheet %q has fewer than %d rows", AFCDNutrientSheet, afcdHeaderRow)
	}

	columns, err := afcdHeaderColumns(rows[afcdHeaderRow-1])
	if err != nil {
		return nil, err
	}

	keyCol := columns[afcdFoodKeyHeader]
	nameCol := columns[afcdNameHeader]
	classCol, hasClassCol := columns[afcdClassificationHeader]

	var foods []model.FoodCreate
	for idx := afcdFirstDataRow - 1; idx < len(rows); idx++ {
		row := rows[idx]
		foodKey := strings.TrimSpace(cellAt(row, keyCol))
		foodName := strings.TrimSpace(cellAt(row, nameCol))
		if foodKey == "" || foodName == "" {
			continue
		}

		values := make(map[string]string, len(columns))
		for heading, col := range columns {
			if col < len(row) {
				values[heading] = row[col]
			}
		}

		classification := ""
		if hasClassCol {
			classification = strings.TrimSpace(cellAt(row, classCol))
		}
		foods = append(foods, NormalizeAFCDFood(values, foodKey, foodName, classification))
	}
	return foods, nil
}

// ImportAFCD imports an Australian AFCD .xlsx workbook into conn.
func ImportAFCD(ctx context.Context, conn *sql.DB, filePath string, opts ImportOptions) (ImportStats, error) {
	var stats ImportStats
	foods, err := ReadAFCDWorkbook(filePath)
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

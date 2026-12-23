package provider

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/theontho/nutritiontracker/internal/model"
)

const (
	// CoFIDSource is the registered food source code for UK CoFID.
	CoFIDSource = "cofid"

	cofidCodeRow       = 2 // 1-indexed
	cofidFirstDataRow  = 4 // 1-indexed
	cofidFoodCodeCol   = 0
	cofidNameCol       = 1
	cofidGroupCol      = 3
	cofidAlcoholPrefix = "Q"
)

// CoFIDNutrientSheets lists the workbook sheets carrying mapped nutrients.
var CoFIDNutrientSheets = []string{
	"1.3 Proximates",
	"1.4 Inorganics",
	"1.5 Vitamins",
}

// CoFIDFieldCodes maps canonical nutrient column names to CoFID short codes, best first.
var CoFIDFieldCodes = map[string][]string{
	"calories_kcal":         {"KCALS"},
	"protein_g":             {"PROT"},
	"fat_g":                 {"FAT"},
	"carbs_g":               {"CHO"},
	"sugar_g":               {"TOTSUG"},
	"fiber_g":               {"AOACFIB", "ENGFIB"},
	"saturated_fat_g":       {"SATFOD"},
	"monounsaturated_fat_g": {"MONOFOD"},
	"polyunsaturated_fat_g": {"POLYFOD"},
	"trans_fat_g":           {"FODTRANS"},
	"cholesterol_mg":        {"CHOL"},
	"sodium_mg":             {"NA"},
	"potassium_mg":          {"K"},
	"calcium_mg":            {"CA"},
	"magnesium_mg":          {"MG"},
	"phosphorus_mg":         {"P"},
	"iron_mg":               {"FE"},
	"copper_mg":             {"CU"},
	"zinc_mg":               {"ZN"},
	"manganese_mg":          {"MN"},
	"selenium_ug":           {"SE"},
	"iodine_ug":             {"I"},
	"vitamin_a_ug":          {"RETEQU"},
	"vitamin_d_ug":          {"VITD"},
	"vitamin_e_mg":          {"VITE"},
	"vitamin_k_ug":          {"VITK1"},
	"thiamin_mg":            {"THIA"},
	"riboflavin_mg":         {"RIBO"},
	"niacin_mg":             {"NIAC"},
	"vitamin_b6_mg":         {"VITB6"},
	"vitamin_b12_ug":        {"VITB12"},
	"folate_ug":             {"FOLT"},
	"pantothenic_acid_mg":   {"PANTO"},
	"biotin_ug":             {"BIOT"},
	"vitamin_c_mg":          {"VITC"},
}

// ParseCoFIDValue converts a CoFID cell value into *float64.
// "N" and blanks represent unknown (nil); "Tr" represents trace (0.0);
// parenthesized estimates "(0.07)" parse to 0.07.
func ParseCoFIDValue(raw string) *float64 {
	text := strings.TrimSpace(raw)
	if text == "" || text == "N" {
		return nil
	}
	if text == "Tr" {
		return FloatPtr(0)
	}
	if strings.HasPrefix(text, "(") && strings.HasSuffix(text, ")") {
		text = strings.TrimSpace(text[1 : len(text)-1])
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil
	}
	return finiteFloatPtr(f)
}

// NormalizeCoFIDFood builds a model.FoodCreate from one food's CoFID short-code values.
func NormalizeCoFIDFood(values map[string]string, foodCode, name, group string) model.FoodCreate {
	var nutrients model.NutrientsPer100
	for field, codes := range CoFIDFieldCodes {
		for _, code := range codes {
			raw, ok := values[code]
			if !ok {
				continue
			}
			if val := ParseCoFIDValue(raw); val != nil {
				nutrients.Set(field, val)
				break
			}
		}
	}

	baseUnit := "g"
	if group != "" && strings.HasPrefix(strings.ToUpper(group), cofidAlcoholPrefix) {
		baseUnit = "ml"
	}

	var tags []string
	if group != "" {
		tags = []string{"cofid:" + group}
	} else {
		tags = []string{}
	}

	return model.FoodCreate{
		Source:         CoFIDSource,
		SourceCode:     StrPtr(foodCode),
		Name:           name,
		BaseQuantity:   FloatPtr(100),
		BaseUnit:       baseUnit,
		CategoriesTags: tags,
		Nutrients:      nutrients,
	}
}

func cofidSheetCodes(rows [][]string) map[int]string {
	codes := make(map[int]string)
	if len(rows) < cofidCodeRow {
		return codes
	}
	for idx, cell := range rows[cofidCodeRow-1] {
		if code := strings.TrimSpace(cell); code != "" {
			codes[idx] = code
		}
	}
	return codes
}

func cellAt(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return row[idx]
}

// ReadCoFIDWorkbook reads and normalizes all foods from a CoFID .xlsx workbook.
func ReadCoFIDWorkbook(path string) ([]model.FoodCreate, error) {
	wb, err := excelize.OpenFile(path)
	if err != nil {
		return nil, fmt.Errorf("open CoFID workbook %s: %w", path, err)
	}
	defer func() { _ = wb.Close() }()

	sheetList := wb.GetSheetList()
	sheets := make(map[string][][]string, len(CoFIDNutrientSheets))
	for _, name := range CoFIDNutrientSheets {
		if !slices.Contains(sheetList, name) {
			return nil, fmt.Errorf("CoFID workbook is missing the '%s' sheet; found %v", name, sheetList)
		}
		rows, err := wb.GetRows(name)
		if err != nil {
			return nil, fmt.Errorf("read CoFID sheet %q: %w", name, err)
		}
		sheets[name] = rows
	}

	primary := CoFIDNutrientSheets[0]
	rowCount := len(sheets[primary])
	for _, name := range CoFIDNutrientSheets {
		if len(sheets[name]) != rowCount {
			return nil, fmt.Errorf(
				"CoFID sheet %q has %d rows, expected %d to match %q",
				name, len(sheets[name]), rowCount, primary,
			)
		}
	}

	codesBySheet := make(map[string]map[int]string, len(CoFIDNutrientSheets))
	for _, name := range CoFIDNutrientSheets {
		codesBySheet[name] = cofidSheetCodes(sheets[name])
	}

	seenCodes := make(map[string]int)
	var foods []model.FoodCreate
	for idx := cofidFirstDataRow - 1; idx < rowCount; idx++ {
		baseRow := sheets[primary][idx]
		foodCode := strings.TrimSpace(cellAt(baseRow, cofidFoodCodeCol))
		foodName := strings.TrimSpace(cellAt(baseRow, cofidNameCol))
		if foodCode == "" || foodName == "" {
			continue
		}

		values := make(map[string]string)
		for _, sheetName := range CoFIDNutrientSheets {
			row := sheets[sheetName][idx]
			rowCode := strings.TrimSpace(cellAt(row, cofidFoodCodeCol))
			if rowCode != foodCode {
				return nil, fmt.Errorf(
					"CoFID sheet %q row %d has food code %q, expected %q — sheets are not aligned",
					sheetName, idx+1, rowCode, foodCode,
				)
			}
			for col, code := range codesBySheet[sheetName] {
				if col < len(row) {
					values[code] = row[col]
				}
			}
		}

		seenCodes[foodCode]++
		uniqueCode := foodCode
		if seenCodes[foodCode] > 1 {
			uniqueCode = fmt.Sprintf("%s#%d", foodCode, seenCodes[foodCode])
		}

		group := strings.TrimSpace(cellAt(baseRow, cofidGroupCol))
		foods = append(foods, NormalizeCoFIDFood(values, uniqueCode, foodName, group))
	}
	return foods, nil
}

// ImportCoFID imports a UK CoFID .xlsx workbook into conn.
func ImportCoFID(ctx context.Context, conn *sql.DB, filePath string, opts ImportOptions) (ImportStats, error) {
	var stats ImportStats
	foods, err := ReadCoFIDWorkbook(filePath)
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

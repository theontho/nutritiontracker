package provider

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/theontho/nutritiontracker/internal/model"
)

const (
	// CNFSource is the registered food source code for the Canadian Nutrient File.
	CNFSource = "cnf"

	cnfHouseholdMeasureType = "6"
)

// CNFFieldNutrients maps canonical nutrient column names to CNF nutrient codes, best first.
var CNFFieldNutrients = map[string][]string{
	"water_g":                        {"255"},
	"ash_g":                          {"207"},
	"alcohol_g":                      {"221"},
	"phytate_mg":                     {"246"},
	"calories_kcal":                  {"208"},
	"protein_g":                      {"203"},
	"fat_g":                          {"204"},
	"carbs_g":                        {"205"},
	"starch_g":                       {"209"},
	"sugar_g":                        {"269"},
	"fructose_g":                     {"212"},
	"galactose_g":                    {"287"},
	"glucose_g":                      {"211"},
	"lactose_g":                      {"213"},
	"maltose_g":                      {"214"},
	"sucrose_g":                      {"210"},
	"fiber_g":                        {"291"},
	"saturated_fat_g":                {"606"},
	"monounsaturated_fat_g":          {"645"},
	"polyunsaturated_fat_g":          {"646"},
	"alpha_linolenic_acid_g":         {"851"},
	"dha_g":                          {"621"},
	"epa_g":                          {"629"},
	"arachidonic_acid_g":             {"853"},
	"linoleic_acid_g":                {"675"},
	"trans_fat_g":                    {"605"},
	"cholesterol_mg":                 {"601"},
	"phytosterol_mg":                 {"636"},
	"insoluble_fiber_g":              {"297"},
	"soluble_fiber_g":                {"295"},
	"sodium_mg":                      {"307"},
	"potassium_mg":                   {"306"},
	"calcium_mg":                     {"301"},
	"magnesium_mg":                   {"304"},
	"phosphorus_mg":                  {"305"},
	"iron_mg":                        {"303"},
	"copper_mg":                      {"312"},
	"zinc_mg":                        {"309"},
	"manganese_mg":                   {"315"},
	"selenium_ug":                    {"317"},
	"fluoride_ug":                    {"313"},
	"molybdenum_ug":                  {"316"},
	"vitamin_a_ug":                   {"320"},
	"retinol_ug":                     {"319"},
	"beta_carotene_ug":               {"321"},
	"alpha_carotene_ug":              {"322"},
	"beta_cryptoxanthin_ug":          {"334"},
	"lycopene_ug":                    {"337"},
	"lutein_zeaxanthin_ug":           {"338"},
	"vitamin_d_ug":                   {"328"},
	"vitamin_d2_ug":                  {"325"},
	"vitamin_d3_ug":                  {"326"},
	"vitamin_d3_25_hydroxy_ug":       {"327"},
	"vitamin_e_mg":                   {"323"},
	"beta_tocopherol_mg":             {"341"},
	"gamma_tocopherol_mg":            {"342"},
	"delta_tocopherol_mg":            {"343"},
	"alpha_tocotrienol_mg":           {"344"},
	"beta_tocotrienol_mg":            {"345"},
	"gamma_tocotrienol_mg":           {"346"},
	"delta_tocotrienol_mg":           {"347"},
	"vitamin_k_ug":                   {"430"},
	"dihydrophylloquinone_ug":        {"429"},
	"menaquinone_4_ug":               {"428"},
	"thiamin_mg":                     {"404"},
	"riboflavin_mg":                  {"405"},
	"niacin_mg":                      {"406"},
	"vitamin_b6_mg":                  {"415"},
	"vitamin_b12_ug":                 {"418"},
	"folate_ug":                      {"435", "417"},
	"folic_acid_ug":                  {"431"},
	"folate_food_ug":                 {"432"},
	"folate_dfe_ug":                  {"435"},
	"folate_5_mthf_ug":               {"433"},
	"folate_10_formyl_ug":            {"436"},
	"folate_5_formyl_ug":             {"437"},
	"vitamin_b12_added_ug":           {"578"},
	"pantothenic_acid_mg":            {"410"},
	"biotin_ug":                      {"416"},
	"vitamin_c_mg":                   {"401"},
	"choline_mg":                     {"421"},
	"choline_free_mg":                {"450"},
	"choline_phosphocholine_mg":      {"451"},
	"choline_phosphatidylcholine_mg": {"452"},
	"choline_glycerophosphocholine_mg": {
		"453",
	},
	"choline_sphingomyelin_mg": {"455"},
	"caffeine_mg":              {"262"},
	"alanine_g":                {"513"},
	"arginine_g":               {"511"},
	"aspartic_acid_g":          {"514"},
	"cystine_g":                {"507"},
	"glutamic_acid_g":          {"515"},
	"glycine_g":                {"516"},
	"histidine_g":              {"512"},
	"hydroxyproline_g":         {"521"},
	"isoleucine_g":             {"503"},
	"leucine_g":                {"504"},
	"lysine_g":                 {"505"},
	"methionine_g":             {"506"},
	"phenylalanine_g":          {"508"},
	"proline_g":                {"517"},
	"serine_g":                 {"518"},
	"threonine_g":              {"502"},
	"tryptophan_g":             {"501"},
	"tyrosine_g":               {"509"},
	"valine_g":                 {"510"},
}

var cnfAcceptedUnits = map[string]map[string]bool{
	"g":    {"gram": true, "g": true},
	"mg":   {"milligram": true, "mg": true},
	"ug":   {"microgram": true, "ug": true, "mcg": true},
	"kcal": {"kilocalorie": true, "kcal": true},
}

// ParseCNFValue converts one CNF nutrient amount string into *float64.
func ParseCNFValue(raw string) *float64 {
	return ParseStrictFloat(raw)
}

func cnfFieldUnit(field string) string {
	idx := strings.LastIndex(field, "_")
	if idx < 0 {
		return ""
	}
	return field[idx+1:]
}

// RequireCNFPublishedUnit fails if a nutrient code imported from Nutrient_Amount.csv
// has no published unit in Nutrient_Name.csv.
func RequireCNFPublishedUnit(code string, unitsByCode map[string]string) error {
	if _, ok := unitsByCode[code]; !ok {
		return fmt.Errorf(
			"CNF nutrient %s has no unit in Nutrient_Name.csv; refusing to import a value whose unit cannot be verified",
			code,
		)
	}
	return nil
}

// CheckCNFNutrientUnits verifies that all published units match our canonical units.
func CheckCNFNutrientUnits(unitsByCode map[string]string) error {
	for field, codes := range CNFFieldNutrients {
		unitKey := cnfFieldUnit(field)
		accepted := cnfAcceptedUnits[unitKey]
		for _, code := range codes {
			actual, ok := unitsByCode[code]
			if !ok {
				continue
			}
			norm := NormalizeUnitString(actual)
			if !accepted[norm] {
				return fmt.Errorf(
					"CNF nutrient %s for %s is reported in %q, expected %q",
					code, field, actual, unitKey,
				)
			}
		}
	}
	return nil
}

// NormalizeCNFFood builds a model.FoodCreate from one food's CNF nutrient amounts.
func NormalizeCNFFood(
	amounts map[string]*float64,
	foodCode, name, group string,
	servingGrams *float64,
	servingText *string,
) model.FoodCreate {
	var nutrients model.NutrientsPer100
	for field, codes := range CNFFieldNutrients {
		for _, code := range codes {
			if val, ok := amounts[code]; ok && val != nil {
				nutrients.Set(field, val)
				break
			}
		}
	}

	var servingUnit *string
	if servingGrams != nil {
		servingUnit = StrPtr("g")
	}
	var tags []string
	if group != "" {
		tags = []string{"cnf:" + group}
	} else {
		tags = []string{}
	}

	return model.FoodCreate{
		Source:          CNFSource,
		SourceCode:      StrPtr(foodCode),
		Name:            name,
		BaseQuantity:    FloatPtr(100),
		BaseUnit:        "g",
		ServingQuantity: servingGrams,
		ServingUnit:     servingUnit,
		ServingSizeText: servingText,
		CategoriesTags:  tags,
		Nutrients:       nutrients,
	}
}

// resolveCNFFile supports both CNF 2026 (underscore) and CNF 2015 (space/uppercase) filenames.
func resolveCNFFile(dir string, candidates ...string) (string, error) {
	for _, name := range candidates {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	// Case-insensitive directory scan fallback.
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, cand := range candidates {
			for _, e := range entries {
				if !e.IsDir() && strings.EqualFold(e.Name(), cand) {
					return filepath.Join(dir, e.Name()), nil
				}
			}
		}
	}
	return "", fmt.Errorf("CNF directory is missing %s (looked in %s)", candidates[0], dir)
}

func firstNonEmptyCol(row map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(row[k]); v != "" {
			return v
		}
	}
	return ""
}

type cnfServing struct {
	grams float64
	text  *string
}

func readCNFServings(dir string) (map[string]cnfServing, error) {
	measureNamePath, err := resolveCNFFile(dir, "Measure_Name.csv", "MEASURE NAME.csv")
	if err != nil {
		return nil, err
	}
	measureNames := make(map[string]string)
	if err := readCSVRows(measureNamePath, func(row map[string]string) error {
		code := firstNonEmptyCol(row, "Measure_Code", "MeasureID")
		desc := firstNonEmptyCol(row, "Measure_Description_and_Unit_EN", "MeasureDescription")
		if code != "" {
			measureNames[code] = desc
		}
		return nil
	}); err != nil {
		return nil, err
	}

	convPath, err := resolveCNFFile(dir, "Measure_Weight_Conversion.csv", "CONVERSION FACTOR.csv")
	if err != nil {
		return nil, err
	}
	servings := make(map[string]cnfServing)
	if err := readCSVRows(convPath, func(row map[string]string) error {
		foodCode := firstNonEmptyCol(row, "Food_Code", "FoodID")
		if foodCode == "" {
			return nil
		}
		if _, exists := servings[foodCode]; exists {
			return nil
		}
		// CNF 2026 includes Measure_Type_Code where only type 6 is a household portion.
		// CNF 2015 CONVERSION FACTOR.csv only contains household conversions and omits that column.
		if typeCode, hasTypeCol := row["Measure_Type_Code"]; hasTypeCol {
			if strings.TrimSpace(typeCode) != cnfHouseholdMeasureType {
				return nil
			}
		}
		rawWeight := firstNonEmptyCol(row, "Measure_Weight_Conversion", "ConversionFactorValue")
		grams := ParseCNFValue(rawWeight)
		if grams == nil || *grams <= 0 {
			return nil
		}
		// In CNF 2015 CONVERSION FACTOR.csv, ConversionFactorValue is a factor of 100g (e.g. 0.5 -> 50g)
		// whereas CNF 2026 Measure_Weight_Conversion is already in grams!
		finalGrams := *grams
		if _, hasCNF2026 := row["Measure_Weight_Conversion"]; !hasCNF2026 {
			if _, hasCNF2015 := row["ConversionFactorValue"]; hasCNF2015 {
				finalGrams *= 100.0
			}
		}
		mCode := firstNonEmptyCol(row, "Measure_Code", "MeasureID")
		servings[foodCode] = cnfServing{
			grams: finalGrams,
			text:  StrPtr(measureNames[mCode]),
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return servings, nil
}

// ReadCNFDirectory reads and normalizes all foods from an unpacked CNF CSV directory.
func ReadCNFDirectory(dir string) ([]model.FoodCreate, error) {
	nutrientNamePath, err := resolveCNFFile(dir, "Nutrient_Name.csv", "NUTRIENT NAME.csv")
	if err != nil {
		return nil, err
	}
	unitsByCode := make(map[string]string)
	if err := readCSVRows(nutrientNamePath, func(row map[string]string) error {
		code := firstNonEmptyCol(row, "Nutrient_Code", "NutrientID")
		unit := firstNonEmptyCol(row, "Nutrient_Unit", "NutrientUnit")
		if code != "" {
			unitsByCode[code] = unit
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := CheckCNFNutrientUnits(unitsByCode); err != nil {
		return nil, err
	}

	wanted := make(map[string]bool)
	for _, codes := range CNFFieldNutrients {
		for _, c := range codes {
			wanted[c] = true
		}
	}

	nutrientAmountPath, err := resolveCNFFile(dir, "Nutrient_Amount.csv", "NUTRIENT AMOUNT.csv")
	if err != nil {
		return nil, err
	}
	amounts := make(map[string]map[string]*float64)
	if err := readCSVRows(nutrientAmountPath, func(row map[string]string) error {
		code := firstNonEmptyCol(row, "Nutrient_Code", "NutrientID")
		if !wanted[code] {
			return nil
		}
		if err := RequireCNFPublishedUnit(code, unitsByCode); err != nil {
			return err
		}
		val := ParseCNFValue(firstNonEmptyCol(row, "Nutrient_Amount", "NutrientValue"))
		if val == nil {
			return nil
		}
		foodCode := firstNonEmptyCol(row, "Food_Code", "FoodID")
		if foodCode == "" {
			return nil
		}
		if amounts[foodCode] == nil {
			amounts[foodCode] = make(map[string]*float64)
		}
		amounts[foodCode][code] = val
		return nil
	}); err != nil {
		return nil, err
	}

	servings, err := readCNFServings(dir)
	if err != nil {
		return nil, err
	}

	foodNamePath, err := resolveCNFFile(dir, "Food_Name.csv", "FOOD NAME.csv")
	if err != nil {
		return nil, err
	}
	var foods []model.FoodCreate
	if err := readCSVRows(foodNamePath, func(row map[string]string) error {
		foodCode := firstNonEmptyCol(row, "Food_Code", "FoodID")
		name := firstNonEmptyCol(row, "Food_Description_EN", "FoodDescription")
		if foodCode == "" || name == "" {
			return nil
		}
		group := firstNonEmptyCol(row, "CNF_Food_Group_Code", "FoodGroupID")
		var sGrams *float64
		var sText *string
		if s, ok := servings[foodCode]; ok {
			g := s.grams
			sGrams = &g
			sText = s.text
		}
		foods = append(foods, NormalizeCNFFood(amounts[foodCode], foodCode, name, group, sGrams, sText))
		return nil
	}); err != nil {
		return nil, err
	}

	return foods, nil
}

// ImportCNF imports an unpacked Canadian Nutrient File CSV directory into conn.
func ImportCNF(ctx context.Context, conn *sql.DB, dir string, opts ImportOptions) (ImportStats, error) {
	var stats ImportStats
	foods, err := ReadCNFDirectory(dir)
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

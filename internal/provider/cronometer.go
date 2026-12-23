package provider

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite" // register sqlite driver for reading Cronometer crawl DBs

	"github.com/theontho/nutritiontracker/internal/model"
)

const (
	// CronometerSource is the fallback source code for Cronometer foods from
	// databases we also import directly (USDA, CoFID, CNF).
	CronometerSource = "cronometer"

	cronometerCrawlDBName = "cronometer.sqlite3"
)

var cronometerFoodDetailsRelDir = filepath.Join("raw", "mobile", "food_details", "objects")

// CronometerFieldNutrients maps canonical nutrient column names to Cronometer nutrient IDs.
var CronometerFieldNutrients = map[string]int{
	"water_g":                255,
	"ash_g":                  207,
	"alcohol_g":              221,
	"beta_hydroxybutyrate_g": 10011,
	"oxalate_mg":             10012,
	"phytate_mg":             246,
	"calories_kcal":          208,
	"protein_g":              203,
	"carbs_g":                205,
	"net_carbs_g":            -1205,
	"starch_g":               209,
	"fat_g":                  204,
	"sugar_g":                269,
	"allulose_g":             10010,
	"fructose_g":             212,
	"galactose_g":            287,
	"glucose_g":              211,
	"lactose_g":              213,
	"maltose_g":              214,
	"sucrose_g":              210,
	"sugar_alcohol_g":        10007,
	"added_sugar_g":          10009,
	"saturated_fat_g":        606,
	"trans_fat_g":            605,
	"monounsaturated_fat_g":  645,
	"polyunsaturated_fat_g":  646,
	"omega_3_g":              10001,
	"alpha_linolenic_acid_g": 851,
	"dha_g":                  621,
	"epa_g":                  629,
	"omega_6_g":              10002,
	"arachidonic_acid_g":     853,
	"linoleic_acid_g":        675,
	"fiber_g":                291,
	"insoluble_fiber_g":      297,
	"soluble_fiber_g":        295,
	"cholesterol_mg":         601,
	"phytosterol_mg":         636,
	"caffeine_mg":            262,
	"sodium_mg":              307,
	"potassium_mg":           306,
	"calcium_mg":             301,
	"iron_mg":                303,
	"magnesium_mg":           304,
	"zinc_mg":                309,
	"phosphorus_mg":          305,
	"copper_mg":              312,
	"manganese_mg":           315,
	"selenium_ug":            317,
	"chromium_ug":            10003,
	"fluoride_ug":            313,
	"iodine_ug":              10005,
	"molybdenum_ug":          10008,
	"vitamin_a_ug":           320,
	"retinol_ug":             319,
	"beta_carotene_ug":       321,
	"alpha_carotene_ug":      322,
	"beta_cryptoxanthin_ug":  334,
	"lycopene_ug":            337,
	"lutein_zeaxanthin_ug":   338,
	"vitamin_c_mg":           401,
	"vitamin_d_ug":           324,
	"vitamin_e_mg":           323,
	"beta_tocopherol_mg":     341,
	"gamma_tocopherol_mg":    342,
	"delta_tocopherol_mg":    343,
	"vitamin_k_ug":           430,
	"thiamin_mg":             404,
	"riboflavin_mg":          405,
	"vitamin_b6_mg":          415,
	"vitamin_b12_ug":         418,
	"niacin_mg":              406,
	"pantothenic_acid_mg":    410,
	"biotin_ug":              10004,
	"folate_ug":              417,
	"choline_mg":             421,
	"alanine_g":              513,
	"arginine_g":             511,
	"aspartic_acid_g":        514,
	"cystine_g":              507,
	"glutamic_acid_g":        515,
	"glycine_g":              516,
	"histidine_g":            512,
	"hydroxyproline_g":       521,
	"isoleucine_g":           503,
	"leucine_g":              504,
	"lysine_g":               505,
	"methionine_g":           506,
	"phenylalanine_g":        508,
	"proline_g":              517,
	"serine_g":               518,
	"threonine_g":            502,
	"tryptophan_g":           501,
	"tyrosine_g":             509,
	"valine_g":               510,
}

// CronometerPublishedUnits records the expected published unit per Cronometer nutrient ID.
var CronometerPublishedUnits = func() map[int]string {
	m := make(map[int]string, len(CronometerFieldNutrients))
	for field, nid := range CronometerFieldNutrients {
		idx := strings.LastIndex(field, "_")
		if idx >= 0 {
			m[nid] = field[idx+1:]
		}
	}
	// Cronometer publishes vitamin D (324) in international units, not micrograms.
	m[324] = "IU"
	return m
}()

// CronometerUnitConversions holds scaling factors from Cronometer published unit
// to our canonical unit (1 ug vitamin D = 40 IU).
var CronometerUnitConversions = map[int]float64{
	324: 1.0 / 40.0,
}

// CronometerSourcePrefixes maps Cronometer upstream prefixes to registered source codes.
var CronometerSourcePrefixes = map[string]string{
	"NCCDB":       "nccdb",
	"CRDB":        "crdb",
	"Nutritionix": "nutritionix",
	"NUTTAB":      "nuttab",
	"Custom":      "cronometer_custom",
}

var cronometerBareUnitMeasures = map[string]bool{
	"g":     true,
	"gram":  true,
	"grams": true,
	"mg":    true,
	"kg":    true,
	"ml":    true,
	"l":     true,
	"oz":    true,
	"fl oz": true,
	"lb":    true,
	"cc":    true,
}

// CronometerNutrientEntry represents one nutrient entry inside a food_details document.
type CronometerNutrientEntry struct {
	ID     *int     `json:"id"`
	Amount *float64 `json:"amount"`
	Type   string   `json:"type"`
}

// CronometerMeasure represents one portion measure inside a food_details document.
type CronometerMeasure struct {
	ID     int64   `json:"id"`
	Amount float64 `json:"amount"`
	Name   string  `json:"name"`
	Value  float64 `json:"value"`
	Hidden bool    `json:"hidden"`
}

// CronometerFoodDocument represents one raw per-100g Cronometer food_details JSON document.
type CronometerFoodDocument struct {
	ID               *int64                    `json:"id"`
	Name             string                    `json:"name"`
	Source           string                    `json:"source"`
	DefaultMeasureID *int64                    `json:"defaultMeasureId"`
	Measures         []CronometerMeasure       `json:"measures"`
	Barcodes         []string                  `json:"barcodes"`
	Nutrients        []CronometerNutrientEntry `json:"nutrients"`
}

// CheckCronometerNutrientUnits verifies that units labelled in a Cronometer export
// match CronometerPublishedUnits, failing loudly if an upstream unit changed.
func CheckCronometerNutrientUnits(unitsByID map[int]string) error {
	for field, nid := range CronometerFieldNutrients {
		actual, ok := unitsByID[nid]
		if !ok {
			continue
		}
		normalized := NormalizeUnitString(actual)
		expected := strings.ToLower(CronometerPublishedUnits[nid])
		if normalized != expected {
			return fmt.Errorf(
				"cronometer nutrient %d for %s is reported in %q, expected %q",
				nid, field, actual, CronometerPublishedUnits[nid],
			)
		}
	}
	return nil
}

// ParseCronometerSource resolves Cronometer's source string into (source, sourceCode).
func ParseCronometerSource(rawSource, foodID string) (string, string) {
	text := strings.TrimSpace(rawSource)
	prefix, remainder, _ := strings.Cut(text, ":")
	code, ok := CronometerSourcePrefixes[strings.TrimSpace(prefix)]
	if !ok {
		return CronometerSource, foodID
	}
	rem := strings.TrimSpace(remainder)
	if rem == "" {
		rem = foodID
	}
	return code, rem
}

func isCronometerBareMeasure(m CronometerMeasure) bool {
	return cronometerBareUnitMeasures[strings.ToLower(strings.TrimSpace(m.Name))]
}

// PickCronometerServing selects a named household serving as (grams, description).
func PickCronometerServing(measures []CronometerMeasure, defaultMeasureID *int64) (*float64, *string) {
	var usable []CronometerMeasure
	for _, m := range measures {
		if !m.Hidden && m.Value > 0 {
			usable = append(usable, m)
		}
	}
	if len(usable) == 0 {
		return nil, nil
	}

	var defaultM *CronometerMeasure
	if defaultMeasureID != nil {
		for i := range usable {
			if usable[i].ID == *defaultMeasureID {
				defaultM = &usable[i]
				break
			}
		}
	}

	var namedM *CronometerMeasure
	for i := range usable {
		if !isCronometerBareMeasure(usable[i]) {
			namedM = &usable[i]
			break
		}
	}

	var chosen *CronometerMeasure
	if defaultM != nil && !isCronometerBareMeasure(*defaultM) {
		chosen = defaultM
	} else {
		chosen = namedM
	}
	if chosen == nil {
		return nil, nil
	}

	grams := chosen.Value
	amount := chosen.Amount
	if amount == 0 {
		amount = 1
	}
	label := strings.TrimSpace(chosen.Name)
	var text *string
	if label != "" {
		formatted := strings.TrimSpace(fmt.Sprintf("%g %s", amount, label))
		text = StrPtr(formatted)
	}
	return &grams, text
}

// NormalizeCronometerFood converts one raw per-100g Cronometer food_details document
// into a model.FoodCreate.
func NormalizeCronometerFood(doc *CronometerFoodDocument) model.FoodCreate {
	amounts := make(map[int]float64, len(doc.Nutrients))
	for _, entry := range doc.Nutrients {
		if entry.ID == nil || entry.Amount == nil {
			continue
		}
		if v := finiteFloatPtr(*entry.Amount); v != nil {
			amounts[*entry.ID] = *v
		}
	}

	var nutrients model.NutrientsPer100
	for field, nid := range CronometerFieldNutrients {
		val, ok := amounts[nid]
		if !ok {
			continue
		}
		if factor, hasFactor := CronometerUnitConversions[nid]; hasFactor {
			val *= factor
		}
		nutrients.SetFloat(field, val)
	}

	foodIDStr := ""
	if doc.ID != nil {
		foodIDStr = strconv.FormatInt(*doc.ID, 10)
	}

	src, srcCode := ParseCronometerSource(doc.Source, foodIDStr)
	servingGrams, servingText := PickCronometerServing(doc.Measures, doc.DefaultMeasureID)
	var servingUnit *string
	if servingGrams != nil {
		servingUnit = StrPtr("g")
	}

	tags := []string{fmt.Sprintf("cronometer:%s", foodIDStr)}
	if doc.Source != "" {
		tags = append(tags, fmt.Sprintf("cronometer-source:%s", doc.Source))
	}

	var barcode *string
	for _, bc := range doc.Barcodes {
		if strings.TrimSpace(bc) != "" {
			barcode = StrPtr(strings.TrimSpace(bc))
			break
		}
	}

	name := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(doc.Name), ","))

	return model.FoodCreate{
		Source:          src,
		SourceCode:      StrPtr(srcCode),
		Name:            name,
		Barcode:         barcode,
		BaseQuantity:    FloatPtr(100),
		BaseUnit:        "g",
		ServingQuantity: servingGrams,
		ServingUnit:     servingUnit,
		ServingSizeText: servingText,
		CategoriesTags:  tags,
		Nutrients:       nutrients,
	}
}

func openSQLiteReadOnly(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve sqlite path %s: %w", path, err)
	}
	u := url.URL{
		Scheme:   "file",
		Path:     abs,
		RawQuery: "mode=ro",
	}
	conn, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("open readonly sqlite %s: %w", path, err)
	}
	return conn, nil
}

func cronometerUnitsFromCrawlDB(ctx context.Context, dbPath string) (map[int]string, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return map[int]string{}, nil
	}
	conn, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()

	rows, err := conn.QueryContext(ctx, "SELECT enriched_json FROM referenced_items WHERE enriched = 1")
	if err != nil {
		// Table may not exist in minimal exports.
		return map[int]string{}, nil
	}
	defer func() { _ = rows.Close() }()

	units := make(map[int]string)
	for rows.Next() {
		var payload sql.NullString
		if err := rows.Scan(&payload); err != nil || !payload.Valid {
			continue
		}
		var rec struct {
			Nutrients []struct {
				NutrientID any    `json:"nutrient_id"`
				Unit       string `json:"unit"`
			} `json:"nutrients"`
		}
		if err := json.Unmarshal([]byte(payload.String), &rec); err != nil {
			continue
		}
		for _, n := range rec.Nutrients {
			if n.NutrientID == nil || n.Unit == "" {
				continue
			}
			nid, ok := anyToInt(n.NutrientID)
			if !ok {
				continue
			}
			if _, exists := units[nid]; !exists {
				units[nid] = n.Unit
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return units, nil
}

func anyToInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		return int(x), true
	case json.Number:
		i, err := x.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(x))
		if err != nil {
			return 0, false
		}
		return i, true
	default:
		return 0, false
	}
}

func readCronometerFoodDocumentsFromDir(exportDir string) ([]CronometerFoodDocument, error) {
	detailsDir := filepath.Join(exportDir, cronometerFoodDetailsRelDir)
	info, err := os.Stat(detailsDir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf(
			"cronometer export is missing %s (looked in %s)",
			cronometerFoodDetailsRelDir,
			exportDir,
		)
	}

	var paths []string
	if err := filepath.WalkDir(detailsDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(d.Name()), ".json") {
			paths = append(paths, path)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("walk cronometer food_details: %w", err)
	}
	sort.Strings(paths)

	seen := make(map[int64]struct{})
	var docs []CronometerFoodDocument
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var rawCheck map[string]json.RawMessage
		if err := json.Unmarshal(data, &rawCheck); err != nil {
			continue
		}
		if _, hasNutrients := rawCheck["nutrients"]; !hasNutrients {
			continue
		}
		var doc CronometerFoodDocument
		if err := json.Unmarshal(data, &doc); err != nil {
			continue
		}
		if doc.ID == nil {
			continue
		}
		if _, dup := seen[*doc.ID]; dup {
			continue
		}
		seen[*doc.ID] = struct{}{}
		docs = append(docs, doc)
	}
	return docs, nil
}

// ReadCronometerExport reads and normalizes all per-100g food documents from a
// Cronometer export directory after verifying nutrient units against cronometer.sqlite3.
func ReadCronometerExport(ctx context.Context, exportDir string) ([]model.FoodCreate, error) {
	units, err := cronometerUnitsFromCrawlDB(ctx, filepath.Join(exportDir, cronometerCrawlDBName))
	if err != nil {
		return nil, err
	}
	if err := CheckCronometerNutrientUnits(units); err != nil {
		return nil, err
	}
	docs, err := readCronometerFoodDocumentsFromDir(exportDir)
	if err != nil {
		return nil, err
	}
	foods := make([]model.FoodCreate, 0, len(docs))
	for i := range docs {
		food := NormalizeCronometerFood(&docs[i])
		if food.Name != "" {
			foods = append(foods, food)
		}
	}
	return foods, nil
}

// UnresolvedCronometerFoodNames returns names of logged foods in cronometer.sqlite3
// that lack a per-100g document in raw/mobile/food_details/objects.
func UnresolvedCronometerFoodNames(ctx context.Context, exportDir string) ([]string, error) {
	dbPath := filepath.Join(exportDir, cronometerCrawlDBName)
	if _, err := os.Stat(dbPath); err != nil {
		return nil, nil
	}
	docs, err := readCronometerFoodDocumentsFromDir(exportDir)
	if err != nil {
		return nil, err
	}
	available := make(map[int64]struct{}, len(docs))
	for _, d := range docs {
		if d.ID != nil {
			available[*d.ID] = struct{}{}
		}
	}

	conn, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()

	rows, err := conn.QueryContext(ctx, "SELECT name, enriched_json FROM referenced_items WHERE enriched = 1")
	if err != nil {
		return nil, nil
	}
	defer func() { _ = rows.Close() }()

	var missing []string
	for rows.Next() {
		var name string
		var payload sql.NullString
		if err := rows.Scan(&name, &payload); err != nil || !payload.Valid {
			continue
		}
		var rec struct {
			FoodID any `json:"food_id"`
		}
		if err := json.Unmarshal([]byte(payload.String), &rec); err != nil {
			continue
		}
		fid, ok := anyToInt(rec.FoodID)
		if !ok {
			continue
		}
		if _, found := available[int64(fid)]; !found {
			missing = append(missing, name)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return missing, nil
}

func readCronometerJSONFile(path string) ([]model.FoodCreate, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read cronometer JSON %s: %w", path, err)
	}
	trimmed := strings.TrimSpace(string(data))
	var docs []CronometerFoodDocument
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(data, &docs); err != nil {
			return nil, fmt.Errorf("decode cronometer JSON array %s: %w", path, err)
		}
	} else {
		var single CronometerFoodDocument
		if err := json.Unmarshal(data, &single); err != nil {
			return nil, fmt.Errorf("decode cronometer JSON object %s: %w", path, err)
		}
		docs = []CronometerFoodDocument{single}
	}

	foods := make([]model.FoodCreate, 0, len(docs))
	for i := range docs {
		if docs[i].ID == nil {
			continue
		}
		food := NormalizeCronometerFood(&docs[i])
		if food.Name != "" {
			foods = append(foods, food)
		}
	}
	return foods, nil
}

func readCronometerSQLiteFile(ctx context.Context, dbPath string) ([]model.FoodCreate, error) {
	// If this SQLite file sits inside a standard Cronometer export directory,
	// use the full export reader (which reads authoritative per-100g food_details JSON).
	parent := filepath.Dir(dbPath)
	if info, err := os.Stat(filepath.Join(parent, cronometerFoodDetailsRelDir)); err == nil && info.IsDir() {
		return ReadCronometerExport(ctx, parent)
	}

	// Standalone SQLite export fallback: check for food_details table containing raw JSON documents.
	conn, err := openSQLiteReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()

	units, err := cronometerUnitsFromCrawlDB(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	if err := CheckCronometerNutrientUnits(units); err != nil {
		return nil, err
	}

	// Look for a table storing raw food_details JSON payloads.
	for _, query := range []string{
		"SELECT raw_json FROM food_details",
		"SELECT document_json FROM food_details",
		"SELECT json FROM food_details",
	} {
		foods, found, qErr := readCronometerFoodDetailsQuery(ctx, conn, query)
		if qErr != nil {
			return nil, qErr
		}
		if found {
			return foods, nil
		}
	}

	return nil, fmt.Errorf(
		"cronometer sqlite database %s has no sibling %s directory and no food_details table",
		dbPath,
		cronometerFoodDetailsRelDir,
	)
}

func readCronometerFoodDetailsQuery(ctx context.Context, conn *sql.DB, query string) ([]model.FoodCreate, bool, error) {
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return nil, false, nil //nolint:nilerr // probing optional column names in standalone sqlite exports
	}
	defer func() { _ = rows.Close() }()

	seen := make(map[int64]struct{})
	var foods []model.FoodCreate
	for rows.Next() {
		var payload sql.NullString
		if err := rows.Scan(&payload); err != nil || !payload.Valid {
			continue
		}
		var doc CronometerFoodDocument
		if err := json.Unmarshal([]byte(payload.String), &doc); err != nil || doc.ID == nil {
			continue
		}
		if _, dup := seen[*doc.ID]; dup {
			continue
		}
		seen[*doc.ID] = struct{}{}
		food := NormalizeCronometerFood(&doc)
		if food.Name != "" {
			foods = append(foods, food)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, true, err
	}
	return foods, true, nil
}

// ImportCronometer imports a personal Cronometer export (export directory, JSON file, or SQLite DB).
func ImportCronometer(ctx context.Context, conn *sql.DB, exportPath string, opts ImportOptions) (ImportStats, error) {
	var stats ImportStats

	info, err := os.Stat(exportPath)
	if err != nil {
		return stats, fmt.Errorf("stat cronometer export %s: %w", exportPath, err)
	}

	var foods []model.FoodCreate
	var unresolved []string

	switch {
	case info.IsDir():
		foods, err = ReadCronometerExport(ctx, exportPath)
		if err != nil {
			return stats, err
		}
		unresolved, err = UnresolvedCronometerFoodNames(ctx, exportPath)
		if err != nil {
			return stats, err
		}
	case strings.EqualFold(filepath.Ext(exportPath), ".json"):
		foods, err = readCronometerJSONFile(exportPath)
		if err != nil {
			return stats, err
		}
	default:
		foods, err = readCronometerSQLiteFile(ctx, exportPath)
		if err != nil {
			return stats, err
		}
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
	stats.Unresolved = unresolved
	return stats, nil
}

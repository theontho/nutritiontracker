package provider

import (
	"archive/zip"
	"bufio"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/theontho/nutritiontracker/internal/model"
)

// DefaultUSDASource is used when an FDC record does not carry a known dataType
// or dataset envelope key.
const DefaultUSDASource = "food_data_central"

// USDANutrientMap maps USDA FoodData Central numeric nutrient IDs to canonical
// nutrient column names in model.NutrientsPer100.
var USDANutrientMap = map[int]string{
	1051: "water_g",
	1007: "ash_g",
	1018: "alcohol_g",
	1041: "oxalate_mg",
	1008: "calories_kcal",
	2047: "calories_kcal",
	2048: "calories_kcal",
	1062: "energy_kj",
	1003: "protein_g",
	1005: "carbs_g",
	1009: "starch_g",
	1004: "fat_g",
	2000: "sugar_g",
	1012: "fructose_g",
	1075: "galactose_g",
	1011: "glucose_g",
	1013: "lactose_g",
	1014: "maltose_g",
	1010: "sucrose_g",
	1235: "added_sugar_g",
	1258: "saturated_fat_g",
	1257: "trans_fat_g",
	1292: "monounsaturated_fat_g",
	1293: "polyunsaturated_fat_g",
	1404: "alpha_linolenic_acid_g",
	1272: "dha_g",
	1278: "epa_g",
	1271: "arachidonic_acid_g",
	1316: "linoleic_acid_g",
	1259: "butyric_acid_g",
	1260: "caproic_acid_g",
	1261: "caprylic_acid_g",
	1262: "capric_acid_g",
	1263: "lauric_acid_g",
	1264: "myristic_acid_g",
	1299: "pentadecylic_acid_g",
	1265: "palmitic_acid_g",
	1300: "margaric_acid_g",
	1266: "stearic_acid_g",
	1267: "arachidic_acid_g",
	1273: "behenic_acid_g",
	1301: "lignoceric_acid_g",
	1274: "myristoleic_acid_g",
	1333: "pentadecenoic_acid_g",
	1275: "palmitoleic_acid_g",
	1314: "sapienic_acid_g",
	1323: "heptadecenoic_acid_g",
	1268: "oleic_acid_g",
	1315: "oleic_acid_cis_g",
	1277: "gondoic_acid_g",
	1279: "docosenoic_acid_g",
	1317: "erucic_acid_g",
	1312: "nervonic_acid_g",
	1269: "pufa_18_2_g",
	1311: "conjugated_linoleic_acid_g",
	1270: "pufa_18_3_g",
	1321: "gamma_linolenic_acid_g",
	1409: "pufa_18_3i_g",
	1276: "stearidonic_acid_g",
	1313: "eicosadienoic_acid_g",
	1325: "pufa_20_3_g",
	1405: "eicosatrienoic_acid_g",
	1406: "dihomo_gamma_linolenic_acid_g",
	1411: "adrenic_acid_g",
	1280: "dpa_g",
	1329: "trans_monoenoic_fat_g",
	1303: "trans_palmitoleic_acid_g",
	1304: "trans_oleic_acid_g",
	1305: "trans_erucic_acid_g",
	1306: "trans_linoleic_acid_g",
	1331: "trans_polyenoic_fat_g",
	1079: "fiber_g",
	1084: "insoluble_fiber_g",
	1082: "soluble_fiber_g",
	1253: "cholesterol_mg",
	1283: "phytosterol_mg",
	1057: "caffeine_mg",
	1058: "theobromine_mg",
	1198: "betaine_mg",
	1093: "sodium_mg",
	1092: "potassium_mg",
	1087: "calcium_mg",
	1089: "iron_mg",
	1090: "magnesium_mg",
	1095: "zinc_mg",
	1091: "phosphorus_mg",
	1098: "copper_mg",
	1101: "manganese_mg",
	1103: "selenium_ug",
	1096: "chromium_ug",
	1099: "fluoride_ug",
	1100: "iodine_ug",
	1102: "molybdenum_ug",
	1106: "vitamin_a_ug",
	1104: "vitamin_a_iu",
	1105: "retinol_ug",
	1107: "beta_carotene_ug",
	1159: "cis_beta_carotene_ug",
	2028: "trans_beta_carotene_ug",
	1108: "alpha_carotene_ug",
	1118: "gamma_carotene_ug",
	1120: "beta_cryptoxanthin_ug",
	2032: "alpha_cryptoxanthin_ug",
	1122: "lycopene_ug",
	1160: "cis_lycopene_ug",
	2029: "trans_lycopene_ug",
	1121: "lutein_ug",
	1123: "lutein_zeaxanthin_ug",
	1161: "cis_lutein_zeaxanthin_ug",
	1162: "vitamin_c_mg",
	1114: "vitamin_d_ug",
	1110: "vitamin_d_iu",
	1111: "vitamin_d2_ug",
	1112: "vitamin_d3_ug",
	1113: "vitamin_d3_25_hydroxy_ug",
	2059: "vitamin_d4_ug",
	1109: "vitamin_e_mg",
	1242: "vitamin_e_added_mg",
	1125: "beta_tocopherol_mg",
	1126: "gamma_tocopherol_mg",
	1127: "delta_tocopherol_mg",
	1128: "alpha_tocotrienol_mg",
	1129: "beta_tocotrienol_mg",
	1130: "gamma_tocotrienol_mg",
	1131: "delta_tocotrienol_mg",
	1185: "vitamin_k_ug",
	1184: "dihydrophylloquinone_ug",
	1183: "menaquinone_4_ug",
	1165: "thiamin_mg",
	1166: "riboflavin_mg",
	1175: "vitamin_b6_mg",
	1178: "vitamin_b12_ug",
	1167: "niacin_mg",
	1170: "pantothenic_acid_mg",
	1176: "biotin_ug",
	1177: "folate_ug",
	1186: "folic_acid_ug",
	1187: "folate_food_ug",
	1190: "folate_dfe_ug",
	1188: "folate_5_mthf_ug",
	1191: "folate_10_formyl_ug",
	1192: "folate_5_formyl_ug",
	1246: "vitamin_b12_added_ug",
	1180: "choline_mg",
	1194: "choline_free_mg",
	1195: "choline_phosphocholine_mg",
	1196: "choline_phosphatidylcholine_mg",
	1197: "choline_glycerophosphocholine_mg",
	1199: "choline_sphingomyelin_mg",
	1222: "alanine_g",
	1220: "arginine_g",
	1223: "aspartic_acid_g",
	1216: "cystine_g",
	1224: "glutamic_acid_g",
	1225: "glycine_g",
	1221: "histidine_g",
	1228: "hydroxyproline_g",
	1212: "isoleucine_g",
	1213: "leucine_g",
	1214: "lysine_g",
	1215: "methionine_g",
	1217: "phenylalanine_g",
	1226: "proline_g",
	1227: "serine_g",
	1211: "threonine_g",
	1210: "tryptophan_g",
	1218: "tyrosine_g",
	1219: "valine_g",
}

// USDANutrientPriority breaks ties when multiple USDA nutrient IDs map to the
// same field (higher wins; e.g., 1008 beats 2048 beats 2047 for calories_kcal).
var USDANutrientPriority = map[int]int{
	2047: 1,
	2048: 2,
	1008: 3,
}

// USDADatasetKeySources maps top-level FDC JSON envelope keys to source codes.
var USDADatasetKeySources = map[string]string{
	"SurveyFoods":     "usda_fndds",
	"FoundationFoods": "usda_foundation",
	"SRLegacyFoods":   "usda_sr_legacy",
	"BrandedFoods":    "usda_branded",
}

// USDADataTypeSources maps lowercased per-record dataType values to source codes.
var USDADataTypeSources = map[string]string{
	"survey (fndds)": "usda_fndds",
	"foundation":     "usda_foundation",
	"sr legacy":      "usda_sr_legacy",
	"branded":        "usda_branded",
}

var usdaUnspecifiedMeasures = map[string]bool{
	"":                       true,
	"undetermined":           true,
	"quantity not specified": true,
}

// USDAFoodRecord represents a single food entry from an FDC JSON export.
type USDAFoodRecord struct {
	FDCID         any                `json:"fdcId"`
	DataType      string             `json:"dataType"`
	Description   string             `json:"description"`
	BrandName     string             `json:"brandName"`
	GTINUPC       string             `json:"gtinUpc"`
	FoodNutrients []USDAFoodNutrient `json:"foodNutrients"`
	FoodPortions  []USDAFoodPortion  `json:"foodPortions"`
}

// USDAFoodNutrient represents a nutrient measurement inside an FDC food record.
type USDAFoodNutrient struct {
	NutrientID int               `json:"nutrientId"`
	Nutrient   *USDANutrientMeta `json:"nutrient"`
	Amount     *float64          `json:"amount"`
	Value      *float64          `json:"value"`
}

// USDANutrientMeta represents the nested nutrient object in SR Legacy / Foundation JSON.
type USDANutrientMeta struct {
	ID int `json:"id"`
}

// USDAFoodPortion represents a household portion measurement in an FDC record.
type USDAFoodPortion struct {
	GramWeight         *float64         `json:"gramWeight"`
	PortionDescription string           `json:"portionDescription"`
	Modifier           string           `json:"modifier"`
	Amount             *float64         `json:"amount"`
	MeasureUnit        *USDAMeasureUnit `json:"measureUnit"`
}

// USDAMeasureUnit represents the nested measureUnit object inside a portion.
type USDAMeasureUnit struct {
	Name string `json:"name"`
}

// USDAImportOptions configures USDA FoodData Central imports.
type USDAImportOptions struct {
	ImportOptions
	CSVDir string
	Source string
}

// USDASourceFor resolves a record's dataType to a registered USDA source code.
func USDASourceFor(dataType, defaultSource string) string {
	if defaultSource == "" {
		defaultSource = DefaultUSDASource
	}
	key := strings.ToLower(strings.TrimSpace(dataType))
	if src, ok := USDADataTypeSources[key]; ok {
		return src
	}
	return defaultSource
}

func usdaServingFromPortions(portions []USDAFoodPortion) (*float64, *string) {
	for _, p := range portions {
		if p.GramWeight == nil || *p.GramWeight == 0 {
			continue
		}
		if v := finiteFloatPtr(*p.GramWeight); v == nil {
			continue
		}
		text := strings.TrimSpace(p.PortionDescription)
		if usdaUnspecifiedMeasures[strings.ToLower(text)] {
			text = ""
		}
		if text == "" {
			measure := strings.TrimSpace(p.Modifier)
			if usdaUnspecifiedMeasures[strings.ToLower(measure)] && p.MeasureUnit != nil {
				measure = strings.TrimSpace(p.MeasureUnit.Name)
			}
			if usdaUnspecifiedMeasures[strings.ToLower(measure)] {
				continue
			}
			if p.Amount != nil && *p.Amount != 0 {
				text = strings.TrimSpace(fmt.Sprintf("%g %s", *p.Amount, measure))
			} else {
				text = measure
			}
		}
		grams := *p.GramWeight
		return &grams, StrPtr(text)
	}
	return nil, nil
}

func formatFDCID(raw any) string {
	if raw == nil {
		return ""
	}
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatInt(int64(v), 10)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case json.Number:
		return strings.TrimSpace(v.String())
	default:
		return strings.TrimSpace(fmt.Sprint(raw))
	}
}

// NormalizeUSDAFood converts an FDC JSON record into a model.FoodCreate.
func NormalizeUSDAFood(raw *USDAFoodRecord, sourceOverride string) model.FoodCreate {
	var nutrients model.NutrientsPer100
	priorities := make(map[string]int)

	for _, fn := range raw.FoodNutrients {
		nid := fn.NutrientID
		if nid == 0 && fn.Nutrient != nil {
			nid = fn.Nutrient.ID
		}
		field, ok := USDANutrientMap[nid]
		if !ok {
			continue
		}
		val := fn.Amount
		if val == nil {
			val = fn.Value
		}
		if val == nil {
			continue
		}
		priority := USDANutrientPriority[nid]
		prev, seen := priorities[field]
		if !seen || priority >= prev {
			if nutrients.Set(field, val) {
				priorities[field] = priority
			}
		}
	}

	servingGrams, servingText := usdaServingFromPortions(raw.FoodPortions)
	var servingUnit *string
	if servingGrams != nil {
		servingUnit = StrPtr("g")
	}

	src := sourceOverride
	if src == "" {
		src = USDASourceFor(raw.DataType, DefaultUSDASource)
	}

	return model.FoodCreate{
		Source:          src,
		SourceCode:      StrPtr(formatFDCID(raw.FDCID)),
		Name:            raw.Description,
		Brand:           StrPtr(raw.BrandName),
		Barcode:         StrPtr(raw.GTINUPC),
		ServingQuantity: servingGrams,
		ServingUnit:     servingUnit,
		ServingSizeText: servingText,
		BaseQuantity:    FloatPtr(100),
		BaseUnit:        "g",
		Nutrients:       nutrients,
	}
}

// ImportUSDA imports USDA FoodData Central data from a JSON file, a ZIP archive
// containing FDC JSON (or CSV) files, or a directory containing JSON/CSV files.
func ImportUSDA(ctx context.Context, conn *sql.DB, path string, opts USDAImportOptions) (ImportStats, error) {
	var stats ImportStats
	info, err := os.Stat(path)
	if err != nil {
		return stats, fmt.Errorf("stat USDA path %s: %w", path, err)
	}

	upserter, err := NewFoodUpserter(ctx, conn, opts.ImportOptions)
	if err != nil {
		return stats, err
	}
	committed := false
	defer func() {
		if !committed {
			upserter.Abort(ctx)
		}
	}()

	importedIDs := make(map[string]struct{})
	detectedSource := opts.Source

	switch {
	case info.IsDir():
		src, err := importUSDADirectory(ctx, path, opts.Source, upserter, importedIDs, &stats)
		if err != nil {
			return stats, err
		}
		if detectedSource == "" {
			detectedSource = src
		}
	case strings.EqualFold(filepath.Ext(path), ".zip"):
		src, err := importUSDAZip(ctx, path, opts.Source, upserter, importedIDs, &stats)
		if err != nil {
			return stats, err
		}
		if detectedSource == "" {
			detectedSource = src
		}
	default:
		f, err := os.Open(path)
		if err != nil {
			return stats, fmt.Errorf("open USDA JSON %s: %w", path, err)
		}
		src, streamErr := streamUSDAJSON(ctx, f, opts.Source, upserter, importedIDs, &stats, opts.Progress)
		closeErr := f.Close()
		if streamErr != nil {
			return stats, streamErr
		}
		if closeErr != nil {
			return stats, fmt.Errorf("close USDA JSON %s: %w", path, closeErr)
		}
		if detectedSource == "" {
			detectedSource = src
		}
	}

	if opts.CSVDir != "" {
		fallbackSource := detectedSource
		if fallbackSource == "" {
			fallbackSource = DefaultUSDASource
		}
		fallbackFoods, err := loadUSDACSVFallback(opts.CSVDir, importedIDs, fallbackSource)
		if err != nil {
			return stats, err
		}
		for i := range fallbackFoods {
			if err := ctx.Err(); err != nil {
				return stats, err
			}
			_, updated, err := upserter.Upsert(ctx, &fallbackFoods[i])
			if err != nil {
				return stats, err
			}
			stats.recordWrite(fallbackFoods[i].Source, updated)
			stats.FallbackAdded++
		}
	}

	if err := upserter.Close(ctx); err != nil {
		return stats, err
	}
	committed = true
	return stats, nil
}

func importUSDADirectory(
	ctx context.Context,
	dir string,
	sourceOverride string,
	upserter *FoodUpserter,
	importedIDs map[string]struct{},
	stats *ImportStats,
) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read USDA directory %s: %w", dir, err)
	}
	var jsonFiles []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Ext(e.Name()), ".json") {
			jsonFiles = append(jsonFiles, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(jsonFiles)

	detectedSource := sourceOverride
	if len(jsonFiles) > 0 {
		for _, jf := range jsonFiles {
			f, err := os.Open(jf)
			if err != nil {
				return "", fmt.Errorf("open USDA JSON %s: %w", jf, err)
			}
			src, streamErr := streamUSDAJSON(ctx, f, sourceOverride, upserter, importedIDs, stats, nil)
			closeErr := f.Close()
			if streamErr != nil {
				return "", streamErr
			}
			if closeErr != nil {
				return "", fmt.Errorf("close USDA JSON %s: %w", jf, closeErr)
			}
			if detectedSource == "" {
				detectedSource = src
			}
		}
		return detectedSource, nil
	}

	// No JSON files found — try importing directly as a USDA CSV bundle.
	csvSource := sourceOverride
	if csvSource == "" {
		csvSource = DefaultUSDASource
	}
	foods, err := loadUSDACSVBundle(dir, csvSource)
	if err != nil {
		return "", err
	}
	for i := range foods {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		_, updated, err := upserter.Upsert(ctx, &foods[i])
		if err != nil {
			return "", err
		}
		if foods[i].SourceCode != nil {
			importedIDs[*foods[i].SourceCode] = struct{}{}
		}
		stats.recordWrite(foods[i].Source, updated)
	}
	return csvSource, nil
}

func importUSDAZip(
	ctx context.Context,
	zipPath string,
	sourceOverride string,
	upserter *FoodUpserter,
	importedIDs map[string]struct{},
	stats *ImportStats,
) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("open USDA zip %s: %w", zipPath, err)
	}
	defer func() { _ = zr.Close() }()

	detectedSource := sourceOverride
	foundJSON := false
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(zf.Name)
		if strings.HasPrefix(base, "._") || strings.Contains(zf.Name, "__MACOSX/") {
			continue
		}
		if !strings.EqualFold(filepath.Ext(base), ".json") {
			continue
		}
		foundJSON = true
		rc, err := zf.Open()
		if err != nil {
			return "", fmt.Errorf("open %s in zip %s: %w", zf.Name, zipPath, err)
		}
		src, streamErr := streamUSDAJSON(ctx, rc, sourceOverride, upserter, importedIDs, stats, nil)
		closeErr := rc.Close()
		if streamErr != nil {
			return "", streamErr
		}
		if closeErr != nil {
			return "", fmt.Errorf("close %s in zip %s: %w", zf.Name, zipPath, closeErr)
		}
		if detectedSource == "" {
			detectedSource = src
		}
	}
	if !foundJSON {
		return "", fmt.Errorf("USDA zip %s contains no JSON files", zipPath)
	}
	return detectedSource, nil
}

// streamUSDAJSON streams foods from either a top-level JSON array or an FDC
// envelope object ({"SurveyFoods": [...]}, {"FoundationFoods": [...]}, etc.).
func streamUSDAJSON(
	ctx context.Context,
	r io.Reader,
	sourceOverride string,
	upserter *FoodUpserter,
	importedIDs map[string]struct{},
	stats *ImportStats,
	progress func(ImportStats),
) (string, error) {
	dec := json.NewDecoder(bufio.NewReaderSize(r, 64*1024))
	dec.UseNumber()

	tok, err := dec.Token()
	if err != nil {
		return "", fmt.Errorf("read USDA JSON root token: %w", err)
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return "", fmt.Errorf("expected USDA JSON array or object, got %T", tok)
	}

	datasetSource := sourceOverride
	switch delim {
	case '[':
		if err := decodeUSDAArray(ctx, dec, datasetSource, upserter, importedIDs, stats, progress); err != nil {
			return "", err
		}
		return datasetSource, nil

	case '{':
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return "", fmt.Errorf("read USDA JSON key: %w", err)
			}
			key, ok := keyTok.(string)
			if !ok {
				return "", fmt.Errorf("expected string key in USDA JSON, got %T", keyTok)
			}
			detected, known := USDADatasetKeySources[key]
			if !known {
				var discard json.RawMessage
				if err := dec.Decode(&discard); err != nil {
					return "", fmt.Errorf("skip unknown USDA key %q: %w", key, err)
				}
				continue
			}
			if datasetSource == "" {
				datasetSource = detected
			}
			arrTok, err := dec.Token()
			if err != nil {
				return "", fmt.Errorf("read USDA %s array start: %w", key, err)
			}
			arrDelim, ok := arrTok.(json.Delim)
			if !ok || arrDelim != '[' {
				return "", fmt.Errorf("expected array for USDA key %q", key)
			}
			if err := decodeUSDAArray(ctx, dec, datasetSource, upserter, importedIDs, stats, progress); err != nil {
				return "", err
			}
		}
		// Consume closing '}'.
		if _, err := dec.Token(); err != nil {
			return "", fmt.Errorf("read USDA JSON closing brace: %w", err)
		}
		return datasetSource, nil

	default:
		return "", fmt.Errorf("unexpected USDA JSON delimiter %q", delim)
	}
}

func decodeUSDAArray(
	ctx context.Context,
	dec *json.Decoder,
	datasetSource string,
	upserter *FoodUpserter,
	importedIDs map[string]struct{},
	stats *ImportStats,
	progress func(ImportStats),
) error {
	for dec.More() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return fmt.Errorf("decode USDA food element: %w", err)
		}
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "" || trimmed == "null" || !strings.HasPrefix(trimmed, "{") {
			stats.Skipped++
			continue
		}
		var rec USDAFoodRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			stats.Skipped++
			continue
		}
		food := NormalizeUSDAFood(&rec, datasetSource)
		if strings.TrimSpace(food.Name) == "" {
			stats.Skipped++
			continue
		}
		_, updated, err := upserter.Upsert(ctx, &food)
		if err != nil {
			return err
		}
		if food.SourceCode != nil {
			importedIDs[*food.SourceCode] = struct{}{}
		}
		stats.recordWrite(food.Source, updated)
		if progress != nil && stats.TotalWritten()%1000 == 0 {
			progress(*stats)
		}
	}
	// Consume closing ']'.
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("read USDA array closing bracket: %w", err)
	}
	return nil
}

func loadUSDACSVFallback(csvDir string, importedIDs map[string]struct{}, source string) ([]model.FoodCreate, error) {
	required := []string{"food.csv", "foundation_food.csv", "food_nutrient.csv"}
	var missing []string
	for _, name := range required {
		info, err := os.Stat(filepath.Join(csvDir, name))
		if err != nil || info.IsDir() {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("USDA CSV directory is missing required files: %s", strings.Join(missing, ", "))
	}

	fallbackIDs := make(map[string]struct{})
	if err := readCSVRows(filepath.Join(csvDir, "foundation_food.csv"), func(row map[string]string) error {
		id := strings.TrimSpace(row["fdc_id"])
		if id != "" {
			if _, already := importedIDs[id]; !already {
				fallbackIDs[id] = struct{}{}
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	if len(fallbackIDs) == 0 {
		return nil, nil
	}

	foods := make(map[string]*model.FoodCreate, len(fallbackIDs))
	var order []string
	if err := readCSVRows(filepath.Join(csvDir, "food.csv"), func(row map[string]string) error {
		id := strings.TrimSpace(row["fdc_id"])
		if _, wanted := fallbackIDs[id]; !wanted {
			return nil
		}
		f := model.FoodCreate{
			Source:       source,
			SourceCode:   StrPtr(id),
			Name:         row["description"],
			BaseQuantity: FloatPtr(100),
			BaseUnit:     "g",
		}
		foods[id] = &f
		order = append(order, id)
		return nil
	}); err != nil {
		return nil, err
	}

	var missingIDs []string
	for id := range fallbackIDs {
		if _, found := foods[id]; !found {
			missingIDs = append(missingIDs, id)
		}
	}
	if len(missingIDs) > 0 {
		sort.Strings(missingIDs)
		return nil, fmt.Errorf("USDA food.csv is missing fallback food IDs: %s", strings.Join(missingIDs, ", "))
	}

	if err := populateUSDACSVNutrients(filepath.Join(csvDir, "food_nutrient.csv"), foods); err != nil {
		return nil, err
	}

	out := make([]model.FoodCreate, 0, len(order))
	for _, id := range order {
		out = append(out, *foods[id])
	}
	return out, nil
}

func loadUSDACSVBundle(csvDir, source string) ([]model.FoodCreate, error) {
	for _, name := range []string{"food.csv", "food_nutrient.csv"} {
		info, err := os.Stat(filepath.Join(csvDir, name))
		if err != nil || info.IsDir() {
			return nil, fmt.Errorf("USDA directory %s has no JSON files and is missing %s", csvDir, name)
		}
	}

	foods := make(map[string]*model.FoodCreate)
	var order []string
	if err := readCSVRows(filepath.Join(csvDir, "food.csv"), func(row map[string]string) error {
		id := strings.TrimSpace(row["fdc_id"])
		name := strings.TrimSpace(row["description"])
		if id == "" || name == "" {
			return nil
		}
		rowSource := source
		if rowSource == DefaultUSDASource {
			dt := strings.ToLower(strings.TrimSpace(row["data_type"]))
			switch dt {
			case "foundation_food":
				rowSource = "usda_foundation"
			case "sr_legacy_food":
				rowSource = "usda_sr_legacy"
			case "survey_fndds_food":
				rowSource = "usda_fndds"
			case "branded_food":
				rowSource = "usda_branded"
			}
		}
		f := model.FoodCreate{
			Source:       rowSource,
			SourceCode:   StrPtr(id),
			Name:         name,
			BaseQuantity: FloatPtr(100),
			BaseUnit:     "g",
		}
		foods[id] = &f
		order = append(order, id)
		return nil
	}); err != nil {
		return nil, err
	}

	if err := populateUSDACSVNutrients(filepath.Join(csvDir, "food_nutrient.csv"), foods); err != nil {
		return nil, err
	}

	out := make([]model.FoodCreate, 0, len(order))
	for _, id := range order {
		out = append(out, *foods[id])
	}
	return out, nil
}

func populateUSDACSVNutrients(nutrientCSVPath string, foods map[string]*model.FoodCreate) error {
	priorities := make(map[string]map[string]int, len(foods))
	return readCSVRows(nutrientCSVPath, func(row map[string]string) error {
		fdcID := strings.TrimSpace(row["fdc_id"])
		food, ok := foods[fdcID]
		if !ok {
			return nil
		}
		nidStr := strings.TrimSpace(row["nutrient_id"])
		nid, parseErr := strconv.Atoi(nidStr)
		if parseErr != nil {
			return nil //nolint:nilerr // skip non-numeric nutrient_id rows
		}
		field, ok := USDANutrientMap[nid]
		if !ok {
			return nil
		}
		amountStr := strings.TrimSpace(row["amount"])
		if amountStr == "" {
			return nil
		}
		val := ParseStrictFloat(amountStr)
		if val == nil {
			return nil
		}
		priority := USDANutrientPriority[nid]
		pm := priorities[fdcID]
		if pm == nil {
			pm = make(map[string]int)
			priorities[fdcID] = pm
		}
		prev, seen := pm[field]
		if !seen || priority >= prev {
			if food.Nutrients.Set(field, val) {
				pm[field] = priority
			}
		}
		return nil
	})
}

func readCSVRows(path string, fn func(row map[string]string) error) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open CSV %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	r := csv.NewReader(bufio.NewReaderSize(f, 64*1024))
	r.FieldsPerRecord = -1

	header, err := r.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("read CSV header %s: %w", path, err)
	}
	for i := range header {
		header[i] = strings.TrimSpace(trimBOM(header[i]))
	}

	rowMap := make(map[string]string, len(header))
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read CSV row %s: %w", path, err)
		}
		clear(rowMap)
		for i, col := range header {
			if i < len(rec) {
				rowMap[col] = rec[i]
			} else {
				rowMap[col] = ""
			}
		}
		if err := fn(rowMap); err != nil {
			return err
		}
	}
}

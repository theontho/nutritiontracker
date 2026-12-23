package provider

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/parquet-go/parquet-go"

	"github.com/theontho/nutritiontracker/internal/model"
)

const (
	// OFFSource is the registered food source code for Open Food Facts.
	OFFSource = "open_food_facts"

	// OFFAPIBaseURL is the default live Open Food Facts product API base URL.
	OFFAPIBaseURL = "https://world.openfoodfacts.org/api/v2/product"

	offHTTPTimeout = 5 * time.Second
)

// OFFNutrientSpec defines how an Open Food Facts nutriment maps to a canonical field.
type OFFNutrientSpec struct {
	SourceKeys  []string
	DefaultUnit string
	TargetUnit  string
}

// OFFNutrientMap maps canonical nutrient column names to OFF nutriment keys and units.
var OFFNutrientMap = map[string]OFFNutrientSpec{
	"water_g":                {[]string{"water"}, "g", "g"},
	"alcohol_g":              {[]string{"alcohol"}, "g", "g"},
	"calories_kcal":          {[]string{"energy-kcal"}, "kcal", "kcal"},
	"protein_g":              {[]string{"proteins"}, "g", "g"},
	"carbs_g":                {[]string{"carbohydrates"}, "g", "g"},
	"starch_g":               {[]string{"starch"}, "g", "g"},
	"fat_g":                  {[]string{"fat"}, "g", "g"},
	"sugar_g":                {[]string{"sugars"}, "g", "g"},
	"fructose_g":             {[]string{"fructose"}, "g", "g"},
	"glucose_g":              {[]string{"glucose"}, "g", "g"},
	"lactose_g":              {[]string{"lactose"}, "g", "g"},
	"maltose_g":              {[]string{"maltose"}, "g", "g"},
	"sucrose_g":              {[]string{"sucrose"}, "g", "g"},
	"sugar_alcohol_g":        {[]string{"polyols", "sugar-alcohol"}, "g", "g"},
	"added_sugar_g":          {[]string{"added-sugars"}, "g", "g"},
	"saturated_fat_g":        {[]string{"saturated-fat"}, "g", "g"},
	"trans_fat_g":            {[]string{"trans-fat"}, "g", "g"},
	"monounsaturated_fat_g":  {[]string{"monounsaturated-fat"}, "g", "g"},
	"polyunsaturated_fat_g":  {[]string{"polyunsaturated-fat"}, "g", "g"},
	"omega_3_g":              {[]string{"omega-3-fat"}, "g", "g"},
	"alpha_linolenic_acid_g": {[]string{"alpha-linolenic-acid"}, "g", "g"},
	"dha_g":                  {[]string{"docosahexaenoic-acid", "dha"}, "g", "g"},
	"epa_g":                  {[]string{"eicosapentaenoic-acid", "epa"}, "g", "g"},
	"omega_6_g":              {[]string{"omega-6-fat"}, "g", "g"},
	"arachidonic_acid_g":     {[]string{"arachidonic-acid"}, "g", "g"},
	"linoleic_acid_g":        {[]string{"linoleic-acid"}, "g", "g"},
	"fiber_g":                {[]string{"fiber"}, "g", "g"},
	"cholesterol_mg":         {[]string{"cholesterol"}, "g", "mg"},
	"caffeine_mg":            {[]string{"caffeine"}, "g", "mg"},
	"sodium_mg":              {[]string{"sodium"}, "g", "mg"},
	"potassium_mg":           {[]string{"potassium"}, "g", "mg"},
	"calcium_mg":             {[]string{"calcium"}, "g", "mg"},
	"iron_mg":                {[]string{"iron"}, "g", "mg"},
	"magnesium_mg":           {[]string{"magnesium"}, "g", "mg"},
	"zinc_mg":                {[]string{"zinc"}, "g", "mg"},
	"phosphorus_mg":          {[]string{"phosphorus"}, "g", "mg"},
	"copper_mg":              {[]string{"copper"}, "g", "mg"},
	"manganese_mg":           {[]string{"manganese"}, "g", "mg"},
	"selenium_ug":            {[]string{"selenium"}, "g", "ug"},
	"chromium_ug":            {[]string{"chromium"}, "g", "ug"},
	"fluoride_ug":            {[]string{"fluoride"}, "g", "ug"},
	"iodine_ug":              {[]string{"iodine"}, "g", "ug"},
	"molybdenum_ug":          {[]string{"molybdenum"}, "g", "ug"},
	"vitamin_a_ug":           {[]string{"vitamin-a"}, "g", "ug"},
	"retinol_ug":             {[]string{"retinol"}, "g", "ug"},
	"beta_carotene_ug":       {[]string{"beta-carotene"}, "g", "ug"},
	"alpha_carotene_ug":      {[]string{"alpha-carotene"}, "g", "ug"},
	"beta_cryptoxanthin_ug":  {[]string{"beta-cryptoxanthin"}, "g", "ug"},
	"lycopene_ug":            {[]string{"lycopene"}, "g", "ug"},
	"lutein_zeaxanthin_ug":   {[]string{"lutein-zeaxanthin"}, "g", "ug"},
	"vitamin_c_mg":           {[]string{"vitamin-c"}, "g", "mg"},
	"vitamin_d_ug":           {[]string{"vitamin-d"}, "g", "ug"},
	"vitamin_d2_ug":          {[]string{"vitamin-d2"}, "g", "ug"},
	"vitamin_d3_ug":          {[]string{"vitamin-d3"}, "g", "ug"},
	"vitamin_e_mg":           {[]string{"vitamin-e"}, "g", "mg"},
	"beta_tocopherol_mg":     {[]string{"beta-tocopherol"}, "g", "mg"},
	"gamma_tocopherol_mg":    {[]string{"gamma-tocopherol"}, "g", "mg"},
	"delta_tocopherol_mg":    {[]string{"delta-tocopherol"}, "g", "mg"},
	"alpha_tocotrienol_mg":   {[]string{"alpha-tocotrienol"}, "g", "mg"},
	"beta_tocotrienol_mg":    {[]string{"beta-tocotrienol"}, "g", "mg"},
	"gamma_tocotrienol_mg":   {[]string{"gamma-tocotrienol"}, "g", "mg"},
	"delta_tocotrienol_mg":   {[]string{"delta-tocotrienol"}, "g", "mg"},
	"vitamin_k_ug":           {[]string{"vitamin-k"}, "g", "ug"},
	"menaquinone_7_ug":       {[]string{"menaquinone-7", "vitamin-k2-mk-7", "vitamin-k2-mk7"}, "g", "ug"},
	"thiamin_mg":             {[]string{"vitamin-b1"}, "g", "mg"},
	"riboflavin_mg":          {[]string{"vitamin-b2"}, "g", "mg"},
	"vitamin_b6_mg":          {[]string{"vitamin-b6"}, "g", "mg"},
	"vitamin_b12_ug":         {[]string{"vitamin-b12"}, "g", "ug"},
	"niacin_mg":              {[]string{"vitamin-pp", "niacin"}, "g", "mg"},
	"pantothenic_acid_mg":    {[]string{"pantothenic-acid"}, "g", "mg"},
	"biotin_ug":              {[]string{"biotin"}, "g", "ug"},
	"folate_ug":              {[]string{"folates"}, "g", "ug"},
	"folic_acid_ug":          {[]string{"vitamin-b9"}, "g", "ug"},
	"folate_food_ug":         {[]string{"folate-food"}, "g", "ug"},
	"folate_dfe_ug":          {[]string{"folate-dfe"}, "g", "ug"},
	"vitamin_b12_added_ug":   {[]string{"vitamin-b12-added"}, "g", "ug"},
	"choline_mg":             {[]string{"choline"}, "g", "mg"},
}

var offParquetColumnSet = map[string]bool{
	"code":                      true,
	"product_name":              true,
	"brands":                    true,
	"allergens_tags":            true,
	"ingredients_analysis_tags": true,
	"categories_tags":           true,
	"labels_tags":               true,
	"countries_tags":            true,
	"ingredients_text":          true,
	"nutriscore_grade":          true,
	"nova_group":                true,
	"product_quantity":          true,
	"product_quantity_unit":     true,
	"serving_quantity":          true,
	"serving_size":              true,
	"nutriments":                true,
}

// OFFImportOptions configures Open Food Facts imports.
type OFFImportOptions struct {
	ImportOptions
	Country string
}

func offNutrientValue(nutriments map[string]any, spec OFFNutrientSpec) *float64 {
	for _, key := range spec.SourceKeys {
		rawVal, exists := nutriments[key+"_100g"]
		if !exists || rawVal == nil {
			continue
		}
		parsed := ParseNumeric(rawVal)
		if parsed == nil {
			return nil
		}
		srcUnit := spec.DefaultUnit
		if rawUnit, ok := nutriments[key+"_unit"]; ok && rawUnit != nil {
			if uStr, ok := rawUnit.(string); ok {
				if norm := NormalizeUnitString(uStr); norm != "" {
					srcUnit = norm
				}
			}
		}
		converted, err := ConvertMassUnit(*parsed, srcUnit, spec.TargetUnit)
		if err != nil {
			return nil
		}
		return finiteFloatPtr(converted)
	}
	return nil
}

func mapString(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch s := v.(type) {
	case string:
		return s
	case []byte:
		return string(s)
	default:
		return fmt.Sprint(s)
	}
}

func mapStringSlice(m map[string]any, key string) []string {
	v, ok := m[key]
	if !ok || v == nil {
		return []string{}
	}
	switch s := v.(type) {
	case []string:
		out := make([]string, len(s))
		copy(out, s)
		return out
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if item == nil {
				continue
			}
			switch elem := item.(type) {
			case string:
				out = append(out, elem)
			case []byte:
				out = append(out, string(elem))
			default:
				out = append(out, fmt.Sprint(elem))
			}
		}
		return out
	default:
		return []string{}
	}
}

func mapIntPtr(m map[string]any, key string) *int {
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	switch n := v.(type) {
	case int:
		return IntPtr(n)
	case int32:
		return IntPtr(int(n))
	case int64:
		return IntPtr(int(n))
	case float64:
		return IntPtr(int(n))
	case float32:
		return IntPtr(int(n))
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return IntPtr(int(i))
		}
		if f, err := n.Float64(); err == nil {
			return IntPtr(int(f))
		}
		return nil
	default:
		if f := ParseNumeric(v); f != nil {
			return IntPtr(int(*f))
		}
		return nil
	}
}

// NormalizeOFFFood converts an Open Food Facts product map into model.FoodCreate.
func NormalizeOFFFood(raw map[string]any) model.FoodCreate {
	nutriments, _ := raw["nutriments"].(map[string]any)

	var nutrients model.NutrientsPer100
	if nutriments != nil {
		for field, spec := range OFFNutrientMap {
			if val := offNutrientValue(nutriments, spec); val != nil {
				nutrients.Set(field, val)
			}
		}
	}

	code := mapString(raw, "code")
	return model.FoodCreate{
		Source:              OFFSource,
		SourceCode:          StrPtr(code),
		Name:                mapString(raw, "product_name"),
		Brand:               StrPtr(mapString(raw, "brands")),
		Barcode:             StrPtr(code),
		ImageURL:            StrPtr(mapString(raw, "image_url")),
		ServingQuantity:     ParseNumeric(raw["serving_quantity"]),
		ServingUnit:         StrPtr("g"),
		ServingSizeText:     StrPtr(mapString(raw, "serving_size")),
		IngredientsText:     StrPtr(mapString(raw, "ingredients_text")),
		AllergensTags:       mapStringSlice(raw, "allergens_tags"),
		DietaryTags:         mapStringSlice(raw, "ingredients_analysis_tags"),
		CategoriesTags:      mapStringSlice(raw, "categories_tags"),
		LabelsTags:          mapStringSlice(raw, "labels_tags"),
		CountriesTags:       mapStringSlice(raw, "countries_tags"),
		NutriscoreGrade:     StrPtr(mapString(raw, "nutriscore_grade")),
		NovaGroup:           mapIntPtr(raw, "nova_group"),
		ProductQuantity:     ParseNumeric(raw["product_quantity"]),
		ProductQuantityUnit: StrPtr(mapString(raw, "product_quantity_unit")),
		BaseQuantity:        FloatPtr(100),
		BaseUnit:            "g",
		Nutrients:           nutrients,
	}
}

func offLocalizedText(raw any) string {
	if raw == nil {
		return ""
	}
	if s, ok := raw.(string); ok {
		return strings.TrimSpace(s)
	}
	if b, ok := raw.([]byte); ok {
		return strings.TrimSpace(string(b))
	}

	var entries []map[string]any
	switch items := raw.(type) {
	case []map[string]any:
		entries = items
	case []any:
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				entries = append(entries, m)
			}
		}
	default:
		return ""
	}

	if len(entries) == 0 {
		return ""
	}
	for _, preferred := range []string{"main", "en"} {
		for _, entry := range entries {
			if mapString(entry, "lang") == preferred {
				if text := strings.TrimSpace(mapString(entry, "text")); text != "" {
					return text
				}
			}
		}
	}
	for _, entry := range entries {
		if text := strings.TrimSpace(mapString(entry, "text")); text != "" {
			return text
		}
	}
	return ""
}

// ParquetRowToOFFProduct converts a row decoded from an Open Food Facts Parquet
// file into the flat product structure accepted by NormalizeOFFFood.
func ParquetRowToOFFProduct(row map[string]any) map[string]any {
	nutriments := make(map[string]any)
	switch list := row["nutriments"].(type) {
	case []map[string]any:
		for _, n := range list {
			addParquetNutriment(nutriments, n)
		}
	case []any:
		for _, item := range list {
			if n, ok := item.(map[string]any); ok {
				addParquetNutriment(nutriments, n)
			}
		}
	}

	return map[string]any{
		"code":                      mapString(row, "code"),
		"product_name":              offLocalizedText(row["product_name"]),
		"brands":                    row["brands"],
		"allergens_tags":            mapStringSlice(row, "allergens_tags"),
		"ingredients_analysis_tags": mapStringSlice(row, "ingredients_analysis_tags"),
		"categories_tags":           mapStringSlice(row, "categories_tags"),
		"labels_tags":               mapStringSlice(row, "labels_tags"),
		"countries_tags":            mapStringSlice(row, "countries_tags"),
		"ingredients_text":          offLocalizedText(row["ingredients_text"]),
		"nutriscore_grade":          row["nutriscore_grade"],
		"nova_group":                row["nova_group"],
		"product_quantity":          row["product_quantity"],
		"product_quantity_unit":     row["product_quantity_unit"],
		"serving_quantity":          row["serving_quantity"],
		"serving_size":              row["serving_size"],
		"nutriments":                nutriments,
	}
}

func addParquetNutriment(dst, nutrient map[string]any) {
	name := mapString(nutrient, "name")
	if name == "" {
		return
	}
	// Only carry over `100g`: OFF Parquet `unit` describes contributor-entered
	// `value`/`serving`, whereas `100g` is already normalized to grams/kcal.
	if val, exists := nutrient["100g"]; exists && val != nil {
		dst[name+"_100g"] = val
	}
}

// ImportOFF dispatches to ImportOFFParquet or ImportOFFJSONL based on file extension.
func ImportOFF(ctx context.Context, conn *sql.DB, filePath string, opts OFFImportOptions) (ImportStats, error) {
	if strings.EqualFold(filepath.Ext(filePath), ".parquet") {
		return ImportOFFParquet(ctx, conn, filePath, opts)
	}
	return ImportOFFJSONL(ctx, conn, filePath, opts)
}

// ImportOFFJSONL imports Open Food Facts products from a plain JSONL or .jsonl.gz file.
func ImportOFFJSONL(ctx context.Context, conn *sql.DB, filePath string, opts OFFImportOptions) (ImportStats, error) {
	var stats ImportStats

	f, err := os.Open(filePath)
	if err != nil {
		return stats, fmt.Errorf("open OFF JSONL %s: %w", filePath, err)
	}
	defer func() { _ = f.Close() }()

	var reader io.Reader = f
	if strings.HasSuffix(strings.ToLower(filePath), ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return stats, fmt.Errorf("open OFF gzip %s: %w", filePath, err)
		}
		defer func() { _ = gz.Close() }()
		reader = gz
	}

	importOpts := opts.ImportOptions
	if importOpts.BatchSize <= 0 {
		importOpts.BatchSize = 5000
	}
	upserter, err := NewFoodUpserter(ctx, conn, importOpts)
	if err != nil {
		return stats, err
	}
	committed := false
	defer func() {
		if !committed {
			upserter.Abort(ctx)
		}
	}()

	br := bufio.NewReaderSize(reader, 256*1024)
	for {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		line, readErr := br.ReadBytes('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return stats, fmt.Errorf("read OFF JSONL %s: %w", filePath, readErr)
		}

		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var raw map[string]any
			dec := json.NewDecoder(bytes.NewReader(trimmed))
			dec.UseNumber()
			if err := dec.Decode(&raw); err != nil || raw == nil {
				stats.Skipped++
			} else if strings.TrimSpace(mapString(raw, "product_name")) == "" {
				stats.Skipped++
			} else if opts.Country != "" && !slices.Contains(mapStringSlice(raw, "countries_tags"), opts.Country) {
				stats.Skipped++
			} else {
				food := NormalizeOFFFood(raw)
				_, updated, err := upserter.Upsert(ctx, &food)
				if err != nil {
					return stats, err
				}
				stats.recordWrite(food.Source, updated)
				if opts.Progress != nil && stats.TotalWritten()%5000 == 0 {
					opts.Progress(stats)
				}
			}
		}

		if errors.Is(readErr, io.EOF) {
			break
		}
	}

	if err := upserter.Close(ctx); err != nil {
		return stats, err
	}
	committed = true
	return stats, nil
}

// ImportOFFParquet imports Open Food Facts products from a Parquet file.
func ImportOFFParquet(ctx context.Context, conn *sql.DB, filePath string, opts OFFImportOptions) (ImportStats, error) {
	var stats ImportStats

	f, err := os.Open(filePath)
	if err != nil {
		return stats, fmt.Errorf("open OFF Parquet %s: %w", filePath, err)
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return stats, fmt.Errorf("stat OFF Parquet %s: %w", filePath, err)
	}

	pf, err := parquet.OpenFile(f, info.Size())
	if err != nil {
		return stats, fmt.Errorf("open parquet metadata %s: %w", filePath, err)
	}

	projected := make(parquet.Group)
	for _, field := range pf.Schema().Fields() {
		if offParquetColumnSet[field.Name()] {
			projected[field.Name()] = field
		}
	}
	if len(projected) == 0 {
		return stats, nil
	}

	projSchema := parquet.NewSchema("off_projected", projected)
	reader := parquet.NewGenericReader[map[string]any](pf, projSchema)
	defer func() { _ = reader.Close() }()

	importOpts := opts.ImportOptions
	if importOpts.BatchSize <= 0 {
		importOpts.BatchSize = 5000
	}
	upserter, err := NewFoodUpserter(ctx, conn, importOpts)
	if err != nil {
		return stats, err
	}
	committed := false
	defer func() {
		if !committed {
			upserter.Abort(ctx)
		}
	}()

	buf := make([]map[string]any, 1024)
	for {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		for i := range buf {
			buf[i] = nil
		}
		n, readErr := reader.Read(buf)
		for i := range n {
			row := buf[i]
			if opts.Country != "" && !slices.Contains(mapStringSlice(row, "countries_tags"), opts.Country) {
				stats.Skipped++
				continue
			}
			product := ParquetRowToOFFProduct(row)
			if strings.TrimSpace(mapString(product, "product_name")) == "" {
				stats.Skipped++
				continue
			}
			food := NormalizeOFFFood(product)
			_, updated, err := upserter.Upsert(ctx, &food)
			if err != nil {
				return stats, err
			}
			stats.recordWrite(food.Source, updated)
			if opts.Progress != nil && stats.TotalWritten()%5000 == 0 {
				opts.Progress(stats)
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return stats, fmt.Errorf("read OFF Parquet %s: %w", filePath, readErr)
		}
	}

	if err := upserter.Close(ctx); err != nil {
		return stats, err
	}
	committed = true
	return stats, nil
}

// FetchOFFByBarcode fetches a single product from the live Open Food Facts API.
// Returns (nil, nil) if the product is not found or has no usable nutrient data.
func FetchOFFByBarcode(ctx context.Context, client *http.Client, barcode string) (*model.FoodCreate, error) {
	return fetchOFFByBarcodeFromURL(ctx, client, OFFAPIBaseURL, barcode)
}

func fetchOFFByBarcodeFromURL(ctx context.Context, client *http.Client, baseURL, barcode string) (*model.FoodCreate, error) {
	if client == nil {
		client = &http.Client{Timeout: offHTTPTimeout}
	}
	endpoint := fmt.Sprintf("%s/%s.json", strings.TrimRight(baseURL, "/"), url.PathEscape(barcode))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build OFF request: %w", err)
	}
	req.Header.Set("User-Agent", "NutritionTracker/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch OFF barcode %s: %w", barcode, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}

	var payload struct {
		Status  int            `json:"status"`
		Product map[string]any `json:"product"`
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		return nil, nil
	}
	if payload.Status != 1 || payload.Product == nil {
		return nil, nil
	}
	if strings.TrimSpace(mapString(payload.Product, "product_name")) == "" {
		return nil, nil
	}

	food := NormalizeOFFFood(payload.Product)
	hasCals := food.Nutrients.CaloriesKcal != nil && *food.Nutrients.CaloriesKcal != 0
	hasProt := food.Nutrients.ProteinG != nil && *food.Nutrients.ProteinG != 0
	if !hasCals && !hasProt {
		return nil, nil
	}
	return &food, nil
}

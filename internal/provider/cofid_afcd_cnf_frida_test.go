package provider

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// --- CoFID tests ---

func writeCoFIDWorkbook(
	t *testing.T,
	path string,
	foods []struct {
		code   string
		name   string
		group  string
		values map[string]any
	},
	sheetCodes map[string][]string,
	misalignSheet string,
) {
	t.Helper()
	if sheetCodes == nil {
		sheetCodes = map[string][]string{
			"1.3 Proximates": {"KCALS", "PROT", "FAT", "CHO", "TOTSUG", "AOACFIB", "ENGFIB", "CHOL"},
			"1.4 Inorganics": {"NA", "K", "CA", "FE", "SE", "I"},
			"1.5 Vitamins":   {"RETEQU", "VITD", "VITK1", "VITC", "VITB12"},
		}
	}

	wb := excelize.NewFile()
	defer wb.Close()
	first := true
	for _, sheetName := range CoFIDNutrientSheets {
		codes, ok := sheetCodes[sheetName]
		if !ok {
			continue
		}
		if first {
			wb.SetSheetName("Sheet1", sheetName)
			first = false
		} else {
			wb.NewSheet(sheetName)
		}

		meta := []any{"Food Code", "Food Name", "Description", "Group", "Previous", "Main data references", "Footnote"}
		row1 := append(append([]any{}, meta...), anySlice(codes)...)
		row2 := append(make([]any, len(meta)), anySlice(codes)...)
		row3 := append(make([]any, len(meta)), anySlice(codes)...)
		wb.SetSheetRow(sheetName, "A1", &row1)
		wb.SetSheetRow(sheetName, "A2", &row2)
		wb.SetSheetRow(sheetName, "A3", &row3)

		for i, f := range foods {
			fc := f.code
			if misalignSheet == sheetName && i == 0 {
				fc = "SHUFFLED"
			}
			row := []any{fc, f.name, "", f.group, "", "", ""}
			for _, c := range codes {
				row = append(row, f.values[c])
			}
			cell, _ := excelize.CoordinatesToCellName(1, 4+i)
			wb.SetSheetRow(sheetName, cell, &row)
		}
	}
	if err := wb.SaveAs(path); err != nil {
		t.Fatalf("save cofid workbook: %v", err)
	}
}

func anySlice(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func TestCoFIDImportAndEdgeCases(t *testing.T) {
	// Unit parsing checks.
	if ParseCoFIDValue("N") != nil || ParseCoFIDValue("") != nil || ParseCoFIDValue("see note") != nil {
		t.Fatal("N, blank, and text must parse to nil")
	}
	assertFloatPtrApprox(t, "Tr", ParseCoFIDValue("Tr"), 0, 1e-9)
	assertFloatPtrApprox(t, "(0.07)", ParseCoFIDValue("(0.07)"), 0.07, 1e-9)

	// Fibre fallback AOACFIB -> ENGFIB.
	fb := NormalizeCoFIDFood(map[string]string{"AOACFIB": "N", "ENGFIB": "2.0"}, "2", "Y", "DG")
	assertFloatPtrApprox(t, "fiber fallback", fb.Nutrients.FiberG, 2.0, 1e-9)

	tmp := t.TempDir()
	xlsxPath := filepath.Join(tmp, "cofid.xlsx")
	writeCoFIDWorkbook(t, xlsxPath, []struct {
		code   string
		name   string
		group  string
		values map[string]any
	}{
		{"13-669", "Aubergine, roasted", "DG", map[string]any{"KCALS": 62, "PROT": 2.1, "SE": "N", "I": 3.0}},
		{"13-669", "Watercress, raw", "DG", map[string]any{"KCALS": 10, "VITK1": 315, "SE": "Tr"}},
		{"17-506", "Beer, bitter", "QA", map[string]any{"KCALS": 30}},
		{"", "", "", map[string]any{}},
	}, nil, "")

	ctx := context.Background()
	conn := openTestDB(t)
	stats, err := ImportCoFID(ctx, conn, xlsxPath, ImportOptions{})
	if err != nil {
		t.Fatalf("ImportCoFID: %v", err)
	}
	if stats.Imported != 3 {
		t.Fatalf("expected 3 imported CoFID foods, got %+v", stats)
	}

	rows, err := conn.Query(
		"SELECT source_code, name, calories_kcal, vitamin_k_ug, selenium_ug, caffeine_mg, base_unit FROM foods ORDER BY source_code",
	)
	if err != nil {
		t.Fatalf("query cofid: %v", err)
	}
	defer rows.Close()

	type rec struct {
		code, name, baseUnit string
		kcal                 sql.NullFloat64
		vitK, sel, caff      sql.NullFloat64
	}
	var got []rec
	for rows.Next() {
		var r rec
		rows.Scan(&r.code, &r.name, &r.kcal, &r.vitK, &r.sel, &r.caff, &r.baseUnit)
		got = append(got, r)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(got))
	}
	if got[0].code != "13-669" || got[0].sel.Valid || got[0].caff.Valid {
		t.Fatalf("unexpected row 0: %+v", got[0])
	}
	if got[1].code != "13-669#2" || got[1].vitK.Float64 != 315 || !got[1].sel.Valid || got[1].sel.Float64 != 0 {
		t.Fatalf("unexpected row 1: %+v", got[1])
	}
	if got[2].code != "17-506" || got[2].baseUnit != "ml" {
		t.Fatalf("unexpected row 2: %+v", got[2])
	}

	// Misaligned sheet fails loudly.
	misPath := filepath.Join(tmp, "misaligned.xlsx")
	writeCoFIDWorkbook(t, misPath, []struct {
		code   string
		name   string
		group  string
		values map[string]any
	}{
		{"13-145", "Ackee", "DG", map[string]any{"KCALS": 151}},
		{"13-146", "Agar", "DG", map[string]any{"KCALS": 16}},
	}, nil, "1.5 Vitamins")
	if _, err := ReadCoFIDWorkbook(misPath); err == nil || !strings.Contains(err.Error(), "not aligned") {
		t.Fatalf("expected misalignment error, got %v", err)
	}

	// Missing sheet fails loudly.
	missingPath := filepath.Join(tmp, "missing_sheet.xlsx")
	writeCoFIDWorkbook(t, missingPath, []struct {
		code   string
		name   string
		group  string
		values map[string]any
	}{
		{"13-145", "Ackee", "DG", map[string]any{"KCALS": 151}},
	}, map[string][]string{"1.3 Proximates": {"KCALS"}}, "")
	if _, err := ReadCoFIDWorkbook(missingPath); err == nil || !strings.Contains(err.Error(), "1.4 Inorganics") {
		t.Fatalf("expected missing sheet error, got %v", err)
	}
}

// --- AFCD tests ---

var testAFCDHeadersMinimal = []string{
	"Public Food Key",
	"Classification",
	"Food Name",
	"Energy with dietary fibre, equated  (kJ)",
	"Protein  \n(g)",
	"Fat, total  (g)",
	"Available carbohydrate, without sugar alcohols  (g)",
	"Available carbohydrate, with sugar alcohols  (g)",
	"Total sugars (g)",
	"Added sugars (g)",
	"Total dietary fibre  (g)",
	"Total saturated fatty acids, equated (%T)",
	"Total saturated fatty acids, equated  (g)",
	"Total monounsaturated fatty acids, equated  (g)",
	"Total polyunsaturated fatty acids, equated  (g)",
	"Total trans fatty acids, imputed  (mg)",
	"Cholesterol  (mg)",
	"Caffeine  (mg)",
	"Sodium (Na)  (mg)",
	"Potassium (K)  (mg)",
	"Calcium (Ca)  (mg)",
	"Magnesium (Mg)  (mg)",
	"Phosphorus (P)  (mg)",
	"Iron (Fe)  (mg)",
	"Copper (Cu)  (mg)",
	"Zinc (Zn)  (mg)",
	"Manganese (Mn)  (mg)",
	"Selenium (Se)  (ug)",
	"Iodine (I)  (ug)",
	"Chromium (Cr)  (ug)",
	"Vitamin A retinol equivalents  (ug)",
	"Vitamin D3 equivalents  (ug)",
	"Vitamin E  (mg)",
	"Thiamin (B1)  (mg)",
	"Riboflavin (B2)  (mg)",
	"Niacin (B3)  (mg)",
	"Pyridoxine (B6)  (mg)",
	"Cobalamin (B12)  (ug)",
	"Dietary folate equivalents  (ug)",
	"Total folates  (ug)",
	"Folic acid  (ug)",
	"Pantothenic acid (B5)  (mg)",
	"Biotin (B7)  (ug)",
	"Vitamin C  (mg)",
}

func writeAFCDWorkbook(
	t *testing.T,
	path string,
	sheet string,
	headers []string,
	foods []struct {
		key, classification, name string
		values                    map[string]any
	},
) {
	t.Helper()
	wb := excelize.NewFile()
	defer wb.Close()
	wb.SetSheetName("Sheet1", sheet)
	titleRow := []any{"Release 3 - Nutrient profiles"}
	wb.SetSheetRow(sheet, "A1", &titleRow)
	hdrRow := anySlice(headers)
	wb.SetSheetRow(sheet, "A3", &hdrRow)

	for i, f := range foods {
		row := make([]any, len(headers))
		for j, h := range headers {
			clean := NormalizeAFCDHeader(h)
			switch clean {
			case "Public Food Key":
				row[j] = f.key
			case "Classification":
				row[j] = f.classification
			case "Food Name":
				row[j] = f.name
			default:
				row[j] = f.values[clean]
			}
		}
		cell, _ := excelize.CoordinatesToCellName(1, 4+i)
		wb.SetSheetRow(sheet, cell, &row)
	}
	if err := wb.SaveAs(path); err != nil {
		t.Fatalf("save afcd workbook: %v", err)
	}
}

func TestAFCDImportMinimalAndFullRelease3Headers(t *testing.T) {
	if NormalizeAFCDHeader("Protein  \n(g)") != "Protein (g)" {
		t.Fatal("NormalizeAFCDHeader failed to collapse whitespace")
	}
	if KJToKcal(1236) != 295.4 {
		t.Fatalf("KJToKcal(1236) = %v, want 295.4", KJToKcal(1236))
	}

	tmp := t.TempDir()
	// 1) Minimal test headers (matching tests/test_providers_afcd.py) work cleanly!
	minPath := filepath.Join(tmp, "afcd_minimal.xlsx")
	writeAFCDWorkbook(t, minPath, AFCDNutrientSheet, testAFCDHeadersMinimal, []struct {
		key, classification, name string
		values                    map[string]any
	}{
		{"F001973", "19", "Butter, plain, salted", map[string]any{
			"Energy with dietary fibre, equated (kJ)": 3069,
			"Fat, total (g)": 82.2,
			"Total saturated fatty acids, equated (g)":  56.91,
			"Total saturated fatty acids, equated (%T)": 69.2,
			"Total trans fatty acids, imputed (mg)":     1989.88,
			"Iodine (I) (ug)":                           8.8,
		}},
		{"F003729", "13", "Egg, chicken, whole, raw", map[string]any{
			"Energy with dietary fibre, equated (kJ)": 533,
			"Protein (g)": 12.6,
		}},
	})

	ctx := context.Background()
	conn := openTestDB(t)
	stats, err := ImportAFCD(ctx, conn, minPath, ImportOptions{})
	if err != nil {
		t.Fatalf("ImportAFCD minimal: %v", err)
	}
	if stats.Imported != 2 {
		t.Fatalf("expected 2 imported, got %+v", stats)
	}

	var satFat, transFat, iodine float64
	var protein, vitK sql.NullFloat64
	if err := conn.QueryRow(
		"SELECT saturated_fat_g, trans_fat_g, iodine_ug, protein_g, vitamin_k_ug FROM foods WHERE source_code = 'F001973'",
	).Scan(&satFat, &transFat, &iodine, &protein, &vitK); err != nil {
		t.Fatalf("query butter: %v", err)
	}
	assertFloatPtrApprox(t, "satFat", &satFat, 56.91, 1e-6)
	assertFloatPtrApprox(t, "transFat", &transFat, 1.98988, 1e-6)
	assertFloatPtrApprox(t, "iodine", &iodine, 8.8, 1e-6)
	if protein.Valid || vitK.Valid {
		t.Fatal("expected unmeasured protein and vitamin K to stay NULL")
	}

	// 2) Full Release 3 headers including optional vitamin sub-forms also import those fields!
	fullHeaders := append(append([]string{}, testAFCDHeadersMinimal...),
		"Retinol (ug)", "Beta-carotene (ug)", "Vitamin D2 (ug)", "Vitamin D3 (ug)",
	)
	fullPath := filepath.Join(tmp, "afcd_full.xlsx")
	writeAFCDWorkbook(t, fullPath, AFCDNutrientSheet, fullHeaders, []struct {
		key, classification, name string
		values                    map[string]any
	}{
		{"F009999", "11", "Carrot, raw", map[string]any{
			"Energy with dietary fibre, equated (kJ)": 130,
			"Beta-carotene (ug)":                      8280,
			"Retinol (ug)":                            0,
			"Vitamin D3 (ug)":                         0.5,
		}},
	})
	foods, err := ReadAFCDWorkbook(fullPath)
	if err != nil || len(foods) != 1 {
		t.Fatalf("ReadAFCDWorkbook full: len=%d err=%v", len(foods), err)
	}
	assertFloatPtrApprox(t, "beta_carotene_ug", foods[0].Nutrients.BetaCaroteneUg, 8280, 1e-9)
	assertFloatPtrApprox(t, "retinol_ug", foods[0].Nutrients.RetinolUg, 0, 1e-9)
	assertFloatPtrApprox(t, "vitamin_d3_ug", foods[0].Nutrients.VitaminD3Ug, 0.5, 1e-9)

	// 3) Missing required column fails loudly.
	var brokenHeaders []string
	for _, h := range testAFCDHeadersMinimal {
		if NormalizeAFCDHeader(h) != "Iodine (I) (ug)" {
			brokenHeaders = append(brokenHeaders, h)
		}
	}
	brokenPath := filepath.Join(tmp, "afcd_broken.xlsx")
	writeAFCDWorkbook(t, brokenPath, AFCDNutrientSheet, brokenHeaders, nil)
	if _, err := ReadAFCDWorkbook(brokenPath); err == nil || !strings.Contains(err.Error(), "missing expected columns") {
		t.Fatalf("expected missing expected columns error, got %v", err)
	}

	// 4) Wrong sheet name fails loudly.
	wrongSheetPath := filepath.Join(tmp, "afcd_wrong_sheet.xlsx")
	writeAFCDWorkbook(t, wrongSheetPath, "Liquids only per 100 mL", testAFCDHeadersMinimal, nil)
	if _, err := ReadAFCDWorkbook(wrongSheetPath); err == nil || !strings.Contains(err.Error(), "All solids") {
		t.Fatalf("expected missing sheet error, got %v", err)
	}
}

// --- CNF tests ---

func writeCNF2026Bundle(t *testing.T, dir string, nutrientsCSV string) {
	t.Helper()
	os.MkdirAll(dir, 0o750)
	if nutrientsCSV == "" {
		nutrientsCSV = "\ufeffNutrient_Code,Nutrient_Symbol,Nutrient_Unit\n" +
			"208,KCAL,kilocalorie\n" +
			"203,PROT,Gram\n" +
			"430,VITK,Microgram\n" +
			"262,CAFF,Milligram\n" +
			"435,DFE,Microgram\n" +
			"417,FOLA,Microgram\n"
	}
	os.WriteFile(filepath.Join(dir, "Nutrient_Name.csv"), []byte(nutrientsCSV), 0o600)
	os.WriteFile(filepath.Join(dir, "Food_Name.csv"), []byte(
		"\ufeffFood_Code,Food_Description_EN,CNF_Food_Group_Code\n"+
			"2213,\"Spinach, raw\",11\n"+
			"2873,\"Coffee, brewed\",14\n",
	), 0o600)
	os.WriteFile(filepath.Join(dir, "Nutrient_Amount.csv"), []byte(
		"\ufeffFood_Code,Nutrient_Code,Nutrient_Amount\n"+
			"2213,208,23.0\n"+
			"2213,430,482.9\n"+
			"2213,435,194.0\n"+
			"2213,417,116.0\n"+
			"2873,208,1.0\n"+
			"2873,262,40.0\n",
	), 0o600)
	os.WriteFile(filepath.Join(dir, "Measure_Weight_Conversion.csv"), []byte(
		"\ufeffFood_Code,Measure_Type_Code,Measure_Code,Measure_Weight_Conversion\n"+
			"2213,3,750,28\n"+
			"2213,9,383,90\n"+
			"2213,6,341,12.68\n",
	), 0o600)
	os.WriteFile(filepath.Join(dir, "Measure_Name.csv"), []byte(
		"\ufeffMeasure_Code,Measure_Description_and_Unit_EN\n"+
			"750,total refuse\n"+
			"341,100 ml\n"+
			"383,1 slice\n",
	), 0o600)
}

func TestCNFImport2026And2015Formats(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	// 1) CNF 2026 layout with BOM and refuse/yield filtering.
	dir2026 := filepath.Join(tmp, "cnf2026")
	writeCNF2026Bundle(t, dir2026, "")

	conn := openTestDB(t)
	stats, err := ImportCNF(ctx, conn, dir2026, ImportOptions{})
	if err != nil {
		t.Fatalf("ImportCNF 2026: %v", err)
	}
	if stats.Imported != 2 {
		t.Fatalf("expected 2 CNF foods, got %+v", stats)
	}

	var vitK, folate, servingQty float64
	var servingText string
	var iodine sql.NullFloat64
	if err := conn.QueryRow(
		"SELECT vitamin_k_ug, folate_ug, iodine_ug, serving_quantity, serving_size_text FROM foods WHERE source_code = '2213'",
	).Scan(&vitK, &folate, &iodine, &servingQty, &servingText); err != nil {
		t.Fatalf("query spinach: %v", err)
	}
	assertFloatPtrApprox(t, "vitamin_k_ug", &vitK, 482.9, 1e-6)
	assertFloatPtrApprox(t, "folate_ug prefers DFE", &folate, 194.0, 1e-6)
	assertFloatPtrApprox(t, "serving_quantity", &servingQty, 12.68, 1e-6)
	if servingText != "100 ml" || iodine.Valid {
		t.Fatalf("unexpected serving/iodine: %q %+v", servingText, iodine)
	}

	// 2) CNF 2015 layout ("FOOD NAME.csv", "CONVERSION FACTOR.csv", etc.).
	dir2015 := filepath.Join(tmp, "cnf2015")
	os.MkdirAll(dir2015, 0o750)
	os.WriteFile(filepath.Join(dir2015, "NUTRIENT NAME.csv"), []byte(
		"NutrientID,NutrientSymbol,NutrientUnit\n208,KCAL,kCal\n203,PROT,g\n430,VITK,µg\n",
	), 0o600)
	os.WriteFile(filepath.Join(dir2015, "FOOD NAME.csv"), []byte(
		"FoodID,FoodDescription,FoodGroupID\n500,\"Apple, raw\",9\n",
	), 0o600)
	os.WriteFile(filepath.Join(dir2015, "NUTRIENT AMOUNT.csv"), []byte(
		"FoodID,NutrientID,NutrientValue\n500,208,52\n500,203,0.26\n500,430,2.2\n",
	), 0o600)
	os.WriteFile(filepath.Join(dir2015, "MEASURE NAME.csv"), []byte(
		"MeasureID,MeasureDescription\n10,1 medium\n",
	), 0o600)
	os.WriteFile(filepath.Join(dir2015, "CONVERSION FACTOR.csv"), []byte(
		"FoodID,MeasureID,ConversionFactorValue\n500,10,1.82\n",
	), 0o600)

	foods2015, err := ReadCNFDirectory(dir2015)
	if err != nil || len(foods2015) != 1 {
		t.Fatalf("ReadCNFDirectory 2015: len=%d err=%v", len(foods2015), err)
	}
	assertFloatPtrApprox(t, "2015 kcal", foods2015[0].Nutrients.CaloriesKcal, 52, 1e-9)
	assertFloatPtrApprox(t, "2015 serving", foods2015[0].ServingQuantity, 182, 1e-6)

	// 3) Unexpected unit fails loudly.
	badUnitDir := filepath.Join(tmp, "cnf_bad_unit")
	writeCNF2026Bundle(t, badUnitDir, "Nutrient_Code,Nutrient_Symbol,Nutrient_Unit\n430,VITK,Milligram\n")
	if _, err := ReadCNFDirectory(badUnitDir); err == nil || !strings.Contains(err.Error(), "reported in") {
		t.Fatalf("expected unexpected unit error, got %v", err)
	}

	// 4) Missing published unit for imported nutrient fails loudly.
	missingUnitDir := filepath.Join(tmp, "cnf_missing_unit")
	writeCNF2026Bundle(t, missingUnitDir, "Nutrient_Code,Nutrient_Symbol,Nutrient_Unit\n208,KCAL,kilocalorie\n")
	if _, err := ReadCNFDirectory(missingUnitDir); err == nil || !strings.Contains(err.Error(), "430") {
		t.Fatalf("expected missing published unit error for 430, got %v", err)
	}
}

// --- Frida tests ---

func writeFridaWorkbook(
	t *testing.T,
	path string,
	params [][3]string,
	foods [][3]string, // foodID, name, groupID
	measurements [][3]string, // foodID, paramID, resVal
	omitDataSheet bool,
) {
	t.Helper()
	wb := excelize.NewFile()
	defer wb.Close()

	wb.SetSheetName("Sheet1", "Parameter")
	pHdr := []any{"ParameterNavn", "ParameterName", "Unit", "ParameterID"}
	wb.SetSheetRow("Parameter", "A1", &pHdr)
	for i, p := range params {
		row := []any{p[1], p[1], p[2], p[0]}
		cell, _ := excelize.CoordinatesToCellName(1, 2+i)
		wb.SetSheetRow("Parameter", cell, &row)
	}

	wb.NewSheet("Food")
	fHdr := []any{"FoodName", "FoodID", "FoodGroupID"}
	wb.SetSheetRow("Food", "A1", &fHdr)
	names := make(map[string]string, len(foods))
	for i, f := range foods {
		names[f[0]] = f[1]
		row := []any{f[1], f[0], f[2]}
		cell, _ := excelize.CoordinatesToCellName(1, 2+i)
		wb.SetSheetRow("Food", cell, &row)
	}

	if !omitDataSheet {
		wb.NewSheet("Data_Normalised")
		dHdr := []any{"FoodID", "FoodName", "ParameterID", "ParameterName", "ResVal"}
		wb.SetSheetRow("Data_Normalised", "A1", &dHdr)
		for i, m := range measurements {
			row := []any{m[0], names[m[0]], m[1], "", m[2]}
			cell, _ := excelize.CoordinatesToCellName(1, 2+i)
			wb.SetSheetRow("Data_Normalised", cell, &row)
		}
	}

	if err := wb.SaveAs(path); err != nil {
		t.Fatalf("save frida workbook: %v", err)
	}
}

func TestFridaImportAndValidation(t *testing.T) {
	if NormalizeFridaUnit("µg/100g") != "ug" || NormalizeFridaUnit("RE (µg/100g)") != "ug" || NormalizeFridaUnit("alfa-TE") != "mg" || NormalizeFridaUnit("kcal/100 g") != "kcal" {
		t.Fatal("NormalizeFridaUnit mismatch")
	}
	if ParseFridaValue("NULL") != nil || ParseFridaValue("") != nil {
		t.Fatal("ParseFridaValue should return nil for NULL/empty")
	}
	assertFloatPtrApprox(t, "frida float", ParseFridaValue("38.4579"), 38.4579, 1e-6)

	defaultParams := [][3]string{
		{"356", "Energy (kcal)", "kcal/100 g"},
		{"218", "Protein", "g/100g"},
		{"172", "Available carbohydrates", "g/100g"},
		{"170", "Carbohydrate by difference", "g/100g"},
		{"47", "Vitamin C", "mg/100g"},
		{"116", "Choline", "mg/100g"},
		{"163", "Iodine", "µg/100g"},
		{"12", "Vitamin A", "RE (µg/100g)"},
		{"135", "Vitamin E", "alfa-TE"},
		{"442", "Vitamin K", "µg/100g"},
		{"164", "Vitamin K1", "µg/100g"},
	}

	tmp := t.TempDir()
	xlsxPath := filepath.Join(tmp, "frida.xlsx")
	writeFridaWorkbook(
		t,
		xlsxPath,
		defaultParams,
		[][3]string{{"1", "Strawberry, raw", "51"}, {"3", "Banana, raw", "52"}},
		[][3]string{
			{"1", "356", "38.4579487179487"},
			{"1", "47", "66.85"},
			{"1", "116", "NULL"},
			{"1", "163", "0.0503"},
			{"1", "164", "2.2"},
			{"3", "356", "93.4754660894661"},
			{"3", "170", "20.5"},
		},
		false,
	)

	ctx := context.Background()
	conn := openTestDB(t)
	stats, err := ImportFrida(ctx, conn, xlsxPath, ImportOptions{})
	if err != nil {
		t.Fatalf("ImportFrida: %v", err)
	}
	if stats.Imported != 2 {
		t.Fatalf("expected 2 Frida foods, got %+v", stats)
	}

	var name, tags string
	var vitC, iodine, vitK float64
	var choline, folic sql.NullFloat64
	if err := conn.QueryRow(
		"SELECT name, categories_tags, vitamin_c_mg, iodine_ug, vitamin_k_ug, choline_mg, folic_acid_ug FROM foods WHERE source_code = '1'",
	).Scan(&name, &tags, &vitC, &iodine, &vitK, &choline, &folic); err != nil {
		t.Fatalf("query strawberry: %v", err)
	}
	if name != "Strawberry, raw" || tags != `["frida:51"]` || choline.Valid || folic.Valid {
		t.Fatalf("unexpected strawberry row: name=%q tags=%s ch=%+v fa=%+v", name, tags, choline, folic)
	}
	assertFloatPtrApprox(t, "vitC", &vitC, 66.85, 1e-6)
	assertFloatPtrApprox(t, "iodine", &iodine, 0.0503, 1e-6)
	assertFloatPtrApprox(t, "vitK fallback K1", &vitK, 2.2, 1e-6)

	// Unexpected unit rejected.
	badParams := append([][3]string{}, defaultParams...)
	badParams[6] = [3]string{"163", "Iodine", "mg/100g"}
	badUnitPath := filepath.Join(tmp, "frida_bad_unit.xlsx")
	writeFridaWorkbook(t, badUnitPath, badParams, [][3]string{{"1", "X", ""}}, [][3]string{{"1", "356", "10"}}, false)
	if _, err := ReadFridaWorkbook(badUnitPath); err == nil || !strings.Contains(err.Error(), "reported in") {
		t.Fatalf("expected unexpected unit error, got %v", err)
	}

	// Missing parameter unit rejected.
	missingUnitPath := filepath.Join(tmp, "frida_missing_unit.xlsx")
	writeFridaWorkbook(t, missingUnitPath, defaultParams[:1], [][3]string{{"1", "X", ""}}, [][3]string{{"1", "356", "10"}, {"1", "163", "0.05"}}, false)
	if _, err := ReadFridaWorkbook(missingUnitPath); err == nil || !strings.Contains(err.Error(), "163") {
		t.Fatalf("expected missing parameter unit error, got %v", err)
	}

	// Missing sheet rejected.
	missingSheetPath := filepath.Join(tmp, "frida_missing_sheet.xlsx")
	writeFridaWorkbook(t, missingSheetPath, defaultParams, [][3]string{{"1", "X", ""}}, nil, true)
	if _, err := ReadFridaWorkbook(missingSheetPath); err == nil || !strings.Contains(err.Error(), "Data_Normalised") {
		t.Fatalf("expected missing Data_Normalised sheet error, got %v", err)
	}
}

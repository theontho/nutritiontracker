package sources

// FoodDataMethod describes how a source's nutrient data was obtained.
type FoodDataMethod string

const (
	MethodDatabaseMatched  FoodDataMethod = "database-matched"
	MethodLabelDerived     FoodDataMethod = "label-derived"
	MethodRecipeCalculated FoodDataMethod = "recipe-calculated"
	MethodUserEntered      FoodDataMethod = "user-entered"
	MethodUnspecified      FoodDataMethod = "unspecified"
)

// FoodSource defines metadata for a registered food composition source.
type FoodSource struct {
	Code           string
	Label          string
	Publisher      string
	Tier           int
	DataMethod     FoodDataMethod
	License        string
	URL            string
	Citation       *string
	DatasetVersion *string
}

func strPtr(s string) *string { return &s }

// UnknownTier sorts unregistered sources after all registered tiers.
const UnknownTier = 99

// FoodSources is the canonical ordered registry of all 18 food composition sources.
var FoodSources = []FoodSource{
	{
		Code:       "custom",
		Label:      "Custom food",
		Publisher:  "User",
		Tier:       0,
		DataMethod: MethodUserEntered,
		License:    "Private to the owning user",
		URL:        "",
	},
	{
		Code:       "recipe",
		Label:      "Recipe",
		Publisher:  "User",
		Tier:       0,
		DataMethod: MethodRecipeCalculated,
		License:    "Private to the owning user",
		URL:        "",
	},
	{
		Code:       "usda_fndds",
		Label:      "USDA Food and Nutrient Database for Dietary Studies (FNDDS)",
		Publisher:  "U.S. Department of Agriculture, Agricultural Research Service",
		Tier:       1,
		DataMethod: MethodDatabaseMatched,
		License:    "Public domain (U.S. Government work)",
		URL:        "https://fdc.nal.usda.gov/",
		Citation: strPtr(
			"U.S. Department of Agriculture, Agricultural Research Service. " +
				"Food and Nutrient Database for Dietary Studies. FoodData Central, " +
				"fdc.nal.usda.gov.",
		),
	},
	{
		Code:       "usda_foundation",
		Label:      "USDA FoodData Central Foundation Foods",
		Publisher:  "U.S. Department of Agriculture, Agricultural Research Service",
		Tier:       2,
		DataMethod: MethodDatabaseMatched,
		License:    "Public domain (U.S. Government work)",
		URL:        "https://fdc.nal.usda.gov/food-search?type=Foundation",
		Citation: strPtr(
			"U.S. Department of Agriculture, Agricultural Research Service. " +
				"FoodData Central: Foundation Foods, fdc.nal.usda.gov.",
		),
	},
	{
		Code:       "cofid",
		Label:      "McCance and Widdowson's The Composition of Foods Integrated Dataset (CoFID)",
		Publisher:  "Public Health England / Institute of Food Research",
		Tier:       2,
		DataMethod: MethodDatabaseMatched,
		License:    "Open Government Licence v3.0 (Crown copyright)",
		URL:        "https://www.gov.uk/government/publications/composition-of-foods-integrated-dataset-cofid",
		Citation: strPtr(
			"Public Health England. McCance and Widdowson's The Composition of " +
				"Foods Integrated Dataset (2021). Contains public sector information " +
				"licensed under the Open Government Licence v3.0.",
		),
		DatasetVersion: strPtr("CoFID 2021"),
	},
	{
		Code:       "cnf",
		Label:      "Canadian Nutrient File (CNF)",
		Publisher:  "Health Canada",
		Tier:       2,
		DataMethod: MethodDatabaseMatched,
		License:    "Open Government Licence - Canada",
		URL:        "https://www.canada.ca/en/health-canada/services/food-nutrition/healthy-eating/nutrient-data/canadian-nutrient-file-about-us.html",
		Citation: strPtr(
			"Health Canada. Canadian Nutrient File, 2026. Contains information " +
				"licensed under the Open Government Licence - Canada.",
		),
		DatasetVersion: strPtr("CNF 2026"),
	},
	{
		Code:       "frida",
		Label:      "Frida — Danish Food Composition Database",
		Publisher:  "National Food Institute, Technical University of Denmark",
		Tier:       2,
		DataMethod: MethodDatabaseMatched,
		License:    "CC BY 4.0",
		URL:        "https://frida.fooddata.dk/",
		Citation: strPtr(
			"Frida, The Danish Food Composition Database, version 6.1, " +
				"National Food Institute, Technical University of Denmark. " +
				"https://doi.org/10.11583/DTU.32312844",
		),
		DatasetVersion: strPtr("Frida 6.1"),
	},
	{
		Code:       "afcd",
		Label:      "Australian Food Composition Database (AFCD)",
		Publisher:  "Food Standards Australia New Zealand",
		Tier:       2,
		DataMethod: MethodDatabaseMatched,
		License:    "CC BY 4.0",
		URL:        "https://www.foodstandards.gov.au/science-data/food-nutrient-databases",
		Citation: strPtr(
			"Food Standards Australia New Zealand. Australian Food Composition " +
				"Database — Release 3. Licensed under CC BY 4.0.",
		),
		DatasetVersion: strPtr("AFCD Release 3"),
	},
	{
		Code:       "usda_sr_legacy",
		Label:      "USDA National Nutrient Database for Standard Reference (SR Legacy)",
		Publisher:  "U.S. Department of Agriculture, Agricultural Research Service",
		Tier:       3,
		DataMethod: MethodDatabaseMatched,
		License:    "Public domain (U.S. Government work)",
		URL:        "https://fdc.nal.usda.gov/",
		Citation: strPtr(
			"U.S. Department of Agriculture, Agricultural Research Service. " +
				"National Nutrient Database for Standard Reference, Legacy (2018). " +
				"FoodData Central, fdc.nal.usda.gov.",
		),
		DatasetVersion: strPtr("SR Legacy (final release, 2018)"),
	},
	{
		Code:       "food_data_central",
		Label:      "USDA FoodData Central (unspecified dataset)",
		Publisher:  "U.S. Department of Agriculture, Agricultural Research Service",
		Tier:       3,
		DataMethod: MethodDatabaseMatched,
		License:    "Public domain (U.S. Government work)",
		URL:        "https://fdc.nal.usda.gov/",
		Citation: strPtr(
			"U.S. Department of Agriculture, Agricultural Research Service. " +
				"FoodData Central, fdc.nal.usda.gov.",
		),
		DatasetVersion: strPtr("Legacy import — re-import to resolve the exact dataset"),
	},
	{
		Code:       "usda_branded",
		Label:      "USDA FoodData Central Branded Foods",
		Publisher:  "U.S. Department of Agriculture / food industry data owners",
		Tier:       4,
		DataMethod: MethodLabelDerived,
		License:    "Public domain (U.S. Government work)",
		URL:        "https://fdc.nal.usda.gov/",
		Citation: strPtr(
			"U.S. Department of Agriculture, Agricultural Research Service. " +
				"FoodData Central: Branded Foods, fdc.nal.usda.gov.",
		),
	},
	{
		Code:       "cronometer_custom",
		Label:      "Cronometer custom food",
		Publisher:  "User (via personal Cronometer export)",
		Tier:       0,
		DataMethod: MethodUserEntered,
		License:    "Private to the owning user",
		URL:        "",
	},
	{
		Code:       "nccdb",
		Label:      "Nutrition Coordinating Center Food and Nutrient Database (NCCDB)",
		Publisher:  "University of Minnesota Nutrition Coordinating Center",
		Tier:       1,
		DataMethod: MethodDatabaseMatched,
		License: "Proprietary — licensed to Cronometer. Personal export only: " +
			"not redistributable and must not be republished or served publicly.",
		URL: "https://www.ncc.umn.edu/food-and-nutrient-database/",
		Citation: strPtr(
			"Nutrition Coordinating Center. NCC Food and Nutrient Database, " +
				"University of Minnesota. Retrieved via a personal Cronometer export.",
		),
	},
	{
		Code:       "nuttab",
		Label:      "NUTTAB (Australian Food Composition Tables)",
		Publisher:  "Food Standards Australia New Zealand",
		Tier:       2,
		DataMethod: MethodDatabaseMatched,
		License:    "Creative Commons Attribution 3.0 Australia",
		URL:        "https://www.foodstandards.gov.au/science-data/food-composition-databases",
		Citation: strPtr(
			"Food Standards Australia New Zealand. NUTTAB. Retrieved via a " +
				"personal Cronometer export.",
		),
	},
	{
		Code:       "crdb",
		Label:      "Cronometer Restaurant and Branded Foods Database (CRDB)",
		Publisher:  "Cronometer Software Inc.",
		Tier:       4,
		DataMethod: MethodLabelDerived,
		License: "Proprietary — Cronometer Software Inc. Personal export only: " +
			"not redistributable and must not be republished or served publicly.",
		URL: "https://cronometer.com/",
		Citation: strPtr(
			"Cronometer Software Inc. Restaurant and branded foods database. " +
				"Retrieved via a personal Cronometer export.",
		),
	},
	{
		Code:       "nutritionix",
		Label:      "Nutritionix",
		Publisher:  "Nutritionix (Syndigo)",
		Tier:       4,
		DataMethod: MethodLabelDerived,
		License: "Proprietary — Nutritionix. Personal export only: not " +
			"redistributable and must not be republished or served publicly.",
		URL: "https://www.nutritionix.com/",
		Citation: strPtr(
			"Nutritionix branded food database. Retrieved via a personal " +
				"Cronometer export.",
		),
	},
	{
		Code:       "cronometer",
		Label:      "Cronometer export",
		Publisher:  "Cronometer Software Inc.",
		Tier:       4,
		DataMethod: MethodLabelDerived,
		License: "Mixed upstream licences. Personal export only: not redistributable " +
			"and must not be republished or served publicly.",
		URL: "https://cronometer.com/",
		Citation: strPtr(
			"Personal Cronometer export. Covers foods Cronometer sourced from a " +
				"database this system also imports directly, kept separate so the " +
				"authoritative row from the full dataset is never overwritten.",
		),
	},
	{
		Code:       "open_food_facts",
		Label:      "Open Food Facts",
		Publisher:  "Open Food Facts contributors",
		Tier:       4,
		DataMethod: MethodLabelDerived,
		License:    "Open Database License (ODbL) v1.0; contents under DbCL v1.0",
		URL:        "https://world.openfoodfacts.org/",
		Citation: strPtr(
			"Open Food Facts contributors. Open Food Facts database, " +
				"openfoodfacts.org, made available under the Open Database License.",
		),
	},
}

// ByCode maps source code to FoodSource.
var ByCode = func() map[string]FoodSource {
	m := make(map[string]FoodSource, len(FoodSources))
	for _, s := range FoodSources {
		m[s.Code] = s
	}
	return m
}()

// Aliases maps shorthand search filter names to underlying source codes.
var Aliases = map[string][]string{
	"usda": {
		"usda_fndds",
		"usda_foundation",
		"usda_sr_legacy",
		"usda_branded",
		"food_data_central",
	},
	"food_data_central": {
		"usda_fndds",
		"usda_foundation",
		"usda_sr_legacy",
		"usda_branded",
		"food_data_central",
	},
	"cronometer": {
		"cronometer",
		"cronometer_custom",
		"nccdb",
		"crdb",
		"nutritionix",
		"nuttab",
	},
}

// ReferenceSources returns all source codes with tier < 4.
var ReferenceSources = func() []string {
	var out []string
	for _, s := range FoodSources {
		if s.Tier < 4 {
			out = append(out, s.Code)
		}
	}
	return out
}()

// IsValidSource returns true if code is a registered food source.
func IsValidSource(code string) bool {
	_, ok := ByCode[code]
	return ok
}

// Tier returns the quality tier for code (lower wins), or UnknownTier if unknown.
func Tier(code string) int {
	if s, ok := ByCode[code]; ok {
		return s.Tier
	}
	return UnknownTier
}

// ResolveFilter expands a `source=` search filter into matching source codes.
// Returns nil when every source should be searched.
func ResolveFilter(source string) []string {
	if source == "" || source == "all" {
		return nil
	}
	if expanded, ok := Aliases[source]; ok {
		out := make([]string, len(expanded))
		copy(out, expanded)
		return out
	}
	return []string{source}
}

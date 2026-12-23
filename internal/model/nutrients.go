package model

import (
	"encoding/json"
	"fmt"
	"math"
)

// NutrientsPer100 holds all 169 flat nutrient columns per 100g/100ml (or daily/entry totals).
// Embedding NutrientsPer100 in FoodOut automatically flattens these keys in JSON output.
type NutrientsPer100 struct {
	WaterG                         *float64 `json:"water_g"`
	AshG                           *float64 `json:"ash_g"`
	AlcoholG                       *float64 `json:"alcohol_g"`
	BetaHydroxybutyrateG           *float64 `json:"beta_hydroxybutyrate_g"`
	OxalateMg                      *float64 `json:"oxalate_mg"`
	PhytateMg                      *float64 `json:"phytate_mg"`
	CaloriesKcal                   *float64 `json:"calories_kcal"`
	EnergyKj                       *float64 `json:"energy_kj"`
	ProteinG                       *float64 `json:"protein_g"`
	CarbsG                         *float64 `json:"carbs_g"`
	NetCarbsG                      *float64 `json:"net_carbs_g"`
	StarchG                        *float64 `json:"starch_g"`
	FatG                           *float64 `json:"fat_g"`
	SugarG                         *float64 `json:"sugar_g"`
	AlluloseG                      *float64 `json:"allulose_g"`
	FructoseG                      *float64 `json:"fructose_g"`
	GalactoseG                     *float64 `json:"galactose_g"`
	GlucoseG                       *float64 `json:"glucose_g"`
	LactoseG                       *float64 `json:"lactose_g"`
	MaltoseG                       *float64 `json:"maltose_g"`
	SucroseG                       *float64 `json:"sucrose_g"`
	SugarAlcoholG                  *float64 `json:"sugar_alcohol_g"`
	AddedSugarG                    *float64 `json:"added_sugar_g"`
	SaturatedFatG                  *float64 `json:"saturated_fat_g"`
	TransFatG                      *float64 `json:"trans_fat_g"`
	MonounsaturatedFatG            *float64 `json:"monounsaturated_fat_g"`
	PolyunsaturatedFatG            *float64 `json:"polyunsaturated_fat_g"`
	Omega3G                        *float64 `json:"omega_3_g"`
	AlphaLinolenicAcidG            *float64 `json:"alpha_linolenic_acid_g"`
	DHAG                           *float64 `json:"dha_g"`
	EPAG                           *float64 `json:"epa_g"`
	Omega6G                        *float64 `json:"omega_6_g"`
	ArachidonicAcidG               *float64 `json:"arachidonic_acid_g"`
	LinoleicAcidG                  *float64 `json:"linoleic_acid_g"`
	ButyricAcidG                   *float64 `json:"butyric_acid_g"`
	CaproicAcidG                   *float64 `json:"caproic_acid_g"`
	CaprylicAcidG                  *float64 `json:"caprylic_acid_g"`
	CapricAcidG                    *float64 `json:"capric_acid_g"`
	LauricAcidG                    *float64 `json:"lauric_acid_g"`
	MyristicAcidG                  *float64 `json:"myristic_acid_g"`
	PentadecylicAcidG              *float64 `json:"pentadecylic_acid_g"`
	PalmiticAcidG                  *float64 `json:"palmitic_acid_g"`
	MargaricAcidG                  *float64 `json:"margaric_acid_g"`
	StearicAcidG                   *float64 `json:"stearic_acid_g"`
	ArachidicAcidG                 *float64 `json:"arachidic_acid_g"`
	BehenicAcidG                   *float64 `json:"behenic_acid_g"`
	LignocericAcidG                *float64 `json:"lignoceric_acid_g"`
	MyristoleicAcidG               *float64 `json:"myristoleic_acid_g"`
	PentadecenoicAcidG             *float64 `json:"pentadecenoic_acid_g"`
	PalmitoleicAcidG               *float64 `json:"palmitoleic_acid_g"`
	SapienicAcidG                  *float64 `json:"sapienic_acid_g"`
	HeptadecenoicAcidG             *float64 `json:"heptadecenoic_acid_g"`
	OleicAcidG                     *float64 `json:"oleic_acid_g"`
	OleicAcidCisG                  *float64 `json:"oleic_acid_cis_g"`
	GondoicAcidG                   *float64 `json:"gondoic_acid_g"`
	DocosenoicAcidG                *float64 `json:"docosenoic_acid_g"`
	ErucicAcidG                    *float64 `json:"erucic_acid_g"`
	NervonicAcidG                  *float64 `json:"nervonic_acid_g"`
	PUFA182G                       *float64 `json:"pufa_18_2_g"`
	ConjugatedLinoleicAcidG        *float64 `json:"conjugated_linoleic_acid_g"`
	PUFA183G                       *float64 `json:"pufa_18_3_g"`
	GammaLinolenicAcidG            *float64 `json:"gamma_linolenic_acid_g"`
	PUFA183iG                      *float64 `json:"pufa_18_3i_g"`
	StearidonicAcidG               *float64 `json:"stearidonic_acid_g"`
	EicosadienoicAcidG             *float64 `json:"eicosadienoic_acid_g"`
	PUFA203G                       *float64 `json:"pufa_20_3_g"`
	EicosatrienoicAcidG            *float64 `json:"eicosatrienoic_acid_g"`
	DihomoGammaLinolenicAcidG      *float64 `json:"dihomo_gamma_linolenic_acid_g"`
	AdrenicAcidG                   *float64 `json:"adrenic_acid_g"`
	DPAG                           *float64 `json:"dpa_g"`
	TransMonoenoicFatG             *float64 `json:"trans_monoenoic_fat_g"`
	TransPalmitoleicAcidG          *float64 `json:"trans_palmitoleic_acid_g"`
	TransOleicAcidG                *float64 `json:"trans_oleic_acid_g"`
	TransErucicAcidG               *float64 `json:"trans_erucic_acid_g"`
	TransLinoleicAcidG             *float64 `json:"trans_linoleic_acid_g"`
	TransPolyenoicFatG             *float64 `json:"trans_polyenoic_fat_g"`
	FiberG                         *float64 `json:"fiber_g"`
	InsolubleFiberG                *float64 `json:"insoluble_fiber_g"`
	SolubleFiberG                  *float64 `json:"soluble_fiber_g"`
	CholesterolMg                  *float64 `json:"cholesterol_mg"`
	PhytosterolMg                  *float64 `json:"phytosterol_mg"`
	CaffeineMg                     *float64 `json:"caffeine_mg"`
	TheobromineMg                  *float64 `json:"theobromine_mg"`
	BetaineMg                      *float64 `json:"betaine_mg"`
	SodiumMg                       *float64 `json:"sodium_mg"`
	PotassiumMg                    *float64 `json:"potassium_mg"`
	CalciumMg                      *float64 `json:"calcium_mg"`
	IronMg                         *float64 `json:"iron_mg"`
	MagnesiumMg                    *float64 `json:"magnesium_mg"`
	ZincMg                         *float64 `json:"zinc_mg"`
	PhosphorusMg                   *float64 `json:"phosphorus_mg"`
	CopperMg                       *float64 `json:"copper_mg"`
	ManganeseMg                    *float64 `json:"manganese_mg"`
	SeleniumUg                     *float64 `json:"selenium_ug"`
	ChromiumUg                     *float64 `json:"chromium_ug"`
	FluorideUg                     *float64 `json:"fluoride_ug"`
	IodineUg                       *float64 `json:"iodine_ug"`
	MolybdenumUg                   *float64 `json:"molybdenum_ug"`
	VitaminAUg                     *float64 `json:"vitamin_a_ug"`
	VitaminAIU                     *float64 `json:"vitamin_a_iu"`
	RetinolUg                      *float64 `json:"retinol_ug"`
	BetaCaroteneUg                 *float64 `json:"beta_carotene_ug"`
	CisBetaCaroteneUg              *float64 `json:"cis_beta_carotene_ug"`
	TransBetaCaroteneUg            *float64 `json:"trans_beta_carotene_ug"`
	AlphaCaroteneUg                *float64 `json:"alpha_carotene_ug"`
	GammaCaroteneUg                *float64 `json:"gamma_carotene_ug"`
	BetaCryptoxanthinUg            *float64 `json:"beta_cryptoxanthin_ug"`
	AlphaCryptoxanthinUg           *float64 `json:"alpha_cryptoxanthin_ug"`
	LycopeneUg                     *float64 `json:"lycopene_ug"`
	CisLycopeneUg                  *float64 `json:"cis_lycopene_ug"`
	TransLycopeneUg                *float64 `json:"trans_lycopene_ug"`
	LuteinUg                       *float64 `json:"lutein_ug"`
	LuteinZeaxanthinUg             *float64 `json:"lutein_zeaxanthin_ug"`
	CisLuteinZeaxanthinUg          *float64 `json:"cis_lutein_zeaxanthin_ug"`
	VitaminCMg                     *float64 `json:"vitamin_c_mg"`
	VitaminDUg                     *float64 `json:"vitamin_d_ug"`
	VitaminDIU                     *float64 `json:"vitamin_d_iu"`
	VitaminD2Ug                    *float64 `json:"vitamin_d2_ug"`
	VitaminD3Ug                    *float64 `json:"vitamin_d3_ug"`
	VitaminD325HydroxyUg           *float64 `json:"vitamin_d3_25_hydroxy_ug"`
	VitaminD4Ug                    *float64 `json:"vitamin_d4_ug"`
	VitaminEMg                     *float64 `json:"vitamin_e_mg"`
	VitaminEAddedMg                *float64 `json:"vitamin_e_added_mg"`
	BetaTocopherolMg               *float64 `json:"beta_tocopherol_mg"`
	GammaTocopherolMg              *float64 `json:"gamma_tocopherol_mg"`
	DeltaTocopherolMg              *float64 `json:"delta_tocopherol_mg"`
	AlphaTocotrienolMg             *float64 `json:"alpha_tocotrienol_mg"`
	BetaTocotrienolMg              *float64 `json:"beta_tocotrienol_mg"`
	GammaTocotrienolMg             *float64 `json:"gamma_tocotrienol_mg"`
	DeltaTocotrienolMg             *float64 `json:"delta_tocotrienol_mg"`
	VitaminKUg                     *float64 `json:"vitamin_k_ug"`
	DihydrophylloquinoneUg         *float64 `json:"dihydrophylloquinone_ug"`
	Menaquinone4Ug                 *float64 `json:"menaquinone_4_ug"`
	Menaquinone7Ug                 *float64 `json:"menaquinone_7_ug"`
	ThiaminMg                      *float64 `json:"thiamin_mg"`
	RiboflavinMg                   *float64 `json:"riboflavin_mg"`
	VitaminB6Mg                    *float64 `json:"vitamin_b6_mg"`
	VitaminB12Ug                   *float64 `json:"vitamin_b12_ug"`
	NiacinMg                       *float64 `json:"niacin_mg"`
	PantothenicAcidMg              *float64 `json:"pantothenic_acid_mg"`
	BiotinUg                       *float64 `json:"biotin_ug"`
	FolateUg                       *float64 `json:"folate_ug"`
	FolicAcidUg                    *float64 `json:"folic_acid_ug"`
	FolateFoodUg                   *float64 `json:"folate_food_ug"`
	FolateDFEUg                    *float64 `json:"folate_dfe_ug"`
	Folate5MTHFUg                  *float64 `json:"folate_5_mthf_ug"`
	Folate10FormylUg               *float64 `json:"folate_10_formyl_ug"`
	Folate5FormylUg                *float64 `json:"folate_5_formyl_ug"`
	VitaminB12AddedUg              *float64 `json:"vitamin_b12_added_ug"`
	CholineMg                      *float64 `json:"choline_mg"`
	CholineFreeMg                  *float64 `json:"choline_free_mg"`
	CholinePhosphocholineMg        *float64 `json:"choline_phosphocholine_mg"`
	CholinePhosphatidylcholineMg   *float64 `json:"choline_phosphatidylcholine_mg"`
	CholineGlycerophosphocholineMg *float64 `json:"choline_glycerophosphocholine_mg"`
	CholineSphingomyelinMg         *float64 `json:"choline_sphingomyelin_mg"`
	AlanineG                       *float64 `json:"alanine_g"`
	ArginineG                      *float64 `json:"arginine_g"`
	AsparticAcidG                  *float64 `json:"aspartic_acid_g"`
	CystineG                       *float64 `json:"cystine_g"`
	GlutamicAcidG                  *float64 `json:"glutamic_acid_g"`
	GlycineG                       *float64 `json:"glycine_g"`
	HistidineG                     *float64 `json:"histidine_g"`
	HydroxyprolineG                *float64 `json:"hydroxyproline_g"`
	IsoleucineG                    *float64 `json:"isoleucine_g"`
	LeucineG                       *float64 `json:"leucine_g"`
	LysineG                        *float64 `json:"lysine_g"`
	MethionineG                    *float64 `json:"methionine_g"`
	PhenylalanineG                 *float64 `json:"phenylalanine_g"`
	ProlineG                       *float64 `json:"proline_g"`
	SerineG                        *float64 `json:"serine_g"`
	ThreonineG                     *float64 `json:"threonine_g"`
	TryptophanG                    *float64 `json:"tryptophan_g"`
	TyrosineG                      *float64 `json:"tyrosine_g"`
	ValineG                        *float64 `json:"valine_g"`
}

// NutrientFields is the canonical ordered list of all 169 nutrient SQL/JSON column names.
var NutrientFields = []string{
	"water_g",
	"ash_g",
	"alcohol_g",
	"beta_hydroxybutyrate_g",
	"oxalate_mg",
	"phytate_mg",
	"calories_kcal",
	"energy_kj",
	"protein_g",
	"carbs_g",
	"net_carbs_g",
	"starch_g",
	"fat_g",
	"sugar_g",
	"allulose_g",
	"fructose_g",
	"galactose_g",
	"glucose_g",
	"lactose_g",
	"maltose_g",
	"sucrose_g",
	"sugar_alcohol_g",
	"added_sugar_g",
	"saturated_fat_g",
	"trans_fat_g",
	"monounsaturated_fat_g",
	"polyunsaturated_fat_g",
	"omega_3_g",
	"alpha_linolenic_acid_g",
	"dha_g",
	"epa_g",
	"omega_6_g",
	"arachidonic_acid_g",
	"linoleic_acid_g",
	"butyric_acid_g",
	"caproic_acid_g",
	"caprylic_acid_g",
	"capric_acid_g",
	"lauric_acid_g",
	"myristic_acid_g",
	"pentadecylic_acid_g",
	"palmitic_acid_g",
	"margaric_acid_g",
	"stearic_acid_g",
	"arachidic_acid_g",
	"behenic_acid_g",
	"lignoceric_acid_g",
	"myristoleic_acid_g",
	"pentadecenoic_acid_g",
	"palmitoleic_acid_g",
	"sapienic_acid_g",
	"heptadecenoic_acid_g",
	"oleic_acid_g",
	"oleic_acid_cis_g",
	"gondoic_acid_g",
	"docosenoic_acid_g",
	"erucic_acid_g",
	"nervonic_acid_g",
	"pufa_18_2_g",
	"conjugated_linoleic_acid_g",
	"pufa_18_3_g",
	"gamma_linolenic_acid_g",
	"pufa_18_3i_g",
	"stearidonic_acid_g",
	"eicosadienoic_acid_g",
	"pufa_20_3_g",
	"eicosatrienoic_acid_g",
	"dihomo_gamma_linolenic_acid_g",
	"adrenic_acid_g",
	"dpa_g",
	"trans_monoenoic_fat_g",
	"trans_palmitoleic_acid_g",
	"trans_oleic_acid_g",
	"trans_erucic_acid_g",
	"trans_linoleic_acid_g",
	"trans_polyenoic_fat_g",
	"fiber_g",
	"insoluble_fiber_g",
	"soluble_fiber_g",
	"cholesterol_mg",
	"phytosterol_mg",
	"caffeine_mg",
	"theobromine_mg",
	"betaine_mg",
	"sodium_mg",
	"potassium_mg",
	"calcium_mg",
	"iron_mg",
	"magnesium_mg",
	"zinc_mg",
	"phosphorus_mg",
	"copper_mg",
	"manganese_mg",
	"selenium_ug",
	"chromium_ug",
	"fluoride_ug",
	"iodine_ug",
	"molybdenum_ug",
	"vitamin_a_ug",
	"vitamin_a_iu",
	"retinol_ug",
	"beta_carotene_ug",
	"cis_beta_carotene_ug",
	"trans_beta_carotene_ug",
	"alpha_carotene_ug",
	"gamma_carotene_ug",
	"beta_cryptoxanthin_ug",
	"alpha_cryptoxanthin_ug",
	"lycopene_ug",
	"cis_lycopene_ug",
	"trans_lycopene_ug",
	"lutein_ug",
	"lutein_zeaxanthin_ug",
	"cis_lutein_zeaxanthin_ug",
	"vitamin_c_mg",
	"vitamin_d_ug",
	"vitamin_d_iu",
	"vitamin_d2_ug",
	"vitamin_d3_ug",
	"vitamin_d3_25_hydroxy_ug",
	"vitamin_d4_ug",
	"vitamin_e_mg",
	"vitamin_e_added_mg",
	"beta_tocopherol_mg",
	"gamma_tocopherol_mg",
	"delta_tocopherol_mg",
	"alpha_tocotrienol_mg",
	"beta_tocotrienol_mg",
	"gamma_tocotrienol_mg",
	"delta_tocotrienol_mg",
	"vitamin_k_ug",
	"dihydrophylloquinone_ug",
	"menaquinone_4_ug",
	"menaquinone_7_ug",
	"thiamin_mg",
	"riboflavin_mg",
	"vitamin_b6_mg",
	"vitamin_b12_ug",
	"niacin_mg",
	"pantothenic_acid_mg",
	"biotin_ug",
	"folate_ug",
	"folic_acid_ug",
	"folate_food_ug",
	"folate_dfe_ug",
	"folate_5_mthf_ug",
	"folate_10_formyl_ug",
	"folate_5_formyl_ug",
	"vitamin_b12_added_ug",
	"choline_mg",
	"choline_free_mg",
	"choline_phosphocholine_mg",
	"choline_phosphatidylcholine_mg",
	"choline_glycerophosphocholine_mg",
	"choline_sphingomyelin_mg",
	"alanine_g",
	"arginine_g",
	"aspartic_acid_g",
	"cystine_g",
	"glutamic_acid_g",
	"glycine_g",
	"histidine_g",
	"hydroxyproline_g",
	"isoleucine_g",
	"leucine_g",
	"lysine_g",
	"methionine_g",
	"phenylalanine_g",
	"proline_g",
	"serine_g",
	"threonine_g",
	"tryptophan_g",
	"tyrosine_g",
	"valine_g",
}

// NutrientFieldIndex maps each nutrient column name to its index in NutrientFields.
var NutrientFieldIndex = func() map[string]int {
	m := make(map[string]int, len(NutrientFields))
	for i, name := range NutrientFields {
		m[name] = i
	}
	return m
}()

// FieldPtrs returns pointers to each *float64 field in NutrientFields order.
// Useful for zero-reflection SQL scanning and generic iteration.
func (n *NutrientsPer100) FieldPtrs() []**float64 {
	return []**float64{
		&n.WaterG,
		&n.AshG,
		&n.AlcoholG,
		&n.BetaHydroxybutyrateG,
		&n.OxalateMg,
		&n.PhytateMg,
		&n.CaloriesKcal,
		&n.EnergyKj,
		&n.ProteinG,
		&n.CarbsG,
		&n.NetCarbsG,
		&n.StarchG,
		&n.FatG,
		&n.SugarG,
		&n.AlluloseG,
		&n.FructoseG,
		&n.GalactoseG,
		&n.GlucoseG,
		&n.LactoseG,
		&n.MaltoseG,
		&n.SucroseG,
		&n.SugarAlcoholG,
		&n.AddedSugarG,
		&n.SaturatedFatG,
		&n.TransFatG,
		&n.MonounsaturatedFatG,
		&n.PolyunsaturatedFatG,
		&n.Omega3G,
		&n.AlphaLinolenicAcidG,
		&n.DHAG,
		&n.EPAG,
		&n.Omega6G,
		&n.ArachidonicAcidG,
		&n.LinoleicAcidG,
		&n.ButyricAcidG,
		&n.CaproicAcidG,
		&n.CaprylicAcidG,
		&n.CapricAcidG,
		&n.LauricAcidG,
		&n.MyristicAcidG,
		&n.PentadecylicAcidG,
		&n.PalmiticAcidG,
		&n.MargaricAcidG,
		&n.StearicAcidG,
		&n.ArachidicAcidG,
		&n.BehenicAcidG,
		&n.LignocericAcidG,
		&n.MyristoleicAcidG,
		&n.PentadecenoicAcidG,
		&n.PalmitoleicAcidG,
		&n.SapienicAcidG,
		&n.HeptadecenoicAcidG,
		&n.OleicAcidG,
		&n.OleicAcidCisG,
		&n.GondoicAcidG,
		&n.DocosenoicAcidG,
		&n.ErucicAcidG,
		&n.NervonicAcidG,
		&n.PUFA182G,
		&n.ConjugatedLinoleicAcidG,
		&n.PUFA183G,
		&n.GammaLinolenicAcidG,
		&n.PUFA183iG,
		&n.StearidonicAcidG,
		&n.EicosadienoicAcidG,
		&n.PUFA203G,
		&n.EicosatrienoicAcidG,
		&n.DihomoGammaLinolenicAcidG,
		&n.AdrenicAcidG,
		&n.DPAG,
		&n.TransMonoenoicFatG,
		&n.TransPalmitoleicAcidG,
		&n.TransOleicAcidG,
		&n.TransErucicAcidG,
		&n.TransLinoleicAcidG,
		&n.TransPolyenoicFatG,
		&n.FiberG,
		&n.InsolubleFiberG,
		&n.SolubleFiberG,
		&n.CholesterolMg,
		&n.PhytosterolMg,
		&n.CaffeineMg,
		&n.TheobromineMg,
		&n.BetaineMg,
		&n.SodiumMg,
		&n.PotassiumMg,
		&n.CalciumMg,
		&n.IronMg,
		&n.MagnesiumMg,
		&n.ZincMg,
		&n.PhosphorusMg,
		&n.CopperMg,
		&n.ManganeseMg,
		&n.SeleniumUg,
		&n.ChromiumUg,
		&n.FluorideUg,
		&n.IodineUg,
		&n.MolybdenumUg,
		&n.VitaminAUg,
		&n.VitaminAIU,
		&n.RetinolUg,
		&n.BetaCaroteneUg,
		&n.CisBetaCaroteneUg,
		&n.TransBetaCaroteneUg,
		&n.AlphaCaroteneUg,
		&n.GammaCaroteneUg,
		&n.BetaCryptoxanthinUg,
		&n.AlphaCryptoxanthinUg,
		&n.LycopeneUg,
		&n.CisLycopeneUg,
		&n.TransLycopeneUg,
		&n.LuteinUg,
		&n.LuteinZeaxanthinUg,
		&n.CisLuteinZeaxanthinUg,
		&n.VitaminCMg,
		&n.VitaminDUg,
		&n.VitaminDIU,
		&n.VitaminD2Ug,
		&n.VitaminD3Ug,
		&n.VitaminD325HydroxyUg,
		&n.VitaminD4Ug,
		&n.VitaminEMg,
		&n.VitaminEAddedMg,
		&n.BetaTocopherolMg,
		&n.GammaTocopherolMg,
		&n.DeltaTocopherolMg,
		&n.AlphaTocotrienolMg,
		&n.BetaTocotrienolMg,
		&n.GammaTocotrienolMg,
		&n.DeltaTocotrienolMg,
		&n.VitaminKUg,
		&n.DihydrophylloquinoneUg,
		&n.Menaquinone4Ug,
		&n.Menaquinone7Ug,
		&n.ThiaminMg,
		&n.RiboflavinMg,
		&n.VitaminB6Mg,
		&n.VitaminB12Ug,
		&n.NiacinMg,
		&n.PantothenicAcidMg,
		&n.BiotinUg,
		&n.FolateUg,
		&n.FolicAcidUg,
		&n.FolateFoodUg,
		&n.FolateDFEUg,
		&n.Folate5MTHFUg,
		&n.Folate10FormylUg,
		&n.Folate5FormylUg,
		&n.VitaminB12AddedUg,
		&n.CholineMg,
		&n.CholineFreeMg,
		&n.CholinePhosphocholineMg,
		&n.CholinePhosphatidylcholineMg,
		&n.CholineGlycerophosphocholineMg,
		&n.CholineSphingomyelinMg,
		&n.AlanineG,
		&n.ArginineG,
		&n.AsparticAcidG,
		&n.CystineG,
		&n.GlutamicAcidG,
		&n.GlycineG,
		&n.HistidineG,
		&n.HydroxyprolineG,
		&n.IsoleucineG,
		&n.LeucineG,
		&n.LysineG,
		&n.MethionineG,
		&n.PhenylalanineG,
		&n.ProlineG,
		&n.SerineG,
		&n.ThreonineG,
		&n.TryptophanG,
		&n.TyrosineG,
		&n.ValineG,
	}
}

// ScanDests returns []any suitable for passing to sql.Row.Scan for all 169 nutrient columns.
func (n *NutrientsPer100) ScanDests() []any {
	ptrs := n.FieldPtrs()
	out := make([]any, len(ptrs))
	for i, p := range ptrs {
		out[i] = p
	}
	return out
}

// SQLValues returns []any of the 169 nutrient values (*float64, nil becomes SQL NULL).
func (n *NutrientsPer100) SQLValues() []any {
	ptrs := n.FieldPtrs()
	out := make([]any, len(ptrs))
	for i, p := range ptrs {
		if *p == nil {
			out[i] = nil
		} else {
			out[i] = **p
		}
	}
	return out
}

// Get returns the value of a nutrient by its canonical field name.
func (n *NutrientsPer100) Get(name string) *float64 {
	idx, ok := NutrientFieldIndex[name]
	if !ok {
		return nil
	}
	return *n.FieldPtrs()[idx]
}

// Set assigns a nutrient by its canonical field name. Returns false if unknown.
func (n *NutrientsPer100) Set(name string, val *float64) bool {
	idx, ok := NutrientFieldIndex[name]
	if !ok {
		return false
	}
	if val == nil {
		*n.FieldPtrs()[idx] = nil
		return true
	}
	if math.IsNaN(*val) || math.IsInf(*val, 0) {
		return false
	}
	v := *val
	*n.FieldPtrs()[idx] = &v
	return true
}

// SetFloat sets a nutrient to a concrete float64 value.
func (n *NutrientsPer100) SetFloat(name string, val float64) bool {
	return n.Set(name, &val)
}

// ToMap returns a map with all 169 keys (matching Python model_dump()).
func (n *NutrientsPer100) ToMap() map[string]*float64 {
	ptrs := n.FieldPtrs()
	m := make(map[string]*float64, len(NutrientFields))
	for i, name := range NutrientFields {
		if *ptrs[i] != nil {
			v := **ptrs[i]
			m[name] = &v
		} else {
			m[name] = nil
		}
	}
	return m
}

// ToNonNilMap returns a map containing only non-nil nutrient values.
func (n *NutrientsPer100) ToNonNilMap() map[string]float64 {
	ptrs := n.FieldPtrs()
	m := make(map[string]float64)
	for i, name := range NutrientFields {
		if *ptrs[i] != nil {
			m[name] = **ptrs[i]
		}
	}
	return m
}

// NutrientsFromMap populates a NutrientsPer100 from a JSON/map representation.
func NutrientsFromMap(m map[string]any) NutrientsPer100 {
	var n NutrientsPer100
	ptrs := n.FieldPtrs()
	for k, raw := range m {
		idx, ok := NutrientFieldIndex[k]
		if !ok || raw == nil {
			continue
		}
		var f float64
		switch v := raw.(type) {
		case float64:
			f = v
		case float32:
			f = float64(v)
		case int:
			f = float64(v)
		case int64:
			f = float64(v)
		case json.Number:
			parsed, err := v.Float64()
			if err != nil {
				continue
			}
			f = parsed
		default:
			continue
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			continue
		}
		val := f
		*ptrs[idx] = &val
	}
	return n
}

// CountPopulated returns the number of non-nil nutrient fields.
func (n *NutrientsPer100) CountPopulated() int {
	count := 0
	for _, p := range n.FieldPtrs() {
		if *p != nil {
			count++
		}
	}
	return count
}

// Float64Ptr returns a pointer to a float64 copy.
func Float64Ptr(v float64) *float64 { return &v }

// Clone returns a deep copy of NutrientsPer100.
func (n NutrientsPer100) Clone() NutrientsPer100 {
	var out NutrientsPer100
	src := n.FieldPtrs()
	dst := out.FieldPtrs()
	for i := range src {
		if *src[i] != nil {
			v := **src[i]
			*dst[i] = &v
		}
	}
	return out
}

// UnmarshalNutrientsJSON parses a JSON object into NutrientsPer100.
func UnmarshalNutrientsJSON(raw string) (NutrientsPer100, error) {
	if raw == "" {
		return NutrientsPer100{}, nil
	}
	var n NutrientsPer100
	if err := json.Unmarshal([]byte(raw), &n); err != nil {
		return NutrientsPer100{}, fmt.Errorf("unmarshal nutrients json: %w", err)
	}
	return n, nil
}

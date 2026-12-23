package cli

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const (
	// PoundsPerKilogram is the exact conversion factor used by weight CLI commands.
	PoundsPerKilogram = 2.2046226218
)

var (
	validMeals         = []string{"breakfast", "lunch", "dinner", "snack"}
	validAmountMethods = []string{"measured", "estimated", "unspecified"}
	validHTTPMethods   = []string{"GET", "POST", "PATCH", "DELETE"}
)

func diaryPortion(entry map[string]any) string {
	base := fmt.Sprintf("%s %s", formatNumber(asOptionalFloat(entry, "amount")), asString(entry, "unit"))
	customQty := asOptionalFloat(entry, "custom_quantity")
	customUnit, hasCustomUnit := asOptionalString(entry, "custom_unit_name")
	if customQty == nil || !hasCustomUnit {
		return base
	}
	return fmt.Sprintf("%s %s [%s]", formatNumber(customQty), customUnit, base)
}

func macroSummary(nutrients map[string]any) string {
	calories := formatNumber(asOptionalFloat(nutrients, "calories_kcal"))
	protein := formatNumber(asOptionalFloat(nutrients, "protein_g"))
	carbs := formatNumber(asOptionalFloat(nutrients, "carbs_g"))
	fat := formatNumber(asOptionalFloat(nutrients, "fat_g"))
	return fmt.Sprintf("%s kcal | P %sg C %sg F %sg", calories, protein, carbs, fat)
}

func validateAPIPath(path string) error {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return errors.New("invalid PATH: must start with one /, for example /events")
	}
	if strings.Contains(path, "?") {
		return errors.New("invalid PATH: must not contain a query string; use --param KEY=VALUE")
	}
	return nil
}

func parseQueryParams(values []string) ([]QueryParam, error) {
	params := make([]QueryParam, 0, len(values))
	for _, value := range values {
		key, item, ok := strings.Cut(value, "=")
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid --param: %q must use KEY=VALUE syntax", value)
		}
		params = append(params, QueryParam{Key: key, Value: item})
	}
	return params, nil
}

func readJSONObject(
	cmd *cobra.Command,
	data string,
	dataFile string,
	dataSet bool,
	dataFileSet bool,
	required bool,
) (map[string]any, error) {
	if dataSet && dataFileSet {
		return nil, errors.New("--data and --data-file cannot be combined")
	}
	if !dataSet && !dataFileSet {
		if required {
			return nil, errors.New("provide --data or --data-file")
		}
		return nil, nil
	}

	var raw []byte
	if dataSet {
		raw = []byte(data)
	} else {
		var err error
		if dataFile == "-" {
			raw, err = io.ReadAll(cmd.InOrStdin())
		} else {
			raw, err = os.ReadFile(dataFile)
		}
		if err != nil {
			return nil, fmt.Errorf("could not read --data-file %s: %w", dataFile, err)
		}
	}

	parsed, err := decodeJSONValue(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid --data/--data-file: invalid JSON: %w", err)
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return nil, errors.New("invalid --data/--data-file: must contain a JSON object")
	}
	return obj, nil
}

func validateChoice(value string, allowed []string, flagName string) error {
	if !slices.Contains(allowed, value) {
		return fmt.Errorf("invalid %s %q: must be one of %s", flagName, value, strings.Join(allowed, ", "))
	}
	return nil
}

func validateIntRange(value, minVal, maxVal int, flagName string) error {
	if value < minVal || value > maxVal {
		return fmt.Errorf("invalid %s %d: must be between %d and %d", flagName, value, minVal, maxVal)
	}
	return nil
}

func validateNonNegativeInt(value int, flagName string) error {
	if value < 0 {
		return fmt.Errorf("invalid %s %d: must be at least 0", flagName, value)
	}
	return nil
}

func validatePositiveFloat(value float64, flagName string) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return fmt.Errorf("invalid %s %v: must be greater than 0", flagName, value)
	}
	return nil
}

// --- Top-level nutrition commands ---

func newHealthCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "health",
		Short: "Check whether the Nutrition Tracker API is available.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			data, err := ctx.Client.Request(cmd.Context(), "GET", "/health", nil, nil)
			if err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			m := asMap(data)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Nutrition Tracker %s: %s\n", asString(m, "version"), asString(m, "status"))
			return nil
		},
	}
}

func newQueryCmd(state *clientState) *cobra.Command {
	var rawParams []string
	cmd := &cobra.Command{
		Use:   "query PATH",
		Short: "GET raw JSON from a read-only API PATH.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := args[0]
			if err := validateAPIPath(path); err != nil {
				return err
			}
			params, err := parseQueryParams(rawParams)
			if err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			data, err := ctx.Client.Request(cmd.Context(), "GET", path, params, nil)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), data)
		},
	}
	cmd.Flags().StringArrayVarP(&rawParams, "param", "p", nil, "Query parameter (KEY=VALUE); repeat for multiple or repeated values.")
	return cmd
}

func newRequestCmd(state *clientState) *cobra.Command {
	var (
		rawParams []string
		dataStr   string
		dataFile  string
	)
	cmd := &cobra.Command{
		Use:   "request METHOD PATH",
		Short: "Call any API endpoint with an authenticated HTTP METHOD.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			method := strings.ToUpper(args[0])
			if err := validateChoice(method, validHTTPMethods, "METHOD"); err != nil {
				return err
			}
			path := args[1]
			if err := validateAPIPath(path); err != nil {
				return err
			}
			params, err := parseQueryParams(rawParams)
			if err != nil {
				return err
			}
			body, err := readJSONObject(
				cmd,
				dataStr,
				dataFile,
				cmd.Flags().Changed("data"),
				cmd.Flags().Changed("data-file"),
				false,
			)
			if err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			var reqBody any
			if body != nil {
				reqBody = body
			}
			result, err := ctx.Client.Request(cmd.Context(), method, path, params, reqBody)
			if err != nil {
				return err
			}
			if result == nil {
				return writeJSON(cmd.OutOrStdout(), map[string]any{"status": "ok"})
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringArrayVarP(&rawParams, "param", "p", nil, "Query parameter (KEY=VALUE); repeat for multiple or repeated values.")
	cmd.Flags().StringVar(&dataStr, "data", "", "JSON request object.")
	cmd.Flags().StringVar(&dataFile, "data-file", "", "Read the JSON request object from a file, or - for stdin.")
	return cmd
}

// --- foods group ---

func newFoodsCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "foods",
		Short: "Search and inspect the food catalog.",
	}
	cmd.AddCommand(
		newFoodsSearchCmd(state),
		newFoodsGetCmd(state),
		newFoodsBarcodeCmd(state),
		newFoodsSourcesCmd(state),
		newFoodsCreateCmd(state),
		newFoodsUpdateCmd(state),
		newFoodsDeleteCmd(state),
	)
	return cmd
}

func newFoodsSearchCmd(state *clientState) *cobra.Command {
	var (
		source string
		limit  int
		offset int
	)
	cmd := &cobra.Command{
		Use:   "search QUERY",
		Short: "Search foods by name or brand.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateIntRange(limit, 1, 100, "--limit"); err != nil {
				return err
			}
			if err := validateNonNegativeInt(offset, "--offset"); err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			query := args[0]
			data, err := ctx.Client.Request(
				cmd.Context(),
				"GET",
				"/foods/search",
				[]QueryParam{
					{Key: "q", Value: query},
					{Key: "source", Value: source},
					{Key: "limit", Value: strconv.Itoa(limit)},
					{Key: "offset", Value: strconv.Itoa(offset)},
				},
				nil,
			)
			if err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			items, _ := asSlice(data)
			if len(items) == 0 {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "No foods found for '%s'.\n", query)
				return nil
			}
			for _, item := range items {
				food := asMap(item)
				brand := ""
				if b := asString(food, "brand"); b != "" {
					brand = " - " + b
				}
				_, _ = fmt.Fprintf(
					cmd.OutOrStdout(),
					"[%d] %s%s (%s) | %s / 100g\n",
					asInt(food, "id"),
					asString(food, "name"),
					brand,
					asString(food, "source"),
					macroSummary(food),
				)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&source, "source", "all", "Food catalog source filter.")
	cmd.Flags().IntVar(&limit, "limit", 10, "Maximum results to return (1-100).")
	cmd.Flags().IntVar(&offset, "offset", 0, "Result offset (>=0).")
	return cmd
}

func newFoodsGetCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "get FOOD_ID",
		Short: "Show one food by ID.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			foodID, err := parsePositiveIntArg(args[0], "FOOD_ID")
			if err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			data, err := ctx.Client.Request(cmd.Context(), "GET", fmt.Sprintf("/foods/%d", foodID), nil, nil)
			if err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			food := asMap(data)
			brand := ""
			if b := asString(food, "brand"); b != "" {
				brand = " - " + b
			}
			out := cmd.OutOrStdout()
			_, _ = fmt.Fprintf(out, "[%d] %s%s\n", asInt(food, "id"), asString(food, "name"), brand)
			_, _ = fmt.Fprintf(out, "Source: %s\n", asString(food, "source"))
			_, _ = fmt.Fprintf(out, "Per 100g: %s\n", macroSummary(food))
			if qty := asOptionalFloat(food, "serving_quantity"); qty != nil && *qty != 0 {
				if unit := asString(food, "serving_unit"); unit != "" {
					_, _ = fmt.Fprintf(out, "Serving: %s %s\n", formatNumber(qty), unit)
				}
			}
			return nil
		},
	}
}

func newFoodsBarcodeCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "barcode BARCODE",
		Short: "Look up a food by UPC or EAN barcode.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			data, err := ctx.Client.Request(cmd.Context(), "GET", "/foods/barcode/"+args[0], nil, nil)
			if err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			food := asMap(data)
			_, _ = fmt.Fprintf(
				cmd.OutOrStdout(),
				"[%d] %s (%s) | %s / 100g\n",
				asInt(food, "id"),
				asString(food, "name"),
				asString(food, "source"),
				macroSummary(food),
			)
			return nil
		},
	}
}

func newFoodsSourcesCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "sources",
		Short: "List catalog data sources.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			data, err := ctx.Client.Request(cmd.Context(), "GET", "/foods/sources", nil, nil)
			if err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			items, _ := asSlice(data)
			for _, item := range items {
				src := asMap(item)
				_, _ = fmt.Fprintf(
					cmd.OutOrStdout(),
					"%s: %s (tier %d, %s foods)\n",
					asString(src, "code"),
					asString(src, "label"),
					asInt(src, "tier"),
					formatIntCommas(asInt(src, "food_count")),
				)
			}
			return nil
		},
	}
}

func newFoodsCreateCmd(state *clientState) *cobra.Command {
	var dataStr, dataFile string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a custom food from JSON.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			body, err := readJSONObject(cmd, dataStr, dataFile, cmd.Flags().Changed("data"), cmd.Flags().Changed("data-file"), true)
			if err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			res, err := ctx.Client.Request(cmd.Context(), "POST", "/foods", nil, body)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), res)
		},
	}
	cmd.Flags().StringVar(&dataStr, "data", "", "FoodCreate JSON object.")
	cmd.Flags().StringVar(&dataFile, "data-file", "", "Read FoodCreate JSON.")
	return cmd
}

func newFoodsUpdateCmd(state *clientState) *cobra.Command {
	var dataStr, dataFile string
	cmd := &cobra.Command{
		Use:   "update FOOD_ID",
		Short: "Update a custom food from JSON.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			foodID, err := parsePositiveIntArg(args[0], "FOOD_ID")
			if err != nil {
				return err
			}
			body, err := readJSONObject(cmd, dataStr, dataFile, cmd.Flags().Changed("data"), cmd.Flags().Changed("data-file"), true)
			if err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			res, err := ctx.Client.Request(cmd.Context(), "PATCH", fmt.Sprintf("/foods/%d", foodID), nil, body)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), res)
		},
	}
	cmd.Flags().StringVar(&dataStr, "data", "", "FoodUpdate JSON object.")
	cmd.Flags().StringVar(&dataFile, "data-file", "", "Read FoodUpdate JSON.")
	return cmd
}

func newFoodsDeleteCmd(state *clientState) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete FOOD_ID",
		Short: "Delete a custom food.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			foodID, err := parsePositiveIntArg(args[0], "FOOD_ID")
			if err != nil {
				return err
			}
			if !yes {
				if err := confirmAction(cmd, fmt.Sprintf("Delete custom food %d?", foodID)); err != nil {
					return err
				}
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			if _, err := ctx.Client.Request(cmd.Context(), "DELETE", fmt.Sprintf("/foods/%d", foodID), nil, nil); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Deleted custom food %d.\n", foodID)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Delete without confirmation.")
	return cmd
}

// --- diary group ---

func newDiaryCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "diary",
		Short: "Log and inspect food diary entries.",
	}
	cmd.AddCommand(
		newDiaryShowCmd(state),
		newDiarySearchCmd(state),
		newDiaryAddCmd(state),
		newDiaryUpdateCmd(state),
		newDiaryDeleteCmd(state),
	)
	return cmd
}

func newDiaryShowCmd(state *clientState) *cobra.Command {
	var dateStr string
	cmd := &cobra.Command{
		Use:   "show",
		Short: "Show diary entries for a date.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			entryDate := LocalToday()
			var err error
			if cmd.Flags().Changed("date") {
				entryDate, err = ParseLocalDate(dateStr, nil)
				if err != nil {
					return err
				}
			}
			day := FormatISODate(entryDate)
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			data, err := ctx.Client.Request(cmd.Context(), "GET", "/diary/"+day, nil, nil)
			if err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			items, _ := asSlice(data)
			if len(items) == 0 {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "No diary entries for %s.\n", day)
				return nil
			}
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), day)
			for _, item := range items {
				entry := asMap(item)
				_, _ = fmt.Fprintf(
					cmd.OutOrStdout(),
					"[%d] %s: %s - %s | %s\n",
					asInt(entry, "id"),
					asString(entry, "meal_type"),
					asString(entry, "food_name"),
					diaryPortion(entry),
					macroSummary(asMap(entry["nutrients_total"])),
				)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dateStr, "date", "", "Diary date: YYYY-MM-DD, today, yesterday, or tomorrow (default today).")
	return cmd
}

func newDiarySearchCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "search QUERY",
		Short: "Search diary history by food name.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := args[0]
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			data, err := ctx.Client.Request(
				cmd.Context(),
				"GET",
				"/diary/search",
				[]QueryParam{{Key: "q", Value: query}},
				nil,
			)
			if err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			items, _ := asSlice(data)
			if len(items) == 0 {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "No diary entries found for '%s'.\n", query)
				return nil
			}
			for _, item := range items {
				entry := asMap(item)
				_, _ = fmt.Fprintf(
					cmd.OutOrStdout(),
					"[%d] %s %s: %s - %s | %s\n",
					asInt(entry, "id"),
					asString(entry, "date"),
					asString(entry, "meal_type"),
					asString(entry, "food_name"),
					diaryPortion(entry),
					macroSummary(asMap(entry["nutrients_total"])),
				)
			}
			return nil
		},
	}
}

func newDiaryAddCmd(state *clientState) *cobra.Command {
	var (
		mealType       string
		dateStr        string
		whenStr        string
		amountMethod   string
		customQuantity float64
		customUnitName string
	)
	cmd := &cobra.Command{
		Use:   "add FOOD_ID AMOUNT UNIT",
		Short: "Log FOOD_ID with an AMOUNT and UNIT.",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			foodID, err := parsePositiveIntArg(args[0], "FOOD_ID")
			if err != nil {
				return err
			}
			amount, err := parsePositiveFloatArg(args[1], "AMOUNT")
			if err != nil {
				return err
			}
			unit := args[2]

			if err := validateChoice(mealType, validMeals, "--meal"); err != nil {
				return err
			}
			if err := validateChoice(amountMethod, validAmountMethods, "--amount-method"); err != nil {
				return err
			}

			dateSet := cmd.Flags().Changed("date")
			whenSet := cmd.Flags().Changed("when")
			if dateSet && whenSet {
				return errors.New("--date and --when cannot be combined")
			}

			customQtySet := cmd.Flags().Changed("custom-quantity")
			customUnitSet := cmd.Flags().Changed("custom-unit-name")
			if customQtySet != customUnitSet {
				return errors.New("--custom-quantity and --custom-unit-name must be provided together")
			}
			if customQtySet {
				if err := validatePositiveFloat(customQuantity, "--custom-quantity"); err != nil {
					return err
				}
			}

			var day string
			var eatenAt *time.Time
			switch {
			case whenSet:
				t, err := ParseLocalMoment(whenStr, nil)
				if err != nil {
					return err
				}
				eatenAt = &t
				day = FormatISODate(t)
			case dateSet:
				d, err := ParseLocalDate(dateStr, nil)
				if err != nil {
					return err
				}
				day = FormatISODate(d)
			default:
				day = FormatISODate(LocalToday())
			}

			body := map[string]any{
				"food_id":       foodID,
				"amount":        amount,
				"unit":          unit,
				"meal_type":     mealType,
				"amount_method": amountMethod,
			}
			if eatenAt != nil {
				body["eaten_at"] = FormatLocalRFC3339(*eatenAt)
			}
			if customQtySet {
				body["custom_quantity"] = customQuantity
				body["custom_unit_name"] = customUnitName
			}

			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			data, err := ctx.Client.Request(cmd.Context(), "POST", fmt.Sprintf("/diary/%s/entries", day), nil, body)
			if err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			entry := asMap(data)
			_, _ = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Logged %s to %s on %s: %s (%s)\n",
				asString(entry, "food_name"),
				mealType,
				day,
				diaryPortion(entry),
				macroSummary(asMap(entry["nutrients_total"])),
			)
			return nil
		},
	}
	cmd.Flags().StringVar(&mealType, "meal", "snack", "Meal type (breakfast, lunch, dinner, snack).")
	cmd.Flags().StringVar(&dateStr, "date", "", "Diary date: YYYY-MM-DD, today, yesterday, or tomorrow.")
	cmd.Flags().StringVar(&whenStr, "when", "", "Local occurrence time, such as now, '30m ago', or 'yesterday 20:00'.")
	cmd.Flags().StringVar(&amountMethod, "amount-method", "unspecified", "Amount measurement method (measured, estimated, unspecified).")
	cmd.Flags().Float64Var(&customQuantity, "custom-quantity", 0, "Quantity as originally described; requires --custom-unit-name.")
	cmd.Flags().StringVar(&customUnitName, "custom-unit-name", "", "Unit name as originally described; requires --custom-quantity.")
	return cmd
}

func newDiaryUpdateCmd(state *clientState) *cobra.Command {
	var (
		amount          float64
		unit            string
		mealType        string
		amountMethod    string
		customQuantity  float64
		customUnitName  string
		clearCustomUnit bool
		whenStr         string
	)
	cmd := &cobra.Command{
		Use:   "update ENTRY_ID",
		Short: "Update a diary entry.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entryID, err := parsePositiveIntArg(args[0], "ENTRY_ID")
			if err != nil {
				return err
			}

			customQtySet := cmd.Flags().Changed("custom-quantity")
			customUnitSet := cmd.Flags().Changed("custom-unit-name")
			if clearCustomUnit && (customQtySet || customUnitSet) {
				return errors.New("--clear-custom-unit cannot be combined with custom unit values")
			}
			if customQtySet != customUnitSet {
				return errors.New("--custom-quantity and --custom-unit-name must be provided together")
			}

			body := map[string]any{}
			if cmd.Flags().Changed("amount") {
				if err := validatePositiveFloat(amount, "--amount"); err != nil {
					return err
				}
				body["amount"] = amount
			}
			if cmd.Flags().Changed("unit") {
				body["unit"] = unit
			}
			if cmd.Flags().Changed("meal") {
				if err := validateChoice(mealType, validMeals, "--meal"); err != nil {
					return err
				}
				body["meal_type"] = mealType
			}
			if cmd.Flags().Changed("amount-method") {
				if err := validateChoice(amountMethod, validAmountMethods, "--amount-method"); err != nil {
					return err
				}
				body["amount_method"] = amountMethod
			}
			if cmd.Flags().Changed("when") {
				t, err := ParseLocalMoment(whenStr, nil)
				if err != nil {
					return err
				}
				body["date"] = FormatISODate(t)
				body["eaten_at"] = FormatLocalRFC3339(t)
			}
			if customQtySet {
				if err := validatePositiveFloat(customQuantity, "--custom-quantity"); err != nil {
					return err
				}
				body["custom_quantity"] = customQuantity
				body["custom_unit_name"] = customUnitName
			} else if clearCustomUnit {
				body["custom_quantity"] = nil
				body["custom_unit_name"] = nil
			}

			if len(body) == 0 {
				return errors.New(
					"provide --amount, --unit, --meal, --amount-method, --when, " +
						"--custom-quantity with --custom-unit-name, or --clear-custom-unit",
				)
			}

			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			res, err := ctx.Client.Request(cmd.Context(), "PATCH", fmt.Sprintf("/diary/entries/%d", entryID), nil, body)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), res)
		},
	}
	cmd.Flags().Float64Var(&amount, "amount", 0, "Updated amount (> 0).")
	cmd.Flags().StringVar(&unit, "unit", "", "Updated unit.")
	cmd.Flags().StringVar(&mealType, "meal", "", "Updated meal type (breakfast, lunch, dinner, snack).")
	cmd.Flags().StringVar(&amountMethod, "amount-method", "", "Updated amount method (measured, estimated, unspecified).")
	cmd.Flags().Float64Var(&customQuantity, "custom-quantity", 0, "Replace the originally described quantity.")
	cmd.Flags().StringVar(&customUnitName, "custom-unit-name", "", "Replace the originally described unit name.")
	cmd.Flags().BoolVar(&clearCustomUnit, "clear-custom-unit", false, "Remove the originally described quantity and unit.")
	cmd.Flags().StringVar(&whenStr, "when", "", "Correct the local occurrence time.")
	return cmd
}

func newDiaryDeleteCmd(state *clientState) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete ENTRY_ID",
		Short: "Delete a diary entry.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entryID, err := parsePositiveIntArg(args[0], "ENTRY_ID")
			if err != nil {
				return err
			}
			if !yes {
				if err := confirmAction(cmd, fmt.Sprintf("Delete diary entry %d?", entryID)); err != nil {
					return err
				}
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			if _, err := ctx.Client.Request(cmd.Context(), "DELETE", fmt.Sprintf("/diary/entries/%d", entryID), nil, nil); err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), map[string]any{"deleted": entryID})
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Deleted diary entry %d.\n", entryID)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Delete without confirmation.")
	return cmd
}

// --- stats group ---

func newStatsCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stats",
		Short: "View nutrition totals.",
	}
	cmd.AddCommand(
		newStatsDailyCmd(state),
		newStatsRangeCmd(state),
	)
	return cmd
}

func newStatsDailyCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "daily [DAY]",
		Short: "Show nutrition totals for DAY (defaults to today).",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			day := LocalToday()
			var err error
			if len(args) == 1 {
				day, err = ParseLocalDate(args[0], nil)
				if err != nil {
					return err
				}
			}
			dayStr := FormatISODate(day)
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			data, err := ctx.Client.Request(cmd.Context(), "GET", "/stats/daily/"+dayStr, nil, nil)
			if err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			m := asMap(data)
			_, _ = fmt.Fprintf(
				cmd.OutOrStdout(),
				"%s: %d entries | %s\n",
				dayStr,
				asInt(m, "entry_count"),
				macroSummary(asMap(m["total"])),
			)
			if actRaw, ok := m["activity"]; ok && actRaw != nil {
				act := asMap(actRaw)
				_, _ = fmt.Fprintf(
					cmd.OutOrStdout(),
					"Activity: %s steps (%s)\n",
					formatIntCommas(asInt(act, "steps")),
					asString(act, "source"),
				)
			}
			return nil
		},
	}
}

func newStatsRangeCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "range START END",
		Short: "Show daily totals from START through END.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			start, err := ParseLocalDate(args[0], nil)
			if err != nil {
				return err
			}
			end, err := ParseLocalDate(args[1], nil)
			if err != nil {
				return err
			}
			if start.After(end) {
				return errors.New("START must not be after END")
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			data, err := ctx.Client.Request(
				cmd.Context(),
				"GET",
				"/stats/range",
				[]QueryParam{
					{Key: "start", Value: FormatISODate(start)},
					{Key: "end", Value: FormatISODate(end)},
				},
				nil,
			)
			if err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			items, _ := asSlice(data)
			if len(items) == 0 {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No diary entries in this date range.")
				return nil
			}
			for _, item := range items {
				day := asMap(item)
				_, _ = fmt.Fprintf(
					cmd.OutOrStdout(),
					"%s: %d entries | %s\n",
					asString(day, "date"),
					asInt(day, "entry_count"),
					macroSummary(asMap(day["total"])),
				)
			}
			return nil
		},
	}
}

// --- weight group ---

func newWeightCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "weight",
		Short: "Log and inspect body weight.",
	}
	cmd.AddCommand(
		newWeightAddCmd(state),
		newWeightUpdateCmd(state),
		newWeightListCmd(state),
		newWeightDeleteCmd(state),
	)
	return cmd
}

func newWeightAddCmd(state *clientState) *cobra.Command {
	var (
		unit    string
		dateStr string
		notes   string
	)
	cmd := &cobra.Command{
		Use:   "add VALUE",
		Short: "Log a body weight measurement.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			val, err := parsePositiveFloatArg(args[0], "VALUE")
			if err != nil {
				return err
			}
			unitLower := strings.ToLower(unit)
			if err := validateChoice(unitLower, []string{"kg", "lb"}, "--unit"); err != nil {
				return err
			}
			entryDate := LocalToday()
			if cmd.Flags().Changed("date") {
				entryDate, err = ParseLocalDate(dateStr, nil)
				if err != nil {
					return err
				}
			}

			weightKG := val
			if unitLower == "lb" {
				weightKG = val / PoundsPerKilogram
			}

			body := map[string]any{
				"date":      FormatISODate(entryDate),
				"weight_kg": weightKG,
			}
			if cmd.Flags().Changed("notes") {
				body["notes"] = notes
			}

			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			data, err := ctx.Client.Request(cmd.Context(), "POST", "/weight", nil, body)
			if err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			m := asMap(data)
			_, _ = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Logged %s kg for %s (entry %d).\n",
				formatNumber(asOptionalFloat(m, "weight_kg")),
				asString(m, "date"),
				asInt(m, "id"),
			)
			return nil
		},
	}
	cmd.Flags().StringVar(&unit, "unit", "kg", "Weight unit (kg or lb).")
	cmd.Flags().StringVar(&dateStr, "date", "", "Measurement date: YYYY-MM-DD, today, yesterday, or tomorrow (default today).")
	cmd.Flags().StringVar(&notes, "notes", "", "Optional notes.")
	return cmd
}

func newWeightUpdateCmd(state *clientState) *cobra.Command {
	var (
		kg    float64
		lb    float64
		notes string
	)
	cmd := &cobra.Command{
		Use:   "update ENTRY_ID",
		Short: "Update a weight entry.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entryID, err := parsePositiveIntArg(args[0], "ENTRY_ID")
			if err != nil {
				return err
			}
			kgSet := cmd.Flags().Changed("kg")
			lbSet := cmd.Flags().Changed("lb")
			if kgSet && lbSet {
				return errors.New("--kg and --lb cannot be combined")
			}

			body := map[string]any{}
			if kgSet {
				if err := validatePositiveFloat(kg, "--kg"); err != nil {
					return err
				}
				body["weight_kg"] = kg
			} else if lbSet {
				if err := validatePositiveFloat(lb, "--lb"); err != nil {
					return err
				}
				body["weight_kg"] = lb / PoundsPerKilogram
			}
			if cmd.Flags().Changed("notes") {
				body["notes"] = notes
			}
			if len(body) == 0 {
				return errors.New("provide --kg, --lb, or --notes")
			}

			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			res, err := ctx.Client.Request(cmd.Context(), "PATCH", fmt.Sprintf("/weight/%d", entryID), nil, body)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), res)
		},
	}
	cmd.Flags().Float64Var(&kg, "kg", 0, "Weight in kilograms (> 0).")
	cmd.Flags().Float64Var(&lb, "lb", 0, "Weight in pounds (> 0).")
	cmd.Flags().StringVar(&notes, "notes", "", "Updated notes.")
	return cmd
}

func newWeightListCmd(state *clientState) *cobra.Command {
	var (
		dateStr  string
		startStr string
		endStr   string
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List weight entries; defaults to today.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dateSet := cmd.Flags().Changed("date")
			startSet := cmd.Flags().Changed("start")
			endSet := cmd.Flags().Changed("end")
			if dateSet && (startSet || endSet) {
				return errors.New("--date cannot be combined with --start or --end")
			}
			if startSet != endSet {
				return errors.New("--start and --end must be used together")
			}

			var params []QueryParam
			if startSet && endSet {
				start, err := ParseLocalDate(startStr, nil)
				if err != nil {
					return err
				}
				end, err := ParseLocalDate(endStr, nil)
				if err != nil {
					return err
				}
				if start.After(end) {
					return errors.New("--start must not be after --end")
				}
				params = []QueryParam{
					{Key: "start", Value: FormatISODate(start)},
					{Key: "end", Value: FormatISODate(end)},
				}
			} else {
				day := LocalToday()
				if dateSet {
					var err error
					day, err = ParseLocalDate(dateStr, nil)
					if err != nil {
						return err
					}
				}
				params = []QueryParam{
					{Key: "date", Value: FormatISODate(day)},
				}
			}

			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			data, err := ctx.Client.Request(cmd.Context(), "GET", "/weight", params, nil)
			if err != nil {
				return err
			}
			if ctx.JSONOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			items, _ := asSlice(data)
			if len(items) == 0 {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No weight entries found.")
				return nil
			}
			for _, item := range items {
				entry := asMap(item)
				notesSuffix := ""
				if n := asString(entry, "notes"); n != "" {
					notesSuffix = " - " + n
				}
				_, _ = fmt.Fprintf(
					cmd.OutOrStdout(),
					"[%d] %s: %s kg%s\n",
					asInt(entry, "id"),
					asString(entry, "date"),
					formatNumber(asOptionalFloat(entry, "weight_kg")),
					notesSuffix,
				)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dateStr, "date", "", "Single date: YYYY-MM-DD, today, yesterday, or tomorrow.")
	cmd.Flags().StringVar(&startStr, "start", "", "Range start date.")
	cmd.Flags().StringVar(&endStr, "end", "", "Range end date.")
	return cmd
}

func newWeightDeleteCmd(state *clientState) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete ENTRY_ID",
		Short: "Delete a weight entry.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entryID, err := parsePositiveIntArg(args[0], "ENTRY_ID")
			if err != nil {
				return err
			}
			if !yes {
				if err := confirmAction(cmd, fmt.Sprintf("Delete weight entry %d?", entryID)); err != nil {
					return err
				}
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			if _, err := ctx.Client.Request(cmd.Context(), "DELETE", fmt.Sprintf("/weight/%d", entryID), nil, nil); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Deleted weight entry %d.\n", entryID)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Delete without confirmation.")
	return cmd
}

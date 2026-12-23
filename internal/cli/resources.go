package cli

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/theontho/nutritiontracker/internal/model"
)

var (
	validInventoryStatuses  = []string{"have", "use_soon", "maybe", "out", "staple"}
	validInventoryLocations = []string{"fridge", "freezer", "pantry", "other"}
	validMealEfforts        = []string{"low", "medium", "high"}
	validShoppingSources    = []string{"manual", "meal_plan", "inventory", "staple_refresh", "suggestion"}
)

func parseMoodLabel(value string) (map[string]any, error) {
	category, rawIntensity, hasSep := strings.Cut(value, ":")
	if !slices.Contains(model.MoodCategories, category) {
		return nil, fmt.Errorf("invalid --mood-label: unknown mood label '%s'", category)
	}
	if !hasSep {
		return map[string]any{"category": category, "intensity": 2}, nil
	}
	intensity, err := strconv.Atoi(rawIntensity)
	if err != nil || intensity < 1 || intensity > 3 {
		return nil, errors.New("invalid --mood-label: intensity must be 1, 2, or 3")
	}
	return map[string]any{"category": category, "intensity": intensity}, nil
}

func outputFormatted(
	cmd *cobra.Command,
	ctx *CLIContext,
	data any,
	formatter func(map[string]any) string,
	empty string,
) error {
	if ctx.JSONOutput {
		return writeJSON(cmd.OutOrStdout(), data)
	}
	if items, isList := asSlice(data); isList {
		if len(items) == 0 {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), empty)
			return nil
		}
		for _, item := range items {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), formatter(asMap(item)))
		}
		return nil
	}
	_, _ = fmt.Fprintln(cmd.OutOrStdout(), formatter(asMap(data)))
	return nil
}

func deleteResource(
	cmd *cobra.Command,
	state *clientState,
	path string,
	label string,
	itemID int64,
	yes bool,
	params []QueryParam,
) error {
	if !yes {
		if err := confirmAction(cmd, fmt.Sprintf("Delete %s %d?", label, itemID)); err != nil {
			return err
		}
	}
	ctx, err := state.resolve(cmd)
	if err != nil {
		return err
	}
	if _, err := ctx.Client.Request(cmd.Context(), "DELETE", path, params, nil); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Deleted %s %d.\n", label, itemID)
	return nil
}

func activityLine(row map[string]any) string {
	anomaly := ""
	if asBool(row, "anomaly_flag") {
		anomaly = " [anomaly]"
	}
	return fmt.Sprintf("%s: %s steps (%s)%s", asString(row, "date"), formatIntCommas(asInt(row, "steps")), asString(row, "source"), anomaly)
}

func eventTypeLine(row map[string]any) string {
	unit := ""
	if u := asString(row, "unit"); u != "" {
		unit = fmt.Sprintf(" (%s)", u)
	}
	privacy := ""
	if asBool(row, "is_private") {
		privacy = " [private]"
	}
	return fmt.Sprintf("[%d] %s%s%s", asInt(row, "id"), asString(row, "name"), unit, privacy)
}

func eventLine(row map[string]any) string {
	at := ""
	if a := asString(row, "at"); a != "" {
		at = " " + a
	}
	valueStr := ""
	if v := asOptionalFloat(row, "value"); v != nil {
		valueStr = " - " + formatNumber(v)
		if u := asString(row, "unit"); u != "" {
			valueStr += " " + u
		}
	}
	return fmt.Sprintf("[%d] %s%s: %s%s", asInt(row, "id"), asString(row, "date"), at, asString(row, "event_type_name"), valueStr)
}

func inventoryLine(row map[string]any) string {
	location := ""
	if loc := asString(row, "location"); loc != "" {
		location = fmt.Sprintf(" (%s)", loc)
	}
	return fmt.Sprintf("[%d] %s - %s%s", asInt(row, "id"), asString(row, "display_name"), asString(row, "status"), location)
}

func mealMatchLine(row map[string]any) string {
	missing := asStringSlice(row, "missing_required_ingredients")
	suffix := ""
	if len(missing) > 0 {
		suffix = "; missing: " + strings.Join(missing, ", ")
	}
	return fmt.Sprintf("[%d] %s - score %s%s", asInt(row, "meal_id"), asString(row, "meal_name"), asString(row, "score"), suffix)
}

// --- activity group ---

func newActivityCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "activity",
		Short: "View and import step activity.",
	}
	cmd.AddCommand(
		newActivityDailyCmd(state),
		newActivityRangeCmd(state),
		newActivityImportStepsCmd(state),
	)
	return cmd
}

func newActivityDailyCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "daily [DAY]",
		Short: "Show activity for DAY (defaults to today).",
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
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", "/activity/daily/"+FormatISODate(day), nil, nil)
			if err != nil {
				return err
			}
			return outputFormatted(cmd, ctx, result, activityLine, "No results.")
		},
	}
}

func newActivityRangeCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "range START END",
		Short: "Show activity from START through END.",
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
			result, err := ctx.Client.Request(
				cmd.Context(),
				"GET",
				"/activity/range",
				[]QueryParam{
					{Key: "start", Value: FormatISODate(start)},
					{Key: "end", Value: FormatISODate(end)},
				},
				nil,
			)
			if err != nil {
				return err
			}
			return outputFormatted(cmd, ctx, result, activityLine, "No activity in this date range.")
		},
	}
}

func newActivityImportStepsCmd(state *clientState) *cobra.Command {
	var (
		source      string
		observedAt  string
		periodStart string
		periodEnd   string
		steps       int
		timezone    string
	)
	cmd := &cobra.Command{
		Use:   "import-steps",
		Short: "Import a cumulative step observation.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateNonNegativeInt(steps, "--steps"); err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(
				cmd.Context(),
				"POST",
				"/imports/activity/steps",
				nil,
				map[string]any{
					"source":            source,
					"observed_at":       observedAt,
					"period_start":      periodStart,
					"period_end":        periodEnd,
					"steps_total_today": steps,
					"timezone":          timezone,
				},
			)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringVar(&source, "source", "", "Activity data source.")
	cmd.Flags().StringVar(&observedAt, "observed-at", "", "Observation ISO timestamp.")
	cmd.Flags().StringVar(&periodStart, "period-start", "", "Period start ISO timestamp.")
	cmd.Flags().StringVar(&periodEnd, "period-end", "", "Period end ISO timestamp.")
	cmd.Flags().IntVar(&steps, "steps", 0, "Cumulative step count (>= 0).")
	cmd.Flags().StringVar(&timezone, "timezone", "", "IANA timezone name.")
	_ = cmd.MarkFlagRequired("source")
	_ = cmd.MarkFlagRequired("observed-at")
	_ = cmd.MarkFlagRequired("period-start")
	_ = cmd.MarkFlagRequired("period-end")
	_ = cmd.MarkFlagRequired("steps")
	_ = cmd.MarkFlagRequired("timezone")
	return cmd
}

// --- journal group ---

func newJournalCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "journal",
		Short: "Create and inspect journal entries.",
	}
	cmd.AddCommand(
		newJournalAddCmd(state),
		newJournalGetCmd(state),
		newJournalRangeCmd(state),
		newJournalUpdateCmd(state),
		newJournalDeleteCmd(state),
	)
	return cmd
}

func newJournalAddCmd(state *clientState) *cobra.Command {
	var (
		dateStr string
		tags    []string
		mood    int
		stress  int
		sleep   int
	)
	cmd := &cobra.Command{
		Use:   "add BODY",
		Short: "Create a journal entry.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entryDate := LocalToday()
			var err error
			if cmd.Flags().Changed("date") {
				entryDate, err = ParseLocalDate(dateStr, nil)
				if err != nil {
					return err
				}
			}
			if tags == nil {
				tags = []string{}
			}
			payload := map[string]any{
				"date": FormatISODate(entryDate),
				"body": args[0],
				"tags": tags,
			}
			if cmd.Flags().Changed("mood") {
				if err := validateIntRange(mood, 1, 10, "--mood"); err != nil {
					return err
				}
				payload["mood_score"] = mood
			}
			if cmd.Flags().Changed("stress") {
				if err := validateIntRange(stress, 1, 10, "--stress"); err != nil {
					return err
				}
				payload["stress_score"] = stress
			}
			if cmd.Flags().Changed("sleep") {
				if err := validateIntRange(sleep, 1, 10, "--sleep"); err != nil {
					return err
				}
				payload["sleep_quality"] = sleep
			}

			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "POST", "/journal", nil, payload)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringVar(&dateStr, "date", "", "Journal date: YYYY-MM-DD, today, yesterday, or tomorrow (default today).")
	cmd.Flags().StringArrayVar(&tags, "tag", nil, "Tag (repeatable).")
	cmd.Flags().IntVar(&mood, "mood", 0, "Mood score (1-10).")
	cmd.Flags().IntVar(&stress, "stress", 0, "Stress score (1-10).")
	cmd.Flags().IntVar(&sleep, "sleep", 0, "Sleep quality score (1-10).")
	return cmd
}

func journalLine(row map[string]any) string {
	return fmt.Sprintf("[%d] %s: %s", asInt(row, "id"), asString(row, "date"), asString(row, "body"))
}

func newJournalGetCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "get [DAY]",
		Short: "Show journal entries for DAY.",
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
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", "/journal/"+FormatISODate(day), nil, nil)
			if err != nil {
				return err
			}
			return outputFormatted(cmd, ctx, result, journalLine, "No journal entries for this date.")
		},
	}
}

func newJournalRangeCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "range START END",
		Short: "Show journal entries from START through END.",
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
			result, err := ctx.Client.Request(
				cmd.Context(),
				"GET",
				"/journal",
				[]QueryParam{
					{Key: "start", Value: FormatISODate(start)},
					{Key: "end", Value: FormatISODate(end)},
				},
				nil,
			)
			if err != nil {
				return err
			}
			return outputFormatted(cmd, ctx, result, journalLine, "No journal entries in this date range.")
		},
	}
}

func newJournalUpdateCmd(state *clientState) *cobra.Command {
	var dataStr, dataFile string
	cmd := &cobra.Command{
		Use:   "update ENTRY_ID",
		Short: "Update a journal entry from JSON.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entryID, err := parsePositiveIntArg(args[0], "ENTRY_ID")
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
			result, err := ctx.Client.Request(cmd.Context(), "PATCH", fmt.Sprintf("/journal/%d", entryID), nil, body)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringVar(&dataStr, "data", "", "JournalEntryUpdate JSON object.")
	cmd.Flags().StringVar(&dataFile, "data-file", "", "Read update JSON.")
	return cmd
}

func newJournalDeleteCmd(state *clientState) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete ENTRY_ID",
		Short: "Delete a journal entry.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entryID, err := parsePositiveIntArg(args[0], "ENTRY_ID")
			if err != nil {
				return err
			}
			return deleteResource(cmd, state, fmt.Sprintf("/journal/%d", entryID), "journal entry", entryID, yes, nil)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Delete without confirmation.")
	return cmd
}

// --- recipes group ---

func newRecipesCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "recipes",
		Short: "Create and inspect recipes.",
	}
	cmd.AddCommand(
		newRecipesListCmd(state),
		newRecipesGetCmd(state),
		newRecipesCreateCmd(state),
		newRecipesUpdateCmd(state),
		newRecipesDeleteCmd(state),
	)
	return cmd
}

func newRecipesListCmd(state *clientState) *cobra.Command {
	var limit, offset int
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List recipes.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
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
			result, err := ctx.Client.Request(
				cmd.Context(),
				"GET",
				"/recipes",
				[]QueryParam{
					{Key: "limit", Value: strconv.Itoa(limit)},
					{Key: "offset", Value: strconv.Itoa(offset)},
				},
				nil,
			)
			if err != nil {
				return err
			}
			return outputFormatted(
				cmd,
				ctx,
				result,
				func(row map[string]any) string {
					return fmt.Sprintf(
						"[%d] %s - %s servings, %sg",
						asInt(row, "id"),
						asString(row, "name"),
						formatNumber(asOptionalFloat(row, "servings")),
						formatNumber(asOptionalFloat(row, "total_weight_g")),
					)
				},
				"No recipes found.",
			)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 20, "Maximum results (1-100).")
	cmd.Flags().IntVar(&offset, "offset", 0, "Result offset (>=0).")
	return cmd
}

func newRecipesGetCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "get RECIPE_ID",
		Short: "Show a recipe.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			recipeID, err := parsePositiveIntArg(args[0], "RECIPE_ID")
			if err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", fmt.Sprintf("/recipes/%d", recipeID), nil, nil)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
}

func newRecipesCreateCmd(state *clientState) *cobra.Command {
	var dataStr, dataFile string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a recipe from JSON.",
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
			result, err := ctx.Client.Request(cmd.Context(), "POST", "/recipes", nil, body)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringVar(&dataStr, "data", "", "RecipeCreate JSON object.")
	cmd.Flags().StringVar(&dataFile, "data-file", "", "Read RecipeCreate JSON.")
	return cmd
}

func newRecipesUpdateCmd(state *clientState) *cobra.Command {
	var dataStr, dataFile string
	cmd := &cobra.Command{
		Use:   "update RECIPE_ID",
		Short: "Update a recipe from JSON.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			recipeID, err := parsePositiveIntArg(args[0], "RECIPE_ID")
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
			result, err := ctx.Client.Request(cmd.Context(), "PATCH", fmt.Sprintf("/recipes/%d", recipeID), nil, body)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringVar(&dataStr, "data", "", "RecipeUpdate JSON object.")
	cmd.Flags().StringVar(&dataFile, "data-file", "", "Read RecipeUpdate JSON.")
	return cmd
}

func newRecipesDeleteCmd(state *clientState) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete RECIPE_ID",
		Short: "Delete a recipe.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			recipeID, err := parsePositiveIntArg(args[0], "RECIPE_ID")
			if err != nil {
				return err
			}
			return deleteResource(cmd, state, fmt.Sprintf("/recipes/%d", recipeID), "recipe", recipeID, yes, nil)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Delete without confirmation.")
	return cmd
}

// --- events group ---

func newEventsCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "events",
		Short: "Define, log, and inspect events.",
	}
	cmd.AddCommand(
		newEventTypesCmd(state),
		newEventsListCmd(state),
		newEventsGetCmd(state),
		newEventsAddCmd(state),
		newEventsUpdateCmd(state),
		newEventsDeleteCmd(state),
		newEventsSummaryCmd(state),
	)
	return cmd
}

func newEventTypesCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "types",
		Short: "Manage event types.",
	}
	cmd.AddCommand(
		newEventTypesListCmd(state),
		newEventTypesGetCmd(state),
		newEventTypesCreateCmd(state),
		newEventTypesUpdateCmd(state),
		newEventTypesDeleteCmd(state),
	)
	return cmd
}

func newEventTypesListCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List event types.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", "/events/types", nil, nil)
			if err != nil {
				return err
			}
			return outputFormatted(cmd, ctx, result, eventTypeLine, "No event types found.")
		},
	}
}

func newEventTypesGetCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "get TYPE_ID",
		Short: "Show an event type.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			typeID, err := parsePositiveIntArg(args[0], "TYPE_ID")
			if err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", fmt.Sprintf("/events/types/%d", typeID), nil, nil)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
}

func newEventTypesCreateCmd(state *clientState) *cobra.Command {
	var (
		unit            string
		notes           string
		isPrivate       bool
		measurementKind string
	)
	cmd := &cobra.Command{
		Use:   "create NAME",
		Short: "Create an event type.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateChoice(measurementKind, model.ValidEventMeasurementKinds, "--measurement-kind"); err != nil {
				return err
			}
			payload := map[string]any{
				"name":             args[0],
				"is_private":       isPrivate,
				"measurement_kind": measurementKind,
			}
			if cmd.Flags().Changed("unit") {
				payload["unit"] = unit
			}
			if cmd.Flags().Changed("notes") {
				payload["notes"] = notes
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "POST", "/events/types", nil, payload)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringVar(&unit, "unit", "", "Optional measurement unit.")
	cmd.Flags().StringVar(&notes, "notes", "", "Optional notes.")
	cmd.Flags().BoolVar(&isPrivate, "private", false, "Mark event type as private.")
	cmd.Flags().StringVar(&measurementKind, "measurement-kind", "generic", "Measurement kind (generic, bristol_stool, urine_color, mood).")
	return cmd
}

func newEventTypesUpdateCmd(state *clientState) *cobra.Command {
	var dataStr, dataFile string
	cmd := &cobra.Command{
		Use:   "update TYPE_ID",
		Short: "Update an event type from JSON.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			typeID, err := parsePositiveIntArg(args[0], "TYPE_ID")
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
			result, err := ctx.Client.Request(cmd.Context(), "PATCH", fmt.Sprintf("/events/types/%d", typeID), nil, body)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringVar(&dataStr, "data", "", "EventTypeUpdate JSON object.")
	cmd.Flags().StringVar(&dataFile, "data-file", "", "Read update JSON.")
	return cmd
}

func newEventTypesDeleteCmd(state *clientState) *cobra.Command {
	var (
		cascade bool
		yes     bool
	)
	cmd := &cobra.Command{
		Use:   "delete TYPE_ID",
		Short: "Delete an event type.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			typeID, err := parsePositiveIntArg(args[0], "TYPE_ID")
			if err != nil {
				return err
			}
			return deleteResource(
				cmd,
				state,
				fmt.Sprintf("/events/types/%d", typeID),
				"event type",
				typeID,
				yes,
				[]QueryParam{{Key: "cascade", Value: strconv.FormatBool(cascade)}},
			)
		},
	}
	cmd.Flags().BoolVar(&cascade, "cascade", false, "Also delete events of this type.")
	cmd.Flags().BoolVar(&yes, "yes", false, "Delete without confirmation.")
	return cmd
}

func newEventsListCmd(state *clientState) *cobra.Command {
	var (
		startStr    string
		endStr      string
		eventTypeID int64
		limit       int
		offset      int
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List events with optional filters.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateIntRange(limit, 1, 500, "--limit"); err != nil {
				return err
			}
			if err := validateNonNegativeInt(offset, "--offset"); err != nil {
				return err
			}

			var start, end time.Time
			var err error
			startSet := cmd.Flags().Changed("start")
			endSet := cmd.Flags().Changed("end")
			if startSet {
				start, err = ParseLocalDate(startStr, nil)
				if err != nil {
					return err
				}
			}
			if endSet {
				end, err = ParseLocalDate(endStr, nil)
				if err != nil {
					return err
				}
			}
			if startSet && endSet && start.After(end) {
				return errors.New("--start must not be after --end")
			}

			params := make([]QueryParam, 0, 5)
			if startSet {
				params = append(params, QueryParam{Key: "start", Value: FormatISODate(start)})
			}
			if endSet {
				params = append(params, QueryParam{Key: "end", Value: FormatISODate(end)})
			}
			if cmd.Flags().Changed("type") {
				params = append(params, QueryParam{Key: "event_type_id", Value: strconv.FormatInt(eventTypeID, 10)})
			}
			params = append(params,
				QueryParam{Key: "limit", Value: strconv.Itoa(limit)},
				QueryParam{Key: "offset", Value: strconv.Itoa(offset)},
			)

			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", "/events", params, nil)
			if err != nil {
				return err
			}
			return outputFormatted(cmd, ctx, result, eventLine, "No events found.")
		},
	}
	cmd.Flags().StringVar(&startStr, "start", "", "Filter start date.")
	cmd.Flags().StringVar(&endStr, "end", "", "Filter end date.")
	cmd.Flags().Int64Var(&eventTypeID, "type", 0, "Filter by event type ID.")
	cmd.Flags().IntVar(&limit, "limit", 100, "Maximum results (1-500).")
	cmd.Flags().IntVar(&offset, "offset", 0, "Result offset (>=0).")
	return cmd
}

func newEventsGetCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "get EVENT_ID",
		Short: "Show an event.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			eventID, err := parsePositiveIntArg(args[0], "EVENT_ID")
			if err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", fmt.Sprintf("/events/%d", eventID), nil, nil)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
}

func newEventsAddCmd(state *clientState) *cobra.Command {
	var (
		dateStr              string
		at                   string
		whenStr              string
		value                float64
		unit                 string
		notes                string
		moodPleasantness     int
		moodEnergy           int
		moodLabels           []string
		moodCaptureMode      string
		moodStress           int
		moodMotivation       int
		moodFunctionalImpact int
		moodContexts         []string
		moodBodyCues         []string
		moodRegulations      []string
		moodDuration         int
	)
	cmd := &cobra.Command{
		Use:   "add EVENT_TYPE_ID",
		Short: "Log an event.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			eventTypeID, err := parsePositiveIntArg(args[0], "EVENT_TYPE_ID")
			if err != nil {
				return err
			}

			f := cmd.Flags()
			whenSet := f.Changed("when")
			dateSet := f.Changed("date")
			atSet := f.Changed("at")

			if whenSet && (dateSet || atSet) {
				return errors.New("--when cannot be combined with --date or --at")
			}

			var eventDate string
			var eventAt *string
			switch {
			case whenSet:
				t, err := ParseLocalMoment(whenStr, nil)
				if err != nil {
					return err
				}
				eventDate = FormatISODate(t)
				clock := FormatLocalClock(t)
				eventAt = &clock
			case !dateSet:
				now := LocalNow()
				eventDate = FormatISODate(now)
				if atSet {
					eventAt = &at
				} else {
					clock := FormatLocalClock(now)
					eventAt = &clock
				}
			default:
				d, err := ParseLocalDate(dateStr, nil)
				if err != nil {
					return err
				}
				eventDate = FormatISODate(d)
				if atSet {
					eventAt = &at
				}
			}

			pleasantSet := f.Changed("mood-pleasantness")
			energySet := f.Changed("mood-energy")
			captureSet := f.Changed("mood-capture-mode")
			stressSet := f.Changed("mood-stress")
			motivationSet := f.Changed("mood-motivation")
			impactSet := f.Changed("mood-functional-impact")
			durationSet := f.Changed("mood-duration")

			hasMoodDetails := len(moodLabels) > 0 ||
				captureSet ||
				stressSet ||
				motivationSet ||
				impactSet ||
				len(moodContexts) > 0 ||
				len(moodBodyCues) > 0 ||
				len(moodRegulations) > 0 ||
				durationSet

			if pleasantSet != energySet {
				return errors.New("--mood-pleasantness and --mood-energy must be provided together")
			}
			if hasMoodDetails && !pleasantSet {
				return errors.New("mood detail options require --mood-pleasantness and --mood-energy")
			}

			payload := map[string]any{
				"event_type_id": eventTypeID,
				"date":          eventDate,
			}
			if eventAt != nil {
				payload["at"] = *eventAt
			}
			if f.Changed("value") {
				payload["value"] = value
			}
			if f.Changed("unit") {
				payload["unit"] = unit
			}
			if f.Changed("notes") {
				payload["notes"] = notes
			}

			if pleasantSet {
				if err := validateIntRange(moodPleasantness, -3, 3, "--mood-pleasantness"); err != nil {
					return err
				}
				if err := validateIntRange(moodEnergy, -2, 2, "--mood-energy"); err != nil {
					return err
				}
				captureMode := "spontaneous"
				if captureSet {
					if err := validateChoice(moodCaptureMode, model.ValidMoodCaptureModes, "--mood-capture-mode"); err != nil {
						return err
					}
					captureMode = moodCaptureMode
				}
				parsedLabels := make([]map[string]any, 0, len(moodLabels))
				for _, item := range moodLabels {
					lbl, err := parseMoodLabel(item)
					if err != nil {
						return err
					}
					parsedLabels = append(parsedLabels, lbl)
				}
				for _, reg := range moodRegulations {
					if err := validateChoice(reg, model.ValidMoodRegulations, "--mood-regulation"); err != nil {
						return err
					}
				}
				contextTags := moodContexts
				if contextTags == nil {
					contextTags = []string{}
				}
				bodyCues := moodBodyCues
				if bodyCues == nil {
					bodyCues = []string{}
				}
				regulations := moodRegulations
				if regulations == nil {
					regulations = []string{}
				}

				moodObj := map[string]any{
					"version":      2,
					"pleasantness": moodPleasantness,
					"energy":       moodEnergy,
					"capture_mode": captureMode,
					"labels":       parsedLabels,
					"context_tags": contextTags,
					"body_cues":    bodyCues,
					"regulation":   regulations,
				}
				if stressSet {
					if err := validateIntRange(moodStress, 0, 4, "--mood-stress"); err != nil {
						return err
					}
					moodObj["stress"] = moodStress
				}
				if motivationSet {
					if err := validateIntRange(moodMotivation, -2, 2, "--mood-motivation"); err != nil {
						return err
					}
					moodObj["motivation"] = moodMotivation
				}
				if impactSet {
					if err := validateIntRange(moodFunctionalImpact, 0, 3, "--mood-functional-impact"); err != nil {
						return err
					}
					moodObj["functional_impact"] = moodFunctionalImpact
				}
				if durationSet {
					if err := validateIntRange(moodDuration, 1, 1440, "--mood-duration"); err != nil {
						return err
					}
					moodObj["duration_minutes"] = moodDuration
				}
				payload["mood"] = moodObj
			}

			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "POST", "/events", nil, payload)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}

	cmd.Flags().StringVar(&dateStr, "date", "", "Event date: YYYY-MM-DD, today, yesterday, or tomorrow.")
	cmd.Flags().StringVar(&at, "at", "", "Event local wall-clock time (HH:MM or HH:MM:SS).")
	cmd.Flags().StringVar(&whenStr, "when", "", "Local occurrence time, such as now, '30m ago', or 'yesterday 20:00'.")
	cmd.Flags().Float64Var(&value, "value", 0, "Optional numeric value.")
	cmd.Flags().StringVar(&unit, "unit", "", "Optional unit.")
	cmd.Flags().StringVar(&notes, "notes", "", "Optional notes.")
	cmd.Flags().IntVar(&moodPleasantness, "mood-pleasantness", 0, "Mood pleasantness (-3 to 3).")
	cmd.Flags().IntVar(&moodEnergy, "mood-energy", 0, "Mood energy (-2 to 2).")
	cmd.Flags().StringArrayVar(&moodLabels, "mood-label", nil, "Mood label CATEGORY[:INTENSITY]; repeat for co-occurring labels (intensity defaults to 2).")
	cmd.Flags().StringVar(&moodCaptureMode, "mood-capture-mode", "", "Mood capture mode (spontaneous, scheduled, reconstructed).")
	cmd.Flags().IntVar(&moodStress, "mood-stress", 0, "Mood stress (0 to 4).")
	cmd.Flags().IntVar(&moodMotivation, "mood-motivation", 0, "Mood motivation (-2 to 2).")
	cmd.Flags().IntVar(&moodFunctionalImpact, "mood-functional-impact", 0, "Mood functional impact (0 to 3).")
	cmd.Flags().StringArrayVar(&moodContexts, "mood-context", nil, "Mood context tag (repeatable).")
	cmd.Flags().StringArrayVar(&moodBodyCues, "mood-body-cue", nil, "Mood body cue (repeatable).")
	cmd.Flags().StringArrayVar(&moodRegulations, "mood-regulation", nil, "Mood regulation strategy (repeatable).")
	cmd.Flags().IntVar(&moodDuration, "mood-duration", 0, "Mood duration in minutes (1 to 1440).")
	return cmd
}

func newEventsUpdateCmd(state *clientState) *cobra.Command {
	var dataStr, dataFile string
	cmd := &cobra.Command{
		Use:   "update EVENT_ID",
		Short: "Update an event from JSON.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			eventID, err := parsePositiveIntArg(args[0], "EVENT_ID")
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
			result, err := ctx.Client.Request(cmd.Context(), "PATCH", fmt.Sprintf("/events/%d", eventID), nil, body)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringVar(&dataStr, "data", "", "EventUpdate JSON object.")
	cmd.Flags().StringVar(&dataFile, "data-file", "", "Read update JSON.")
	return cmd
}

func newEventsDeleteCmd(state *clientState) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete EVENT_ID",
		Short: "Delete an event.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			eventID, err := parsePositiveIntArg(args[0], "EVENT_ID")
			if err != nil {
				return err
			}
			return deleteResource(cmd, state, fmt.Sprintf("/events/%d", eventID), "event", eventID, yes, nil)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Delete without confirmation.")
	return cmd
}

func newEventsSummaryCmd(state *clientState) *cobra.Command {
	var startStr, endStr string
	cmd := &cobra.Command{
		Use:   "summary",
		Short: "Summarize events by type.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var params []QueryParam
			if cmd.Flags().Changed("start") {
				start, err := ParseLocalDate(startStr, nil)
				if err != nil {
					return err
				}
				params = append(params, QueryParam{Key: "start", Value: FormatISODate(start)})
			}
			if cmd.Flags().Changed("end") {
				end, err := ParseLocalDate(endStr, nil)
				if err != nil {
					return err
				}
				params = append(params, QueryParam{Key: "end", Value: FormatISODate(end)})
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", "/events/summary", params, nil)
			if err != nil {
				return err
			}
			return outputFormatted(
				cmd,
				ctx,
				result,
				func(row map[string]any) string {
					line := fmt.Sprintf(
						"%s: %d events, total %s %s",
						asString(row, "event_type_name"),
						asInt(row, "count"),
						formatNumber(asOptionalFloat(row, "total_value")),
						asString(row, "unit"),
					)
					return strings.TrimRight(line, " ")
				},
				"No events found.",
			)
		},
	}
	cmd.Flags().StringVar(&startStr, "start", "", "Summary start date.")
	cmd.Flags().StringVar(&endStr, "end", "", "Summary end date.")
	return cmd
}

// --- kitchen group ---

func newKitchenCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "kitchen",
		Short: "Manage kitchen inventory, meals, and shopping.",
	}
	cmd.AddCommand(
		newKitchenInventoryCmd(state),
		newKitchenMealsCmd(state),
		newKitchenMatchesCmd(state),
		newKitchenShoppingCmd(state),
	)
	return cmd
}

func newKitchenInventoryCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "inventory",
		Short: "Manage kitchen inventory.",
	}
	cmd.AddCommand(
		newKitchenInventoryListCmd(state),
		newKitchenInventoryAddCmd(state),
		newKitchenInventoryDeleteCmd(state),
	)
	return cmd
}

func newKitchenInventoryListCmd(state *clientState) *cobra.Command {
	var (
		status   string
		location string
		category string
		query    string
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List or search inventory.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var params []QueryParam
			if cmd.Flags().Changed("status") {
				params = append(params, QueryParam{Key: "status", Value: status})
			}
			if cmd.Flags().Changed("location") {
				params = append(params, QueryParam{Key: "location", Value: location})
			}
			if cmd.Flags().Changed("category") {
				params = append(params, QueryParam{Key: "category", Value: category})
			}
			if cmd.Flags().Changed("search") {
				params = append(params, QueryParam{Key: "q", Value: query})
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", "/kitchen/inventory", params, nil)
			if err != nil {
				return err
			}
			return outputFormatted(cmd, ctx, result, inventoryLine, "No inventory items found.")
		},
	}
	cmd.Flags().StringVar(&status, "status", "", "Filter by status.")
	cmd.Flags().StringVar(&location, "location", "", "Filter by location.")
	cmd.Flags().StringVar(&category, "category", "", "Filter by category.")
	cmd.Flags().StringVar(&query, "search", "", "Search query.")
	return cmd
}

func newKitchenInventoryAddCmd(state *clientState) *cobra.Command {
	var (
		status   string
		location string
		category string
		notes    string
	)
	cmd := &cobra.Command{
		Use:   "add NAME",
		Short: "Create or update an inventory item.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateChoice(status, validInventoryStatuses, "--status"); err != nil {
				return err
			}
			payload := map[string]any{
				"name":   args[0],
				"status": status,
			}
			if cmd.Flags().Changed("location") {
				if err := validateChoice(location, validInventoryLocations, "--location"); err != nil {
					return err
				}
				payload["location"] = location
			}
			if cmd.Flags().Changed("category") {
				payload["category"] = category
			}
			if cmd.Flags().Changed("notes") {
				payload["notes"] = notes
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "POST", "/kitchen/inventory", nil, payload)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringVar(&status, "status", "have", "Inventory status (have, use_soon, maybe, out, staple).")
	cmd.Flags().StringVar(&location, "location", "", "Storage location (fridge, freezer, pantry, other).")
	cmd.Flags().StringVar(&category, "category", "", "Item category.")
	cmd.Flags().StringVar(&notes, "notes", "", "Optional notes.")
	return cmd
}

func newKitchenInventoryDeleteCmd(state *clientState) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete ITEM_ID",
		Short: "Delete an inventory item.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			itemID, err := parsePositiveIntArg(args[0], "ITEM_ID")
			if err != nil {
				return err
			}
			return deleteResource(cmd, state, fmt.Sprintf("/kitchen/inventory/%d", itemID), "inventory item", itemID, yes, nil)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Delete without confirmation.")
	return cmd
}

func newKitchenMealsCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "meals",
		Short: "Manage favorite meals.",
	}
	cmd.AddCommand(
		newKitchenMealsListCmd(state),
		newKitchenMealsCreateCmd(state),
		newKitchenMealsMadeCmd(state),
	)
	return cmd
}

func newKitchenMealsListCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List favorite meals.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", "/kitchen/meals", nil, nil)
			if err != nil {
				return err
			}
			return outputFormatted(
				cmd,
				ctx,
				result,
				func(row map[string]any) string {
					return fmt.Sprintf(
						"[%d] %s - score %s, made %d times",
						asInt(row, "id"),
						asString(row, "name"),
						asString(row, "favorite_score"),
						asInt(row, "times_made"),
					)
				},
				"No favorite meals found.",
			)
		},
	}
}

func newKitchenMealsCreateCmd(state *clientState) *cobra.Command {
	var dataStr, dataFile string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a favorite meal from JSON.",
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
			result, err := ctx.Client.Request(cmd.Context(), "POST", "/kitchen/meals", nil, body)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringVar(&dataStr, "data", "", "FavoriteMealCreate JSON object.")
	cmd.Flags().StringVar(&dataFile, "data-file", "", "Read meal JSON.")
	return cmd
}

func newKitchenMealsMadeCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "made MEAL_ID",
		Short: "Mark a favorite meal as made.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mealID, err := parsePositiveIntArg(args[0], "MEAL_ID")
			if err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "POST", fmt.Sprintf("/kitchen/meals/%d/made", mealID), nil, nil)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
}

func newKitchenMatchesCmd(state *clientState) *cobra.Command {
	var effort, tag string
	cmd := &cobra.Command{
		Use:   "matches",
		Short: "Rank favorite meals against current inventory.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			payload := map[string]any{}
			if cmd.Flags().Changed("effort") {
				if err := validateChoice(effort, validMealEfforts, "--effort"); err != nil {
					return err
				}
				payload["effort"] = effort
			}
			if cmd.Flags().Changed("tag") {
				payload["tag"] = tag
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "POST", "/kitchen/matches", nil, payload)
			if err != nil {
				return err
			}
			return outputFormatted(cmd, ctx, result, mealMatchLine, "No matching meals found.")
		},
	}
	cmd.Flags().StringVar(&effort, "effort", "", "Filter by effort level (low, medium, high).")
	cmd.Flags().StringVar(&tag, "tag", "", "Filter by tag.")
	return cmd
}

func newKitchenShoppingCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "shopping",
		Short: "Manage the shopping list.",
	}
	cmd.AddCommand(
		newKitchenShoppingListCmd(state),
		newKitchenShoppingAddCmd(state),
		newKitchenShoppingGenerateCmd(state),
		newKitchenShoppingCheckCmd(state),
		newKitchenShoppingUncheckCmd(state),
	)
	return cmd
}

func newKitchenShoppingListCmd(state *clientState) *cobra.Command {
	var checked, unchecked bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List shopping items.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if checked && unchecked {
				return errors.New("--checked and --unchecked cannot be combined")
			}
			var params []QueryParam
			if checked {
				params = append(params, QueryParam{Key: "checked", Value: "true"})
			} else if unchecked {
				params = append(params, QueryParam{Key: "checked", Value: "false"})
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", "/kitchen/shopping-list", params, nil)
			if err != nil {
				return err
			}
			return outputFormatted(
				cmd,
				ctx,
				result,
				func(row map[string]any) string {
					mark := "[ ]"
					if asBool(row, "checked") {
						mark = "[x]"
					}
					return fmt.Sprintf("[%d] %s %s (%s)", asInt(row, "id"), mark, asString(row, "display_name"), asString(row, "source"))
				},
				"No shopping items found.",
			)
		},
	}
	cmd.Flags().BoolVar(&checked, "checked", false, "Show only checked items.")
	cmd.Flags().BoolVar(&unchecked, "unchecked", false, "Show only unchecked items.")
	return cmd
}

func newKitchenShoppingAddCmd(state *clientState) *cobra.Command {
	var (
		source  string
		mealIDs []int64
		notes   string
	)
	cmd := &cobra.Command{
		Use:   "add NAME",
		Short: "Add a shopping-list item.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateChoice(source, validShoppingSources, "--source"); err != nil {
				return err
			}
			ids := mealIDs
			if ids == nil {
				ids = []int64{}
			}
			payload := map[string]any{
				"name":            args[0],
				"source":          source,
				"linked_meal_ids": ids,
			}
			if cmd.Flags().Changed("notes") {
				payload["notes"] = notes
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "POST", "/kitchen/shopping-list", nil, payload)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().StringVar(&source, "source", "manual", "Shopping item source (manual, meal_plan, inventory, staple_refresh, suggestion).")
	cmd.Flags().Int64SliceVar(&mealIDs, "meal-id", nil, "Linked meal ID (repeatable).")
	cmd.Flags().StringVar(&notes, "notes", "", "Optional notes.")
	return cmd
}

func newKitchenShoppingGenerateCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "generate MEAL_IDS...",
		Short: "Generate shopping items for one or more MEAL_IDS.",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mealIDs := make([]int64, 0, len(args))
			for _, raw := range args {
				id, err := parsePositiveIntArg(raw, "MEAL_ID")
				if err != nil {
					return err
				}
				mealIDs = append(mealIDs, id)
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(
				cmd.Context(),
				"POST",
				"/kitchen/shopping-list/generate",
				nil,
				map[string]any{"meal_ids": mealIDs},
			)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
}

func newKitchenShoppingCheckCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "check ITEM_ID",
		Short: "Mark a shopping item checked.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			itemID, err := parsePositiveIntArg(args[0], "ITEM_ID")
			if err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(
				cmd.Context(),
				"PATCH",
				fmt.Sprintf("/kitchen/shopping-list/%d", itemID),
				nil,
				map[string]any{"checked": true},
			)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
}

func newKitchenShoppingUncheckCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "uncheck ITEM_ID",
		Short: "Mark a shopping item unchecked.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			itemID, err := parsePositiveIntArg(args[0], "ITEM_ID")
			if err != nil {
				return err
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(
				cmd.Context(),
				"PATCH",
				fmt.Sprintf("/kitchen/shopping-list/%d", itemID),
				nil,
				map[string]any{"checked": false},
			)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
}

// --- users group ---

func newUsersCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "users",
		Short: "Inspect and administer users.",
	}
	cmd.AddCommand(
		newUsersMeCmd(state),
		newUsersListCmd(state),
		newUsersCreateCmd(state),
		newUsersRotateTokenCmd(state),
	)
	return cmd
}

func newUsersMeCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "me",
		Short: "Show the authenticated user.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", "/users/me", nil, nil)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
}

func newUsersListCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List users (admin only).",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "GET", "/users", nil, nil)
			if err != nil {
				return err
			}
			return outputFormatted(
				cmd,
				ctx,
				result,
				func(row map[string]any) string {
					return fmt.Sprintf("[%d] %s", asInt(row, "id"), asString(row, "name"))
				},
				"No users found.",
			)
		},
	}
}

func newUsersCreateCmd(state *clientState) *cobra.Command {
	return &cobra.Command{
		Use:   "create NAME",
		Short: "Create a user and print its new token (admin only).",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(
				cmd.Context(),
				"POST",
				"/users",
				nil,
				map[string]any{"name": args[0]},
			)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
}

func newUsersRotateTokenCmd(state *clientState) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rotate-token USER_ID",
		Short: "Rotate a user token and print the replacement (admin only).",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			userID, err := parsePositiveIntArg(args[0], "USER_ID")
			if err != nil {
				return err
			}
			if !yes {
				if err := confirmAction(cmd, "Rotate this user token? The old token will stop working"); err != nil {
					return err
				}
			}
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			result, err := ctx.Client.Request(cmd.Context(), "POST", fmt.Sprintf("/users/%d/token", userID), nil, nil)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Rotate without confirmation.")
	return cmd
}

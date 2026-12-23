package cli

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

var (
	timedSetPattern = regexp.MustCompile(`(?i)^(?:[a-z]+\s+)?(\d+)s$`)
	repsSetPattern  = regexp.MustCompile(`(?i)^(bw|(\d+(?:\.\d+)?)(kg|lb)?)x(\d+(?:\.\d+)?)$`)
)

// ParseSet parses shorthand set notation like '135x8', '60kgx5', 'bwx12', '60s', or 'plank 60s'.
func ParseSet(raw string) (map[string]any, error) {
	s := strings.TrimSpace(raw)
	if !strings.ContainsAny(s, "xX") {
		if m := timedSetPattern.FindStringSubmatch(s); m != nil {
			secs, err := strconv.Atoi(m[1])
			if err != nil {
				return nil, fmt.Errorf("cannot parse set: '%s'; use '135x8', '60kgx5', 'bwx12', '60s'", s)
			}
			return map[string]any{
				"duration_seconds": secs,
				"reps":             nil,
			}, nil
		}
	}

	if m := repsSetPattern.FindStringSubmatch(s); m != nil {
		if strings.EqualFold(m[1], "bw") {
			reps, err := strconv.ParseFloat(m[4], 64)
			if err != nil {
				return nil, fmt.Errorf("cannot parse set: '%s'; use '135x8', '60kgx5', 'bwx12', '60s'", s)
			}
			return map[string]any{
				"reps":     reps,
				"set_type": "bodyweight",
			}, nil
		}
		weight, err1 := strconv.ParseFloat(m[2], 64)
		reps, err2 := strconv.ParseFloat(m[4], 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("cannot parse set: '%s'; use '135x8', '60kgx5', 'bwx12', '60s'", s)
		}
		unit := strings.ToLower(m[3])
		if unit == "" {
			unit = "lb"
		}
		return map[string]any{
			"weight":      weight,
			"weight_unit": unit,
			"reps":        reps,
		}, nil
	}

	return nil, fmt.Errorf("cannot parse set: '%s'; use '135x8', '60kgx5', 'bwx12', '60s'", s)
}

func todayOpenSession(ctx context.Context, client *APIClient) (*int64, error) {
	today := FormatISODate(LocalToday())
	data, err := client.Request(
		ctx,
		"GET",
		"/workouts/sessions",
		[]QueryParam{
			{Key: "start", Value: today},
			{Key: "end", Value: today},
		},
		nil,
	)
	if err != nil {
		return nil, err
	}
	sessions, _ := asSlice(data)
	for _, item := range sessions {
		sess := asMap(item)
		if v, ok := sess["ended_at"]; !ok || v == nil || v == "" {
			id := asInt(sess, "id")
			return &id, nil
		}
	}
	return nil, nil
}

func findFirstExercise(ctx context.Context, client *APIClient, query string) (map[string]any, error) {
	data, err := client.Request(
		ctx,
		"GET",
		"/exercises/search",
		[]QueryParam{
			{Key: "q", Value: query},
			{Key: "limit", Value: "1"},
		},
		nil,
	)
	if err != nil {
		return nil, err
	}
	results, _ := asSlice(data)
	if len(results) == 0 {
		return nil, fmt.Errorf("exercise not found: '%s'", query)
	}
	return asMap(results[0]), nil
}

func newWorkoutCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "workout",
		Short: "Workout tracking commands.",
	}
	cmd.AddCommand(
		newWorkoutStartCmd(state),
		newWorkoutTodayCmd(state),
		newWorkoutAddSetCmd(),
		newWorkoutAddBulkCmd(),
		newWorkoutRecentCmd(state),
		newWorkoutProgressCmd(state),
		newWorkoutCloseCmd(),
	)
	return cmd
}

func newWorkoutStartCmd(state *clientState) *cobra.Command {
	var title string
	var dateStr string
	cmd := &cobra.Command{
		Use:   "start",
		Short: "Start a new workout session.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := newWorkoutClient()
			if err != nil {
				return err
			}
			sessionDate := LocalToday()
			if cmd.Flags().Changed("date") {
				sessionDate, err = ParseLocalDate(dateStr, nil)
				if err != nil {
					return err
				}
			}
			body := map[string]any{
				"date": FormatISODate(sessionDate),
			}
			if title != "" {
				body["title"] = title
			}
			data, err := client.Request(cmd.Context(), "POST", "/workouts/sessions", nil, body)
			if err != nil {
				return err
			}
			if state.jsonOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			sess := asMap(data)
			label := asString(sess, "title")
			if label == "" {
				label = asString(sess, "date")
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Session %d started — %s\n", asInt(sess, "id"), label)
			return nil
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "Optional workout session title.")
	cmd.Flags().StringVar(&dateStr, "date", "", "Date: YYYY-MM-DD, today, yesterday, or tomorrow (default today).")
	return cmd
}

func newWorkoutTodayCmd(state *clientState) *cobra.Command {
	var agent bool
	cmd := &cobra.Command{
		Use:   "today",
		Short: "Show today's open workout session.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := newWorkoutClient()
			if err != nil {
				return err
			}
			todayStr := FormatISODate(LocalToday())
			data, err := client.Request(
				cmd.Context(),
				"GET",
				"/workouts/sessions",
				[]QueryParam{
					{Key: "start", Value: todayStr},
					{Key: "end", Value: todayStr},
				},
				nil,
			)
			if err != nil {
				return err
			}
			if agent || state.jsonOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			sessions, _ := asSlice(data)
			if len(sessions) == 0 {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No workout today yet. Use: workout start")
				return nil
			}
			for _, item := range sessions {
				s := asMap(item)
				status := "open"
				if v, ok := s["ended_at"]; ok && v != nil && v != "" {
					status = "closed"
				}
				label := asString(s, "title")
				if label == "" {
					label = asString(s, "date")
				}
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "[%d] %s (%s)\n", asInt(s, "id"), label, status)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&agent, "agent", false, "Output raw JSON.")
	return cmd
}

func newWorkoutAddSetCmd() *cobra.Command {
	var (
		exercise  string
		sessionID int64
		weight    float64
		useLB     bool
		useKG     bool
		reps      float64
		setType   string
	)
	cmd := &cobra.Command{
		Use:   "add-set",
		Short: "Log a single set.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if useLB && useKG {
				return errors.New("--lb and --kg cannot be combined")
			}
			unit := "lb"
			if useKG {
				unit = "kg"
			}

			client, err := newWorkoutClient()
			if err != nil {
				return err
			}
			ex, err := findFirstExercise(cmd.Context(), client, exercise)
			if err != nil {
				return err
			}

			sid := sessionID
			if !cmd.Flags().Changed("session") {
				openID, err := todayOpenSession(cmd.Context(), client)
				if err != nil {
					return err
				}
				if openID == nil {
					return errors.New("no open session today; use: workout start")
				}
				sid = *openID
			}

			body := map[string]any{
				"exercise_template_id": asInt(ex, "id"),
				"set_type":             setType,
			}
			if cmd.Flags().Changed("weight") {
				body["weight"] = weight
				body["weight_unit"] = unit
			}
			if cmd.Flags().Changed("reps") {
				body["reps"] = reps
			}

			data, err := client.Request(
				cmd.Context(),
				"POST",
				fmt.Sprintf("/workouts/sessions/%d/sets", sid),
				nil,
				body,
			)
			if err != nil {
				return err
			}
			res := asMap(data)
			_, _ = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Set logged: %s %s %s x %s\n",
				asString(ex, "name"),
				asString(res, "weight"),
				asString(res, "weight_unit"),
				asString(res, "reps"),
			)
			return nil
		},
	}
	cmd.Flags().StringVar(&exercise, "exercise", "", "Exercise name or query.")
	_ = cmd.MarkFlagRequired("exercise")
	cmd.Flags().Int64Var(&sessionID, "session", 0, "Session ID. Defaults to today's open session.")
	cmd.Flags().Float64Var(&weight, "weight", 0, "Weight lifted.")
	cmd.Flags().BoolVar(&useLB, "lb", false, "Use pounds (default).")
	cmd.Flags().BoolVar(&useKG, "kg", false, "Use kilograms.")
	cmd.Flags().Float64Var(&reps, "reps", 0, "Repetitions completed.")
	cmd.Flags().StringVar(&setType, "type", "working", "Set type.")
	return cmd
}

func newWorkoutAddBulkCmd() *cobra.Command {
	var (
		exercise  string
		sessionID int64
	)
	cmd := &cobra.Command{
		Use:   "add-bulk SETS_STR",
		Short: "Log multiple sets. Example: workout add-bulk --exercise bench '135x8,155x5,165x3'",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			parts := strings.Split(args[0], ",")
			sets := make([]map[string]any, 0, len(parts))
			for _, part := range parts {
				parsed, err := ParseSet(strings.TrimSpace(part))
				if err != nil {
					return err
				}
				sets = append(sets, parsed)
			}

			client, err := newWorkoutClient()
			if err != nil {
				return err
			}
			sid := sessionID
			if !cmd.Flags().Changed("session") {
				openID, err := todayOpenSession(cmd.Context(), client)
				if err != nil {
					return err
				}
				if openID == nil {
					return errors.New("no open session today; use: workout start")
				}
				sid = *openID
			}

			body := map[string]any{
				"exercise_query": exercise,
				"sets":           sets,
			}
			data, err := client.Request(
				cmd.Context(),
				"POST",
				fmt.Sprintf("/workouts/sessions/%d/sets/bulk", sid),
				nil,
				body,
			)
			if err != nil {
				return err
			}
			results, _ := asSlice(data)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Logged %d sets for %s\n", len(results), exercise)
			return nil
		},
	}
	cmd.Flags().StringVar(&exercise, "exercise", "", "Exercise name or query.")
	_ = cmd.MarkFlagRequired("exercise")
	cmd.Flags().Int64Var(&sessionID, "session", 0, "Session ID. Defaults to today's open session.")
	return cmd
}

func newWorkoutRecentCmd(state *clientState) *cobra.Command {
	var (
		exercise string
		limit    int
		agent    bool
	)
	cmd := &cobra.Command{
		Use:   "recent",
		Short: "Show recent sets for an exercise.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := newWorkoutClient()
			if err != nil {
				return err
			}
			ex, err := findFirstExercise(cmd.Context(), client, exercise)
			if err != nil {
				return err
			}
			data, err := client.Request(
				cmd.Context(),
				"GET",
				"/workouts/recent",
				[]QueryParam{
					{Key: "exercise_id", Value: strconv.FormatInt(asInt(ex, "id"), 10)},
					{Key: "limit", Value: strconv.Itoa(limit)},
				},
				nil,
			)
			if err != nil {
				return err
			}
			if agent || state.jsonOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			m := asMap(data)
			sessions, _ := asSlice(m["sessions"])
			for _, item := range sessions {
				s := asMap(item)
				topStr := "—"
				if topRaw, ok := s["top_set"]; ok && topRaw != nil {
					top := asMap(topRaw)
					unit := asString(top, "weight_unit")
					if unit == "" {
						unit = "lb"
					}
					topStr = fmt.Sprintf("%s%s x %s", asString(top, "weight"), unit, asString(top, "reps"))
				}
				_, _ = fmt.Fprintf(
					cmd.OutOrStdout(),
					"  %s — top: %s — vol: %.0f\n",
					asString(s, "date"),
					topStr,
					asFloat(s, "volume"),
				)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&exercise, "exercise", "", "Exercise name or query.")
	_ = cmd.MarkFlagRequired("exercise")
	cmd.Flags().IntVar(&limit, "limit", 5, "Number of recent sessions to show.")
	cmd.Flags().BoolVar(&agent, "agent", false, "Output raw JSON.")
	return cmd
}

func newWorkoutProgressCmd(state *clientState) *cobra.Command {
	var (
		exercise string
		agent    bool
	)
	cmd := &cobra.Command{
		Use:   "progress",
		Short: "Show e1RM progress for an exercise.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := newWorkoutClient()
			if err != nil {
				return err
			}
			ex, err := findFirstExercise(cmd.Context(), client, exercise)
			if err != nil {
				return err
			}
			data, err := client.Request(
				cmd.Context(),
				"GET",
				"/workouts/progress",
				[]QueryParam{
					{Key: "exercise_id", Value: strconv.FormatInt(asInt(ex, "id"), 10)},
				},
				nil,
			)
			if err != nil {
				return err
			}
			if agent || state.jsonOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			m := asMap(data)
			_, _ = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Best e1RM: %.1f lb  Sessions: %d\n",
				asFloat(m, "best_e1rm"),
				asInt(m, "session_count"),
			)
			sessions, _ := asSlice(m["sessions"])
			for _, item := range sessions {
				s := asMap(item)
				_, _ = fmt.Fprintf(
					cmd.OutOrStdout(),
					"  %s — e1RM: %.1f  vol: %.0f\n",
					asString(s, "date"),
					asFloat(s, "estimated_1rm"),
					asFloat(s, "volume"),
				)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&exercise, "exercise", "", "Exercise name or query.")
	_ = cmd.MarkFlagRequired("exercise")
	cmd.Flags().BoolVar(&agent, "agent", false, "Output raw JSON.")
	return cmd
}

func newWorkoutCloseCmd() *cobra.Command {
	var (
		sessionID int64
		notes     string
		energy    int
		soreness  int
		stress    int
	)
	cmd := &cobra.Command{
		Use:   "close",
		Short: "Close out the current workout session.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := newWorkoutClient()
			if err != nil {
				return err
			}
			sid := sessionID
			if !cmd.Flags().Changed("session") {
				openID, err := todayOpenSession(cmd.Context(), client)
				if err != nil {
					return err
				}
				if openID == nil {
					return errors.New("no open session to close")
				}
				sid = *openID
			}
			body := map[string]any{}
			if notes != "" {
				body["notes"] = notes
			}
			if cmd.Flags().Changed("energy") && energy != 0 {
				body["energy_score"] = energy
			}
			if cmd.Flags().Changed("soreness") && soreness != 0 {
				body["soreness_score"] = soreness
			}
			if cmd.Flags().Changed("stress") && stress != 0 {
				body["stress_score"] = stress
			}
			data, err := client.Request(
				cmd.Context(),
				"POST",
				fmt.Sprintf("/workouts/sessions/%d/close", sid),
				nil,
				body,
			)
			if err != nil {
				return err
			}
			res := asMap(data)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Session %d closed at %s\n", asInt(res, "id"), asString(res, "ended_at"))
			if notes != "" {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Notes: %s\n", notes)
			}
			return nil
		},
	}
	cmd.Flags().Int64Var(&sessionID, "session", 0, "Session ID. Defaults to today's open session.")
	cmd.Flags().StringVar(&notes, "notes", "", "Optional closing notes.")
	cmd.Flags().IntVar(&energy, "energy", 0, "Energy score.")
	cmd.Flags().IntVar(&soreness, "soreness", 0, "Soreness score.")
	cmd.Flags().IntVar(&stress, "stress", 0, "Stress score.")
	return cmd
}

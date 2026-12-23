package cli

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

func newWorkoutClient() (*APIClient, error) {
	base := strings.TrimSpace(os.Getenv("WT_BASE_URL"))
	if base == "" {
		return nil, errors.New(
			"WT_BASE_URL is not set. Point it at your workout tracker, e.g. " +
				"export WT_BASE_URL=https://workouts.example.com",
		)
	}
	token := os.Getenv("WT_BEARER_TOKEN")
	return NewAPIClient(base, token), nil
}

func newExercisesCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "exercises",
		Short: "Exercise library commands.",
	}
	cmd.AddCommand(newExercisesSearchCmd(state))
	return cmd
}

func newExercisesSearchCmd(state *clientState) *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "search QUERY",
		Short: "Search exercises by name, alias, or muscle group.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newWorkoutClient()
			if err != nil {
				return err
			}
			query := args[0]
			data, err := client.Request(
				cmd.Context(),
				"GET",
				"/exercises/search",
				[]QueryParam{
					{Key: "q", Value: query},
					{Key: "limit", Value: strconv.Itoa(limit)},
				},
				nil,
			)
			if err != nil {
				return err
			}
			if state.jsonOutput {
				return writeJSON(cmd.OutOrStdout(), data)
			}
			results, _ := asSlice(data)
			if len(results) == 0 {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "No exercises found for '%s'\n", query)
				return nil
			}
			for _, item := range results {
				ex := asMap(item)
				muscles := strings.Join(asStringSlice(ex, "primary_muscles"), ", ")
				equip := asString(ex, "equipment")
				if equip == "" {
					equip = "—"
				}
				suffix := ""
				if muscles != "" {
					suffix = "  — " + muscles
				}
				_, _ = fmt.Fprintf(
					cmd.OutOrStdout(),
					"[%d] %s  (%s)%s\n",
					asInt(ex, "id"),
					asString(ex, "name"),
					equip,
					suffix,
				)
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 5, "Maximum number of exercises to return.")
	return cmd
}

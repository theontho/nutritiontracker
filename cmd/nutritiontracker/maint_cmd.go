package main

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/theontho/nutritiontracker/internal/provider"
)

func newDBCmd() *cobra.Command {
	var (
		dbPath  string
		envFile string
	)

	cmd := &cobra.Command{
		Use:   "db",
		Short: "Database maintenance and migration utilities",
	}
	cmd.PersistentFlags().StringVar(&dbPath, "db", "", "SQLite database path (default NT_DB_PATH)")
	cmd.PersistentFlags().StringVar(&envFile, "env-file", "", "Optional .env file with NT_* settings")

	// merge-nutrients
	mergeCmd := &cobra.Command{
		Use:   "merge-nutrients <target-food-id> <reference-food-id>",
		Short: "Fill missing nutrient values on target food from a matching reference food",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			targetID, err := strconv.ParseInt(args[0], 10, 64)
			if err != nil {
				return err
			}
			refID, err := strconv.ParseInt(args[1], 10, 64)
			if err != nil {
				return err
			}
			conn, _, err := openImportDB(cmd.Context(), dbPath, envFile)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			res, err := provider.MergeFoodNutrients(cmd.Context(), conn, targetID, refID)
			if err != nil {
				return err
			}
			return printResultJSON(res)
		},
	}

	// migrate-personal-data
	migrateCmd := &cobra.Command{
		Use:   "migrate-personal-data <source-db> <target-db>",
		Short: "Copy personal tables and custom foods from source SQLite DB to target SQLite DB",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			counts, err := provider.MigratePersonalData(cmd.Context(), args[0], args[1])
			if err != nil {
				return err
			}
			return printResultJSON(counts)
		},
	}

	// recompute-snapshots
	recomputeCmd := &cobra.Command{
		Use:   "recompute-snapshots",
		Short: "Recompute diary and recipe nutrient snapshots from current food records",
		RunE: func(cmd *cobra.Command, _ []string) error {
			conn, _, err := openImportDB(cmd.Context(), dbPath, envFile)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			res, err := provider.RecomputeNutrientSnapshots(cmd.Context(), conn)
			if err != nil {
				return err
			}
			return printResultJSON(res)
		},
	}

	// repoint-diary-entry
	repointCmd := &cobra.Command{
		Use:   "repoint-diary-entry <entry-id> <new-food-id>",
		Short: "Repoint a gram-measured diary entry to a different food and recompute nutrients",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			entryID, err := strconv.ParseInt(args[0], 10, 64)
			if err != nil {
				return err
			}
			newFoodID, err := strconv.ParseInt(args[1], 10, 64)
			if err != nil {
				return err
			}
			conn, _, err := openImportDB(cmd.Context(), dbPath, envFile)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			res, err := provider.RepointDiaryEntry(cmd.Context(), conn, entryID, newFoodID)
			if err != nil {
				return err
			}
			return printResultJSON(res)
		},
	}

	// rebuild
	var rebuildOpts provider.RebuildOptions
	rebuildCmd := &cobra.Command{
		Use:   "rebuild",
		Short: "Rebuild food catalog database from local dataset files",
		RunE: func(cmd *cobra.Command, _ []string) error {
			res, err := provider.RebuildFoodDatabase(cmd.Context(), rebuildOpts)
			if err != nil {
				return err
			}
			return printResultJSON(res)
		},
	}
	rebuildCmd.Flags().StringVar(&rebuildOpts.OutputPath, "output", "", "Output SQLite database path (required)")
	rebuildCmd.Flags().StringVar(&rebuildOpts.ExistingDBPath, "existing-db", "", "Optional existing DB to migrate personal data from")
	rebuildCmd.Flags().BoolVar(&rebuildOpts.Overwrite, "overwrite", false, "Overwrite output file if it already exists")
	rebuildCmd.Flags().StringVar(&rebuildOpts.SRLegacyJSONPath, "sr-legacy", "", "USDA SR Legacy JSON path")
	rebuildCmd.Flags().StringVar(&rebuildOpts.FoundationJSONPath, "foundation", "", "USDA Foundation JSON path")
	rebuildCmd.Flags().StringVar(&rebuildOpts.FoundationCSVDir, "foundation-csv", "", "Optional USDA Foundation CSV directory")
	rebuildCmd.Flags().StringVar(&rebuildOpts.FNDDSJSONPath, "fndds", "", "USDA FNDDS JSON path")
	rebuildCmd.Flags().StringVar(&rebuildOpts.BrandedJSONPath, "branded", "", "USDA Branded JSON path")
	rebuildCmd.Flags().StringVar(&rebuildOpts.CoFIDPath, "cofid", "", "CoFID workbook (.xlsx) path")
	rebuildCmd.Flags().StringVar(&rebuildOpts.AFCDPath, "afcd", "", "AFCD workbook (.xlsx) path")
	rebuildCmd.Flags().StringVar(&rebuildOpts.CNFDir, "cnf", "", "CNF CSV directory path")
	rebuildCmd.Flags().StringVar(&rebuildOpts.FridaPath, "frida", "", "Frida workbook (.xlsx) path")
	rebuildCmd.Flags().StringVar(&rebuildOpts.CronometerPath, "cronometer", "", "Cronometer export path")
	rebuildCmd.Flags().StringVar(&rebuildOpts.OFFParquetPath, "off-parquet", "", "Open Food Facts Parquet path")
	rebuildCmd.Flags().StringVar(&rebuildOpts.OFFJSONLPath, "off-jsonl", "", "Open Food Facts JSONL/JSONL.GZ path")
	rebuildCmd.Flags().StringVar(&rebuildOpts.OFFCountry, "off-country", "", "Optional Open Food Facts country tag filter")
	rebuildCmd.Flags().BoolVar(&rebuildOpts.DisableFTS, "disable-fts", true, "Pause FTS triggers during bulk import")
	rebuildCmd.Flags().Int64Var(&rebuildOpts.DefaultUserID, "default-user-id", 1, "Default user ID")
	_ = rebuildCmd.MarkFlagRequired("output")

	cmd.AddCommand(mergeCmd, migrateCmd, recomputeCmd, repointCmd, rebuildCmd)
	return cmd
}

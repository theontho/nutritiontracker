package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/theontho/nutritiontracker/internal/config"
	"github.com/theontho/nutritiontracker/internal/db"
	"github.com/theontho/nutritiontracker/internal/provider"
)

func openImportDB(ctx context.Context, dbPath, envFile string) (*sql.DB, config.Settings, error) {
	settings, err := config.LoadFromEnv(envFile)
	if err != nil {
		return nil, settings, err
	}
	if dbPath != "" {
		settings.DBPath = dbPath
	}
	conn, err := db.OpenContext(ctx, settings.DBPath)
	if err != nil {
		return nil, settings, err
	}
	if err := db.InitSchema(ctx, conn, settings.DefaultUserID); err != nil {
		_ = conn.Close()
		return nil, settings, err
	}
	return conn, settings, nil
}

func printImportStats(stats provider.ImportStats) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(stats)
}

func newImportCmd() *cobra.Command {
	var (
		dbPath     string
		envFile    string
		batchSize  int
		disableFTS bool
	)

	cmd := &cobra.Command{
		Use:   "import",
		Short: "Import food composition datasets directly into the SQLite database",
	}
	cmd.PersistentFlags().StringVar(&dbPath, "db", "", "SQLite database path (default NT_DB_PATH)")
	cmd.PersistentFlags().StringVar(&envFile, "env-file", "", "Optional .env file with NT_* settings")
	cmd.PersistentFlags().IntVar(&batchSize, "batch-size", 2000, "SQLite transaction batch size")
	cmd.PersistentFlags().BoolVar(&disableFTS, "disable-fts", true, "Pause FTS5 triggers during bulk import and rebuild once after")

	makeOpts := func() provider.ImportOptions {
		return provider.ImportOptions{
			BatchSize:  batchSize,
			DisableFTS: disableFTS,
		}
	}

	// 1. USDA FoodData Central
	var usdaCSVDir, usdaSource string
	usdaCmd := &cobra.Command{
		Use:   "usda <path>",
		Short: "Import USDA FoodData Central JSON/ZIP/directory",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, _, err := openImportDB(cmd.Context(), dbPath, envFile)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			stats, err := provider.ImportUSDA(cmd.Context(), conn, args[0], provider.USDAImportOptions{
				ImportOptions: makeOpts(),
				CSVDir:        usdaCSVDir,
				Source:        usdaSource,
			})
			if err != nil {
				return err
			}
			printImportStats(stats)
			return nil
		},
	}
	usdaCmd.Flags().StringVar(&usdaCSVDir, "csv-dir", "", "Optional USDA CSV directory for Foundation fallback")
	usdaCmd.Flags().StringVar(&usdaSource, "source", "", "Override target source code (e.g. usda_fndds)")

	// 2. Open Food Facts (JSONL / JSONL.GZ / Parquet)
	var offCountry string
	offCmd := &cobra.Command{
		Use:   "off <path>",
		Short: "Import Open Food Facts JSONL, JSONL.GZ, or Parquet file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, _, err := openImportDB(cmd.Context(), dbPath, envFile)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			stats, err := provider.ImportOFF(cmd.Context(), conn, args[0], provider.OFFImportOptions{
				ImportOptions: makeOpts(),
				Country:       offCountry,
			})
			if err != nil {
				return err
			}
			printImportStats(stats)
			return nil
		},
	}
	offCmd.Flags().StringVar(&offCountry, "country", "", "Optional country tag filter (e.g. en:united-states)")

	// 3. Cronometer (export directory, JSON, or SQLite)
	cronometerCmd := &cobra.Command{
		Use:   "cronometer <path>",
		Short: "Import Cronometer export directory, SQLite database, or JSON",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, settings, err := openImportDB(cmd.Context(), dbPath, envFile)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			opts := makeOpts()
			opts.OwnerUserID = &settings.DefaultUserID
			stats, err := provider.ImportCronometer(cmd.Context(), conn, args[0], opts)
			if err != nil {
				return err
			}
			printImportStats(stats)
			return nil
		},
	}

	// 4. CoFID (.xlsx)
	cofidCmd := &cobra.Command{
		Use:   "cofid <xlsx-path>",
		Short: "Import UK CoFID composition workbook (.xlsx)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, _, err := openImportDB(cmd.Context(), dbPath, envFile)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			stats, err := provider.ImportCoFID(cmd.Context(), conn, args[0], makeOpts())
			if err != nil {
				return err
			}
			printImportStats(stats)
			return nil
		},
	}

	// 5. AFCD (.xlsx)
	afcdCmd := &cobra.Command{
		Use:   "afcd <xlsx-path>",
		Short: "Import Australian AFCD composition workbook (.xlsx)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, _, err := openImportDB(cmd.Context(), dbPath, envFile)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			stats, err := provider.ImportAFCD(cmd.Context(), conn, args[0], makeOpts())
			if err != nil {
				return err
			}
			printImportStats(stats)
			return nil
		},
	}

	// 6. CNF (CSV directory)
	cnfCmd := &cobra.Command{
		Use:   "cnf <csv-dir>",
		Short: "Import Canadian Nutrient File (CNF) CSV directory",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, _, err := openImportDB(cmd.Context(), dbPath, envFile)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			stats, err := provider.ImportCNF(cmd.Context(), conn, args[0], makeOpts())
			if err != nil {
				return err
			}
			printImportStats(stats)
			return nil
		},
	}

	// 7. Frida (.xlsx)
	fridaCmd := &cobra.Command{
		Use:   "frida <xlsx-path>",
		Short: "Import Danish Frida composition workbook (.xlsx)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, _, err := openImportDB(cmd.Context(), dbPath, envFile)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			stats, err := provider.ImportFrida(cmd.Context(), conn, args[0], makeOpts())
			if err != nil {
				return err
			}
			printImportStats(stats)
			return nil
		},
	}

	cmd.AddCommand(usdaCmd, offCmd, cronometerCmd, cofidCmd, afcdCmd, cnfCmd, fridaCmd)
	return cmd
}

func printResultJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("encode json output: %w", err)
	}
	return nil
}

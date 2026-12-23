package main

import (
	"fmt"
	"os"

	"github.com/theontho/nutritiontracker/internal/cli"
)

func main() {
	root := cli.NewClientRootCmd()
	root.SilenceErrors = true
	root.AddCommand(newServeCmd())
	root.AddCommand(newImportCmd())
	root.AddCommand(newDBCmd())

	if err := root.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

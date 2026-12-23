package cli

import (
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

type clientState struct {
	baseURL    string
	token      string
	configPath string
	jsonOutput bool
}

func (s *clientState) effectiveConfigPath(cmd *cobra.Command) string {
	if cmd != nil && cmd.Flags().Changed("config") {
		return s.configPath
	}
	if env := os.Getenv("NT_CONFIG"); env != "" {
		return env
	}
	if s.configPath != "" {
		return s.configPath
	}
	return DefaultConfigPath
}

func (s *clientState) resolve(cmd *cobra.Command) (*CLIContext, error) {
	cfgPath := s.effectiveConfigPath(cmd)
	localCfg, err := LoadLocalConfig(cfgPath)
	if err != nil {
		return nil, err
	}

	var baseURL string
	if cmd != nil && cmd.Flags().Changed("base-url") {
		baseURL = s.baseURL
	} else if env := os.Getenv("NT_BASE_URL"); env != "" {
		baseURL = env
	} else if localCfg.BaseURL != "" {
		baseURL = localCfg.BaseURL
	} else {
		baseURL = DefaultBaseURL
	}

	token := ""
	if cmd != nil && cmd.Flags().Changed("token") {
		token = s.token
	} else if env := os.Getenv("NT_BEARER_TOKEN"); env != "" {
		token = env
	} else if localCfg.Token != "" {
		token = localCfg.Token
	}

	return &CLIContext{
		Client:     NewAPIClient(baseURL, token),
		JSONOutput: s.jsonOutput,
		ConfigPath: cfgPath,
	}, nil
}

// NewClientRootCmd constructs a standalone root cobra.Command wired with all HTTP API CLI commands.
func NewClientRootCmd() *cobra.Command {
	use := "nutritiontracker"
	if len(os.Args) > 0 && filepath.Base(os.Args[0]) == "nutrition-pp-cli" {
		use = "nutrition-pp-cli"
	}
	root := &cobra.Command{
		Use:          use,
		Short:        "Nutrition + workout tracking CLI.",
		Version:      Version,
		SilenceUsage: true,
	}
	RegisterClientCommands(root)
	return root
}

// RegisterClientCommands attaches the Nutrition Tracker HTTP client persistent flags and subcommands to root.
func RegisterClientCommands(root *cobra.Command) {
	state := &clientState{
		configPath: DefaultConfigPath,
	}

	pf := root.PersistentFlags()
	if pf.Lookup("base-url") == nil {
		pf.StringVar(&state.baseURL, "base-url", "", "Nutrition Tracker API URL (env NT_BASE_URL, default "+DefaultBaseURL+").")
	}
	if pf.Lookup("token") == nil {
		pf.StringVar(&state.token, "token", "", "Nutrition Tracker bearer token (env NT_BEARER_TOKEN).")
	}
	if pf.Lookup("config") == nil {
		pf.StringVar(&state.configPath, "config", DefaultConfigPath, "JSON config containing base_url and a loopback token (env NT_CONFIG).")
	}
	if pf.Lookup("json") == nil {
		pf.BoolVar(&state.jsonOutput, "json", false, "Emit JSON for scripting.")
	}

	root.AddCommand(
		newActivityCmd(state),
		newConfigCmd(state),
		newDiaryCmd(state),
		newEventsCmd(state),
		newExercisesCmd(state),
		newFoodsCmd(state),
		newHealthCmd(state),
		newJournalCmd(state),
		newKitchenCmd(state),
		newQueryCmd(state),
		newRecipesCmd(state),
		newRequestCmd(state),
		newStatsCmd(state),
		newUsersCmd(state),
		newWeightCmd(state),
		newWorkoutCmd(state),
	)
}

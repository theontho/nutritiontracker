package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const (
	// DefaultBaseURL is the default Nutrition Tracker API base URL.
	DefaultBaseURL = "http://127.0.0.1:8000"
	// DefaultConfigPath is the default local CLI config file path.
	DefaultConfigPath = "~/.config/nutritiontracker/config.json"
	// Version is the CLI version string.
	Version = "0.1.0"
)

// LocalConfig holds connection settings stored in the local JSON config file.
type LocalConfig struct {
	BaseURL string `json:"base_url,omitempty"`
	Token   string `json:"token,omitempty"`
}

// QueryParam represents a single HTTP query key-value pair (preserving duplicates).
type QueryParam struct {
	Key   string
	Value string
}

// APIClient performs authenticated JSON HTTP requests against a Nutrition Tracker API.
type APIClient struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
}

// CLIContext carries the resolved API client and output preferences for a command run.
type CLIContext struct {
	Client     *APIClient
	JSONOutput bool
	ConfigPath string
}

// NewAPIClient returns an APIClient with trailing slashes stripped and a 10s timeout.
func NewAPIClient(baseURL, token string) *APIClient {
	return &APIClient{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTPClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func (c *APIClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 10 * time.Second}
}

// Request sends an HTTP request and decodes the JSON response (or returns nil on 204).
func (c *APIClient) Request(
	ctx context.Context,
	method string,
	path string,
	params []QueryParam,
	body any,
) (any, error) {
	reqURL, err := url.Parse(c.BaseURL + path)
	if err != nil {
		return nil, fmt.Errorf("could not connect to %s: %w", c.BaseURL, err)
	}
	if len(params) > 0 {
		q := reqURL.Query()
		for _, p := range params {
			q.Add(p.Key, p.Value)
		}
		reqURL.RawQuery = q.Encode()
	}

	var reqBody io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("failed to encode request body: %w", err)
		}
		reqBody = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, reqURL.String(), reqBody) // #nosec G704 -- URL is explicitly configured by the CLI user
	if err != nil {
		return nil, fmt.Errorf("could not connect to %s: %w", c.BaseURL, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}

	resp, err := c.httpClient().Do(req) // #nosec G704 -- URL is explicitly configured by the CLI user
	if err != nil {
		return nil, fmt.Errorf("could not connect to %s: %w", c.BaseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("could not read response from %s: %w", c.BaseURL, err)
	}

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("API request failed (%d): %s", resp.StatusCode, extractErrorDetail(raw, resp.StatusCode))
	}

	if resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}

	parsed, err := decodeJSONValue(raw)
	if err != nil {
		return nil, errors.New("API returned an invalid JSON response")
	}
	return parsed, nil
}

func decodeJSONValue(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var val any
	if err := dec.Decode(&val); err != nil {
		return nil, err
	}
	return val, nil
}

func extractErrorDetail(raw []byte, statusCode int) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 {
		if parsed, err := decodeJSONValue(trimmed); err == nil {
			if obj, ok := parsed.(map[string]any); ok {
				if detail, exists := obj["detail"]; exists {
					return formatErrorValue(detail)
				}
			}
			return formatErrorValue(parsed)
		}
		return string(trimmed)
	}
	return http.StatusText(statusCode)
}

func formatErrorValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// ExpandConfigPath expands a leading ~/ in path to the current user's home directory.
func ExpandConfigPath(path string) (string, error) {
	if path == "" {
		path = DefaultConfigPath
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("could not determine home directory: %w", err)
		}
		if path == "~" {
			return home, nil
		}
		return filepath.Join(home, path[2:]), nil
	}
	return path, nil
}

// LoadLocalConfig reads and validates a Nutrition Tracker JSON config file.
func LoadLocalConfig(path string) (LocalConfig, error) {
	expanded, err := ExpandConfigPath(path)
	if err != nil {
		return LocalConfig{}, err
	}

	info, err := os.Stat(expanded)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return LocalConfig{}, nil
		}
		return LocalConfig{}, fmt.Errorf("could not read Nutrition Tracker config %s: %w", expanded, err)
	}
	if !info.Mode().IsRegular() {
		return LocalConfig{}, fmt.Errorf("config path is not a file: %s", expanded)
	}

	raw, err := os.ReadFile(expanded)
	if err != nil {
		return LocalConfig{}, fmt.Errorf("could not read Nutrition Tracker config %s: %w", expanded, err)
	}

	parsed, err := decodeJSONValue(raw)
	if err != nil {
		return LocalConfig{}, fmt.Errorf("could not read Nutrition Tracker config %s: %w", expanded, err)
	}

	payload, ok := parsed.(map[string]any)
	if !ok {
		return LocalConfig{}, fmt.Errorf("config must contain a JSON object: %s", expanded)
	}

	var cfg LocalConfig
	for _, key := range []string{"base_url", "token"} {
		val, exists := payload[key]
		if !exists || val == nil {
			continue
		}
		str, isStr := val.(string)
		if !isStr || strings.TrimSpace(str) == "" {
			return LocalConfig{}, fmt.Errorf("config field '%s' must be a non-empty string", key)
		}
		trimmed := strings.TrimSpace(str)
		if key == "base_url" {
			cfg.BaseURL = trimmed
		} else {
			cfg.Token = trimmed
		}
	}

	if cfg.Token != "" && runtime.GOOS != "windows" {
		mode := info.Mode().Perm()
		if mode&0o077 != 0 {
			return LocalConfig{}, fmt.Errorf(
				"config %s contains a token but has mode %04o; run: chmod 600 %s",
				expanded,
				mode,
				expanded,
			)
		}
	}

	return cfg, nil
}

// SaveLocalConfig writes cfg to path with 0600 permissions, creating parent directories if needed.
func SaveLocalConfig(path string, cfg LocalConfig) error {
	expanded, err := ExpandConfigPath(path)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(expanded), 0o700); err != nil {
		return fmt.Errorf("could not create config directory: %w", err)
	}

	payload := make(map[string]string)
	if v := strings.TrimSpace(cfg.BaseURL); v != "" {
		payload["base_url"] = v
	}
	if v := strings.TrimSpace(cfg.Token); v != "" {
		payload["token"] = v
	}

	encoded, err := marshalPrettyJSON(payload)
	if err != nil {
		return err
	}

	if err := os.WriteFile(expanded, encoded, 0o600); err != nil {
		return fmt.Errorf("could not write Nutrition Tracker config %s: %w", expanded, err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(expanded, 0o600); err != nil {
			return fmt.Errorf("could not set permissions on %s: %w", expanded, err)
		}
	}
	return nil
}

func newConfigCmd(state *clientState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect and update local CLI configuration.",
	}
	cmd.AddCommand(
		newConfigShowCmd(state),
		newConfigSetCmd(state),
	)
	return cmd
}

func newConfigShowCmd(state *clientState) *cobra.Command {
	var showToken bool
	cmd := &cobra.Command{
		Use:   "show",
		Short: "Show effective CLI configuration.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := state.resolve(cmd)
			if err != nil {
				return err
			}
			expanded, err := ExpandConfigPath(ctx.ConfigPath)
			if err != nil {
				return err
			}

			tokenDisplay := ""
			if ctx.Client.Token != "" {
				if showToken {
					tokenDisplay = ctx.Client.Token
				} else {
					tokenDisplay = "<redacted>"
				}
			}

			if ctx.JSONOutput {
				out := map[string]any{
					"base_url":    ctx.Client.BaseURL,
					"config_path": expanded,
					"token_set":   ctx.Client.Token != "",
				}
				if showToken && ctx.Client.Token != "" {
					out["token"] = ctx.Client.Token
				}
				return writeJSON(cmd.OutOrStdout(), out)
			}

			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Config file: %s\n", expanded)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Base URL: %s\n", ctx.Client.BaseURL)
			if tokenDisplay != "" {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Token: %s\n", tokenDisplay)
			} else {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "Token: (not set)")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&showToken, "show-token", false, "Print the bearer token in plain text.")
	return cmd
}

func newConfigSetCmd(state *clientState) *cobra.Command {
	var setBaseURL string
	var setToken string
	cmd := &cobra.Command{
		Use:   "set",
		Short: "Save base_url and/or token to the local config file.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			baseSet := cmd.Flags().Changed("set-base-url")
			tokenSet := cmd.Flags().Changed("set-token")
			// Also allow reusing persistent --base-url / --token if set on this command.
			if !baseSet && cmd.Flags().Changed("base-url") {
				baseSet = true
				setBaseURL = state.baseURL
			}
			if !tokenSet && cmd.Flags().Changed("token") {
				tokenSet = true
				setToken = state.token
			}
			if !baseSet && !tokenSet {
				return errors.New("provide --base-url or --token to update config")
			}

			cfgPath := state.effectiveConfigPath(cmd)
			existing, err := LoadLocalConfig(cfgPath)
			if err != nil {
				return err
			}

			if baseSet {
				trimmed := strings.TrimSpace(setBaseURL)
				if trimmed == "" {
					return errors.New("base_url must be a non-empty string")
				}
				existing.BaseURL = trimmed
			}
			if tokenSet {
				trimmed := strings.TrimSpace(setToken)
				if trimmed == "" {
					return errors.New("token must be a non-empty string")
				}
				existing.Token = trimmed
			}

			if err := SaveLocalConfig(cfgPath, existing); err != nil {
				return err
			}

			expanded, err := ExpandConfigPath(cfgPath)
			if err != nil {
				return err
			}
			if state.jsonOutput {
				return writeJSON(cmd.OutOrStdout(), map[string]any{
					"base_url":    existing.BaseURL,
					"config_path": expanded,
					"token_set":   existing.Token != "",
				})
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Saved config to %s\n", expanded)
			return nil
		},
	}
	cmd.Flags().StringVar(&setBaseURL, "set-base-url", "", "Set base_url in the local config file.")
	cmd.Flags().StringVar(&setToken, "set-token", "", "Set token in the local config file.")
	return cmd
}

// --- Shared output, JSON, and formatting helpers ---

func marshalPrettyJSON(data any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeJSON(w io.Writer, data any) error {
	b, err := marshalPrettyJSON(data)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

func formatNumber(v *float64) string {
	if v == nil {
		return "-"
	}
	val := *v
	// Avoid "-0" after rounding to 1 decimal place.
	rounded := math.Round(val*10) / 10
	if rounded == 0 {
		rounded = 0
	}
	s := fmt.Sprintf("%.1f", rounded)
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	}
	intPart, fracPart, _ := strings.Cut(s, ".")
	intPart = insertCommas(intPart)
	fracPart = strings.TrimRight(fracPart, "0")
	var out string
	if fracPart != "" {
		out = intPart + "." + fracPart
	} else {
		out = intPart
	}
	if neg {
		return "-" + out
	}
	return out
}

func formatIntCommas(n int64) string {
	s := strconv.FormatInt(n, 10)
	if strings.HasPrefix(s, "-") {
		return "-" + insertCommas(s[1:])
	}
	return insertCommas(s)
}

func insertCommas(digits string) string {
	if len(digits) <= 3 {
		return digits
	}
	var b strings.Builder
	rem := len(digits) % 3
	if rem > 0 {
		b.WriteString(digits[:rem])
	}
	for i := rem; i < len(digits); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func asSlice(v any) ([]any, bool) {
	s, ok := v.([]any)
	return s, ok
}

func asString(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func asOptionalString(m map[string]any, key string) (string, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func asOptionalFloat(m map[string]any, key string) *float64 {
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return nil
		}
		return &f
	case float64:
		return &n
	case int:
		f := float64(n)
		return &f
	case int64:
		f := float64(n)
		return &f
	default:
		return nil
	}
}

func asFloat(m map[string]any, key string) float64 {
	if p := asOptionalFloat(m, key); p != nil {
		return *p
	}
	return 0
}

func asInt(m map[string]any, key string) int64 {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch n := v.(type) {
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i
		}
		if f, err := n.Float64(); err == nil {
			return int64(f)
		}
		return 0
	case float64:
		return int64(n)
	case int:
		return int64(n)
	case int64:
		return n
	default:
		return 0
	}
}

func asBool(m map[string]any, key string) bool {
	v, ok := m[key]
	if !ok || v == nil {
		return false
	}
	b, _ := v.(bool)
	return b
}

func asStringSlice(m map[string]any, key string) []string {
	raw, ok := m[key]
	if !ok || raw == nil {
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item != nil {
			out = append(out, fmt.Sprint(item))
		}
	}
	return out
}

func confirmAction(cmd *cobra.Command, prompt string) error {
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s [y/N]: ", prompt)
	reader := bufio.NewReader(cmd.InOrStdin())
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans == "y" || ans == "yes" {
		return nil
	}
	return errors.New("aborted")
}

func parsePositiveIntArg(raw, name string) (int64, error) {
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: must be an integer", name, raw)
	}
	return v, nil
}

func parsePositiveFloatArg(raw, name string) (float64, error) {
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, fmt.Errorf("invalid %s %q: must be greater than 0", name, raw)
	}
	return v, nil
}

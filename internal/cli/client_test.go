package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func runCLI(t *testing.T, stdin string, args ...string) (string, string, error) {
	t.Helper()
	cmd := NewClientRootCmd()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if stdin != "" {
		cmd.SetIn(strings.NewReader(stdin))
	}
	cmd.SetArgs(args)
	err := cmd.Execute()
	return stdout.String(), stderr.String(), err
}

func TestCLIExposesAllCommands(t *testing.T) {
	stdout, _, err := runCLI(t, "", "--help")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, want := range []string{
		"activity",
		"config",
		"diary",
		"events",
		"exercises",
		"foods",
		"health",
		"journal",
		"kitchen",
		"query",
		"recipes",
		"request",
		"stats",
		"users",
		"weight",
		"workout",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("expected help output to list %q, got:\n%s", want, stdout)
		}
	}
}

func TestRegisterClientCommandsAttachesToExistingRoot(t *testing.T) {
	root := &cobra.Command{Use: "nutritiontracker"}
	root.AddCommand(&cobra.Command{Use: "serve", Short: "Run HTTP server."})
	RegisterClientCommands(root)

	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{"serve", "foods", "diary", "workout", "config"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("expected %q in combined help output:\n%s", want, out.String())
		}
	}
}

func TestAPIClientAuthParamsAndErrorExtraction(t *testing.T) {
	var gotAuth, gotContentType, gotQuery string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		gotQuery = r.URL.RawQuery

		switch r.URL.Path {
		case "/ok":
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok","count":3}`))
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		case "/err-detail":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"detail":"Invalid bearer token"}`))
		case "/err-text":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("upstream down"))
		case "/bad-json":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("not-json"))
		}
	}))
	defer srv.Close()

	client := NewAPIClient(srv.URL+"/", "secret-token")

	res, err := client.Request(
		context.Background(),
		"POST",
		"/ok",
		[]QueryParam{{Key: "tag", Value: "a"}, {Key: "tag", Value: "b"}},
		map[string]any{"hello": "world"},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotAuth != "Bearer secret-token" {
		t.Errorf("Authorization = %q, want Bearer secret-token", gotAuth)
	}
	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotContentType)
	}
	if gotQuery != "tag=a&tag=b" {
		t.Errorf("RawQuery = %q, want tag=a&tag=b", gotQuery)
	}
	if gotBody["hello"] != "world" {
		t.Errorf("body = %#v, want hello=world", gotBody)
	}
	if asString(asMap(res), "status") != "ok" {
		t.Errorf("res = %#v", res)
	}

	// 204 No Content
	res, err = client.Request(context.Background(), "DELETE", "/empty", nil, nil)
	if err != nil || res != nil {
		t.Fatalf("204 expected (nil, nil), got (%#v, %v)", res, err)
	}

	// FastAPI detail extraction
	_, err = client.Request(context.Background(), "GET", "/err-detail", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "API request failed (401): Invalid bearer token") {
		t.Fatalf("expected FastAPI detail error, got %v", err)
	}

	// Plain-text error
	_, err = client.Request(context.Background(), "GET", "/err-text", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "API request failed (502): upstream down") {
		t.Fatalf("expected plain text error, got %v", err)
	}

	// Invalid JSON body on 200
	_, err = client.Request(context.Background(), "GET", "/bad-json", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "API returned an invalid JSON response") {
		t.Fatalf("expected invalid JSON error, got %v", err)
	}
}

func TestConfigResolutionPrecedenceAndPermissions(t *testing.T) {
	t.Setenv("NT_BASE_URL", "")
	t.Setenv("NT_BEARER_TOKEN", "")
	t.Setenv("NT_CONFIG", "")

	var lastAuth string
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"status":"ok","version":"0.1.0"}`))
	}))
	defer srv1.Close()

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"status":"ok","version":"0.2.0"}`))
	}))
	defer srv2.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := SaveLocalConfig(cfgPath, LocalConfig{BaseURL: srv1.URL, Token: "config-token"}); err != nil {
		t.Fatalf("SaveLocalConfig failed: %v", err)
	}

	// 1. Config file used when env & flags absent.
	out, _, err := runCLI(t, "", "--config", cfgPath, "health")
	if err != nil {
		t.Fatalf("health with config failed: %v", err)
	}
	if !strings.Contains(out, "Nutrition Tracker 0.1.0: ok") || lastAuth != "Bearer config-token" {
		t.Fatalf("unexpected output=%q auth=%q", out, lastAuth)
	}

	// 2. Env vars override config file.
	t.Setenv("NT_BASE_URL", srv2.URL)
	t.Setenv("NT_BEARER_TOKEN", "env-token")
	out, _, err = runCLI(t, "", "--config", cfgPath, "health")
	if err != nil {
		t.Fatalf("health with env failed: %v", err)
	}
	if !strings.Contains(out, "Nutrition Tracker 0.2.0: ok") || lastAuth != "Bearer env-token" {
		t.Fatalf("unexpected output=%q auth=%q", out, lastAuth)
	}

	// 3. CLI flags override env vars.
	out, _, err = runCLI(t, "", "--config", cfgPath, "--base-url", srv1.URL, "--token", "flag-token", "health")
	if err != nil {
		t.Fatalf("health with flags failed: %v", err)
	}
	if !strings.Contains(out, "Nutrition Tracker 0.1.0: ok") || lastAuth != "Bearer flag-token" {
		t.Fatalf("unexpected output=%q auth=%q", out, lastAuth)
	}

	// 4. Reject open permissions on token config.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(cfgPath, 0o644); err != nil {
			t.Fatalf("chmod failed: %v", err)
		}
		_, _, err = runCLI(t, "", "--config", cfgPath, "health")
		if err == nil || !strings.Contains(err.Error(), "chmod 600") || strings.Contains(err.Error(), "config-token") {
			t.Fatalf("expected chmod 600 error without leaking token, got %v", err)
		}
	}
}

func TestLoadLocalConfigValidation(t *testing.T) {
	dir := t.TempDir()

	// Missing file returns empty config without error.
	cfg, err := LoadLocalConfig(filepath.Join(dir, "missing.json"))
	if err != nil || cfg.BaseURL != "" || cfg.Token != "" {
		t.Fatalf("missing config expected empty, got (%+v, %v)", cfg, err)
	}

	// Directory rejected.
	if _, err := LoadLocalConfig(dir); err == nil || !strings.Contains(err.Error(), "not a file") {
		t.Fatalf("expected not a file error, got %v", err)
	}

	// Non-object JSON rejected.
	arrPath := filepath.Join(dir, "arr.json")
	_ = os.WriteFile(arrPath, []byte(`[]`), 0o600)
	if _, err := LoadLocalConfig(arrPath); err == nil || !strings.Contains(err.Error(), "JSON object") {
		t.Fatalf("expected JSON object error, got %v", err)
	}

	// Empty field rejected.
	emptyPath := filepath.Join(dir, "empty.json")
	_ = os.WriteFile(emptyPath, []byte(`{"base_url": "   "}`), 0o600)
	if _, err := LoadLocalConfig(emptyPath); err == nil || !strings.Contains(err.Error(), "non-empty string") {
		t.Fatalf("expected non-empty string error, got %v", err)
	}
}

func TestConfigSetAndShowCommands(t *testing.T) {
	t.Setenv("NT_BASE_URL", "")
	t.Setenv("NT_BEARER_TOKEN", "")
	t.Setenv("NT_CONFIG", "")

	cfgPath := filepath.Join(t.TempDir(), "sub", "config.json")

	out, _, err := runCLI(t, "", "--config", cfgPath, "config", "set", "--base-url", "http://127.0.0.1:8123", "--token", "my-secret")
	if err != nil {
		t.Fatalf("config set failed: %v", err)
	}
	if !strings.Contains(out, "Saved config to") {
		t.Errorf("unexpected config set output: %q", out)
	}

	// Verify file mode is 0600 on POSIX.
	if runtime.GOOS != "windows" {
		info, err := os.Stat(cfgPath)
		if err != nil {
			t.Fatalf("stat failed: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %04o, want 0600", info.Mode().Perm())
		}
	}

	// config show redacts token by default.
	out, _, err = runCLI(t, "", "--config", cfgPath, "config", "show")
	if err != nil {
		t.Fatalf("config show failed: %v", err)
	}
	if !strings.Contains(out, "http://127.0.0.1:8123") || !strings.Contains(out, "<redacted>") || strings.Contains(out, "my-secret") {
		t.Errorf("unexpected config show output: %q", out)
	}

	// config show --json --show-token
	out, _, err = runCLI(t, "", "--config", cfgPath, "--json", "config", "show", "--show-token")
	if err != nil {
		t.Fatalf("config show --json failed: %v", err)
	}
	if !strings.Contains(out, `"token": "my-secret"`) || !strings.Contains(out, `"token_set": true`) {
		t.Errorf("unexpected config show json: %q", out)
	}
}

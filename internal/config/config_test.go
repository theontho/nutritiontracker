package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsValidate(t *testing.T) {
	t.Run("defaults valid", func(t *testing.T) {
		if err := DefaultSettings().Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("multi user requires bearer token", func(t *testing.T) {
		s := DefaultSettings()
		s.MultiUserEnabled = true
		if err := s.Validate(); err == nil {
			t.Fatal("expected error for multi-user without bearer token")
		}
	})

	t.Run("local token requires bearer token", func(t *testing.T) {
		s := DefaultSettings()
		s.LocalBearerToken = "local-secret"
		if err := s.Validate(); err == nil {
			t.Fatal("expected error for local token without bearer token")
		}
	})

	t.Run("local token must differ from bearer token", func(t *testing.T) {
		s := DefaultSettings()
		s.BearerToken = "same-secret"
		s.LocalBearerToken = "same-secret"
		if err := s.Validate(); err == nil {
			t.Fatal("expected error for matching local and bearer tokens")
		}
	})

	t.Run("distinct tokens with multi user valid", func(t *testing.T) {
		s := DefaultSettings()
		s.MultiUserEnabled = true
		s.BearerToken = "admin-secret"
		s.LocalBearerToken = "local-secret"
		if err := s.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestLoadFromEnvFileAndOverride(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "service.env")
	content := "# comment\nNT_DB_PATH=/tmp/test.db\nNT_DEFAULT_USER_ID=7\nNT_BEARER_TOKEN=\"file-token\"\nNT_MULTI_USER_ENABLED=true\n"
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("NT_DB_PATH", "/tmp/override.db")
	t.Setenv("NT_BEARER_TOKEN", "")
	t.Setenv("NT_LOCAL_BEARER_TOKEN", "")
	// Unset overridden vars that should come from envFile.
	_ = os.Unsetenv("NT_BEARER_TOKEN")
	_ = os.Unsetenv("NT_LOCAL_BEARER_TOKEN")
	_ = os.Unsetenv("NT_DEFAULT_USER_ID")
	_ = os.Unsetenv("NT_MULTI_USER_ENABLED")

	s, err := LoadFromEnv(envPath)
	if err != nil {
		t.Fatalf("LoadFromEnv failed: %v", err)
	}
	if s.DBPath != "/tmp/override.db" {
		t.Fatalf("expected env override DBPath, got %q", s.DBPath)
	}
	if s.DefaultUserID != 7 {
		t.Fatalf("expected DefaultUserID 7, got %d", s.DefaultUserID)
	}
	if s.BearerToken != "file-token" {
		t.Fatalf("expected BearerToken from file, got %q", s.BearerToken)
	}
	if !s.MultiUserEnabled {
		t.Fatal("expected MultiUserEnabled true")
	}
}

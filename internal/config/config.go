package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Settings mirrors the NT_* environment configuration used by the server.
type Settings struct {
	DBPath           string
	DefaultUserID    int64
	MultiUserEnabled bool
	APIVersion       string
	BearerToken      string
	LocalBearerToken string
}

// DefaultSettings returns Settings populated with default values.
func DefaultSettings() Settings {
	return Settings{
		DBPath:        filepath.Join("data", "nutrition.db"),
		DefaultUserID: 1,
		APIVersion:    "0.1.0",
	}
}

// LoadFromEnv loads Settings from environment variables (with optional env file fallback).
// Existing environment variables take precedence over entries in envFile.
func LoadFromEnv(envFile string) (Settings, error) {
	fileVals := map[string]string{}
	if envFile != "" {
		parsed, err := ParseEnvFile(envFile)
		if err != nil {
			return Settings{}, err
		}
		fileVals = parsed
	}

	get := func(key string) (string, bool) {
		if v, ok := os.LookupEnv(key); ok {
			return v, true
		}
		v, ok := fileVals[key]
		return v, ok
	}

	s := DefaultSettings()

	if v, ok := get("NT_DB_PATH"); ok && strings.TrimSpace(v) != "" {
		s.DBPath = strings.TrimSpace(v)
	}
	if v, ok := get("NT_DEFAULT_USER_ID"); ok && strings.TrimSpace(v) != "" {
		id, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return Settings{}, fmt.Errorf("invalid NT_DEFAULT_USER_ID %q: %w", v, err)
		}
		s.DefaultUserID = id
	}
	if v, ok := get("NT_MULTI_USER_ENABLED"); ok && strings.TrimSpace(v) != "" {
		b, err := parseBool(v)
		if err != nil {
			return Settings{}, fmt.Errorf("invalid NT_MULTI_USER_ENABLED %q: %w", v, err)
		}
		s.MultiUserEnabled = b
	}
	if v, ok := get("NT_API_VERSION"); ok && strings.TrimSpace(v) != "" {
		s.APIVersion = strings.TrimSpace(v)
	}
	if v, ok := get("NT_BEARER_TOKEN"); ok && v != "" {
		s.BearerToken = v
	}
	if v, ok := get("NT_LOCAL_BEARER_TOKEN"); ok && v != "" {
		s.LocalBearerToken = v
	}

	if err := s.Validate(); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// Validate enforces token and multi-user invariants matching the Python settings validator.
func (s Settings) Validate() error {
	if s.MultiUserEnabled && s.BearerToken == "" {
		return errors.New(
			"NT_MULTI_USER_ENABLED requires NT_BEARER_TOKEN: without a token " +
				"every request is unauthenticated, which would hand " +
				"user provisioning and token rotation to anonymous callers",
		)
	}
	if s.LocalBearerToken != "" && s.BearerToken == "" {
		return errors.New(
			"NT_LOCAL_BEARER_TOKEN requires NT_BEARER_TOKEN so non-loopback " +
				"requests cannot fall through to unauthenticated access",
		)
	}
	if s.LocalBearerToken != "" && s.BearerToken != "" && s.LocalBearerToken == s.BearerToken {
		return errors.New(
			"NT_LOCAL_BEARER_TOKEN must differ from NT_BEARER_TOKEN so the " +
				"loopback credential cannot inherit admin access",
		)
	}
	return nil
}

// ParseEnvFile parses a simple KEY=VALUE dotenv file (supporting quotes and # comments).
func ParseEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open env file %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	res := make(map[string]string)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if k != "" {
			res[k] = v
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read env file %s: %w", path, err)
	}
	return res, nil
}

func parseBool(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on", "t", "y":
		return true, nil
	case "0", "false", "no", "off", "f", "n":
		return false, nil
	default:
		return false, fmt.Errorf("unrecognized boolean value %q", raw)
	}
}

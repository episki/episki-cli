// Package config loads and saves user-level CLI configuration.
//
// Secrets (the user's Supabase access/refresh tokens) live in the OS keychain
// via internal/auth, never in this file's TOML. The Supabase anon key is a
// public value baked into the binary; it identifies the project, not the
// user, and RLS does the actual authorization.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/BurntSushi/toml"
)

// Config is the on-disk shape at ~/.config/episki/config.toml.
type Config struct {
	Supabase Supabase `toml:"supabase,omitempty"`

	// AppURL is the episki web app origin; `episki workspaces use` calls its
	// /api/auth/switch-workspace endpoint to stamp the workspace JWT claim.
	AppURL string `toml:"app_url,omitempty"`

	// Workspace is display-only bookkeeping written by `episki workspaces
	// use`. The JWT claim is the sole authority for scoping; commands must
	// never use these values as a filter source.
	Workspace Workspace `toml:"workspace,omitempty"`

	// OAuth is the CLI's own registration with the project's OAuth server,
	// made on first `episki auth login`. Not a secret: a public client whose
	// sign-ins still need the person's approval in the browser.
	OAuth OAuthClient `toml:"oauth,omitempty"`

	LastUpdateCheckUnix int64 `toml:"last_update_check_unix,omitempty"`
}

// Supabase holds the project's public addressing info.
type Supabase struct {
	// URL is the project URL, e.g. "https://abcdef.supabase.co".
	URL string `toml:"url,omitempty"`
	// AnonKey is the project's public API key sent as the `apikey` header on
	// every request — an opaque publishable key (sb_publishable_*). The TOML
	// field keeps the historical name `anon_key`. Safe to ship in the binary;
	// it identifies the project, not the user.
	AnonKey string `toml:"anon_key,omitempty"`
	// Provider is the default OAuth provider used by `episki auth login`,
	// e.g. "google" or "azure". Override per-invocation with `--provider`.
	Provider string `toml:"provider,omitempty"`
}

// OAuthClient is a dynamically registered public OAuth client. The redirect
// URI (a loopback port) is matched exactly, so it is reused with the client.
type OAuthClient struct {
	ClientID    string `toml:"client_id,omitempty"`
	RedirectURI string `toml:"redirect_uri,omitempty"`
	// ProjectURL is the Supabase project the client was registered with, so
	// pointing the CLI at another project registers afresh.
	ProjectURL string `toml:"project_url,omitempty"`
}

// Workspace is the last workspace selected via `episki workspaces use`.
type Workspace struct {
	ID   string `toml:"id,omitempty"`
	Name string `toml:"name,omitempty"`
}

// AuthorizeURL returns the Supabase Auth authorize endpoint.
func (s Supabase) AuthorizeURL() string { return s.URL + "/auth/v1/authorize" }

// TokenURL returns the Supabase Auth token endpoint.
func (s Supabase) TokenURL() string { return s.URL + "/auth/v1/token" }

// UserURL returns the Supabase Auth current-user endpoint.
func (s Supabase) UserURL() string { return s.URL + "/auth/v1/user" }

// RestURL returns the PostgREST base URL for the Data API.
func (s Supabase) RestURL() string { return s.URL + "/rest/v1" }

// Defaults returns the built-in defaults used when no config file exists.
// These point at the production episki Supabase project (custom domain
// api.episki.com); the publishable key is browser-safe by design.
func Defaults() Config {
	return Config{
		Supabase: Supabase{
			URL:      "https://api.episki.com",
			AnonKey:  "sb_publishable_aE8XQgfMHNTIlqgo_1ZhCQ_hMj1g0t7",
			Provider: "google",
		},
		AppURL: "https://app.episki.com",
	}
}

var (
	loadOnce sync.Once
	loaded   Config
	loadErr  error
)

// Load reads the config from disk, merging Defaults() with environment
// overrides (SUPABASE_URL, SUPABASE_ANON_KEY). Subsequent calls return the
// cached result.
func Load() (Config, error) {
	loadOnce.Do(func() {
		loaded, loadErr = readFromDisk()
	})
	return loaded, loadErr
}

func readFromDisk() (Config, error) {
	cfg := Defaults()

	path, err := Path()
	if err != nil {
		return cfg, err
	}

	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		// First run — fall through with defaults.
	case err != nil:
		return cfg, fmt.Errorf("read config: %w", err)
	default:
		if err := toml.Unmarshal(data, &cfg); err != nil {
			return cfg, fmt.Errorf("parse config: %w", err)
		}
	}

	if v := os.Getenv("SUPABASE_URL"); v != "" {
		cfg.Supabase.URL = v
	}
	// SUPABASE_KEY is the base repo's canonical name for the publishable
	// key; SUPABASE_ANON_KEY is kept for back-compat and wins if both are set.
	if v := os.Getenv("SUPABASE_KEY"); v != "" {
		cfg.Supabase.AnonKey = v
	}
	if v := os.Getenv("SUPABASE_ANON_KEY"); v != "" {
		cfg.Supabase.AnonKey = v
	}
	if v := os.Getenv("EPISKI_APP_URL"); v != "" {
		cfg.AppURL = v
	}
	return cfg, nil
}

// saveMu serializes this process's config writes. The update check runs in
// a goroutine beside every command, so without it two writers could
// interleave.
var saveMu sync.Mutex

// Save writes cfg to disk as-is, replacing the file atomically. Prefer
// Update: cfg from Load carries environment overrides and defaults, and
// saving it would persist those.
func Save(cfg Config) error {
	saveMu.Lock()
	defer saveMu.Unlock()
	return writeFile(cfg)
}

// Update changes the config on disk with a read-modify-write: it reads the
// file as written (without defaults or environment overrides), lets fn change
// only the fields it owns, and replaces the file atomically. Two callers
// updating different fields therefore keep each other's changes, and a
// temporary SUPABASE_URL or EPISKI_APP_URL never ends up saved.
func Update(fn func(*Config)) error {
	saveMu.Lock()
	defer saveMu.Unlock()
	cfg, err := readFileOnly()
	if err != nil {
		return err
	}
	fn(&cfg)
	return writeFile(cfg)
}

func readFileOnly() (Config, error) {
	var cfg Config
	path, err := Path()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return cfg, nil
	case err != nil:
		return cfg, fmt.Errorf("read config: %w", err)
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config: %w", err)
	}
	return cfg, nil
}

// writeFile writes to a temp file beside config.toml and renames it into
// place, so a reader (or another process) never sees a half-written file.
func writeFile(cfg Config) error {
	path, err := Path()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-*.toml")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // no-op once renamed
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if err := toml.NewEncoder(f).Encode(cfg); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	loadOnce = sync.Once{}
	return nil
}

// Path returns the absolute path to config.toml, honoring XDG_CONFIG_HOME.
func Path() (string, error) {
	if v := os.Getenv("XDG_CONFIG_HOME"); v != "" {
		return filepath.Join(v, "episki", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "episki", "config.toml"), nil
}

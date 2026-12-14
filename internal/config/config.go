// Package config reads ankitool's settings from environment variables.
// There is no config file: every setting has a sensible default.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
)

// Environment variables ankitool reads.
const (
	EnvURL = "ANKICONNECT_URL"
	EnvKey = "ANKICONNECT_KEY"
	EnvDB  = "ANKITOOL_DB"
)

// Config holds ankitool's settings.
type Config struct {
	// AnkiURL is AnkiConnect's endpoint, e.g. http://127.0.0.1:8765.
	AnkiURL string
	// AnkiKey is AnkiConnect's apiKey; empty if none is set.
	AnkiKey string
	// DBPath is the exam database file.
	DBPath string
}

// FromEnv builds a Config from environment variables, using getenv (pass
// os.Getenv in production).
func FromEnv(getenv func(string) string) (Config, error) {
	c := Config{
		AnkiURL: getenv(EnvURL),
		AnkiKey: getenv(EnvKey),
		DBPath:  getenv(EnvDB),
	}
	if c.AnkiURL == "" {
		c.AnkiURL = ankiconnect.DefaultURL
	}
	if _, err := Port(c.AnkiURL); err != nil {
		return Config{}, fmt.Errorf("%s: %w", EnvURL, err)
	}
	if c.DBPath == "" {
		p, err := defaultDBPath(getenv)
		if err != nil {
			return Config{}, err
		}
		c.DBPath = p
	}
	return c, nil
}

// Port returns the TCP port of an http(s) URL, applying scheme defaults.
func Port(raw string) (int, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return 0, fmt.Errorf("URL %q must start with http:// or https://", raw)
	}
	if u.Hostname() == "" {
		return 0, fmt.Errorf("URL %q has no host", raw)
	}
	p := u.Port()
	if p == "" {
		if u.Scheme == "https" {
			return 443, nil
		}
		return 80, nil
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("URL %q has an invalid port", raw)
	}
	return n, nil
}

// defaultDBPath follows each platform's convention for application data:
// $XDG_DATA_HOME or ~/.local/share on Linux, ~/Library/Application Support
// on macOS and %LOCALAPPDATA% on Windows.
func defaultDBPath(getenv func(string) string) (string, error) {
	var base string
	switch runtime.GOOS {
	case "windows":
		base = getenv("LOCALAPPDATA")
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, "Library", "Application Support")
	default:
		base = getenv("XDG_DATA_HOME")
		if base == "" {
			home := getenv("HOME")
			if home == "" {
				return "", errors.New("cannot find home directory; set " + EnvDB)
			}
			base = filepath.Join(home, ".local", "share")
		}
	}
	if base == "" {
		return "", errors.New("cannot find a data directory; set " + EnvDB)
	}
	return filepath.Join(base, "ankitool", "exams.db"), nil
}

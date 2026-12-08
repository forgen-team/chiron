// Package config loads chiron's settings. Everything has a working default;
// env vars (CHIRON_*) exist for the Witems app mode and troubleshooting.
package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// DefaultPort is tried first; when it is busy a random free port is used.
// (It sits in its own block, away from the ports other local tools commonly use.)
const DefaultPort = 4720

// DemoPort is the 예시 모드's first port (chiron --demo): next to DefaultPort so it never
// meets (or opens) a running real chiron; busy → a free port.
const DemoPort = 4721

type Config struct {
	// Port to listen on (127.0.0.1 only). 0 = DefaultPort, falling back to a free port.
	Port int
	// DataDir holds chiron.db and temp dirs for CLI calls.
	DataDir string
	// OpenBrowser opens the UI in the default browser after start.
	OpenBrowser bool
	// Demo is `chiron --demo`: a throwaway data folder seeded with a made-up team, no AI calls,
	// no Slack/GitHub/calendar collection. Set by the flag only (no env var, so it is never left on by accident).
	Demo bool

	// AI calls via the local claude CLI (the owner's Claude subscription).
	ClaudeBin      string // "" = auto-detect
	Model          string // extraction / persona agent
	FastModel      string // short calls
	Concurrency    int
	DailyCallLimit int // 0 = off

	// Witems is the Witems app mode (CHIRON_MODE=witems): the app runs as a
	// container inside the Witems shell.
	Witems Witems
}

// Witems app mode settings. Only read when CHIRON_MODE=witems.
type Witems struct {
	Enabled bool
	// Addr to listen on inside the container (CHIRON_LISTEN, default 0.0.0.0:8080).
	Addr string
	// AuthServiceURL is Witems project-setup; the WITEMS_SESSION cookie is checked at {AuthServiceURL}/v1/auth/me.
	AuthServiceURL string
	// OwnerUserID is the Witems user allowed to use the app (CHIRON_OWNER_USER_ID); others get 403.
	OwnerUserID string
	// Origin is the Witems origin (CHIRON_WITEMS_ORIGIN, e.g. https://witems.example.com). A request carrying another Origin is refused.
	Origin string
	// GatewayURL is the host claude-gateway (CLAUDE_GATEWAY_URL); AI calls go there instead of a local CLI.
	GatewayURL string
	// InternalToken authenticates calls to claude-gateway (WITEMS_INTERNAL_TOKEN).
	InternalToken string
}

// Load reads CHIRON_* env vars over the defaults.
func Load() Config {
	return Config{
		Port:        readInt("CHIRON_PORT", 0),
		DataDir:     readEnv("CHIRON_DATA_DIR", DefaultDataDir()),
		OpenBrowser: readEnv("CHIRON_OPEN_BROWSER", "true") != "false",

		ClaudeBin:      strings.TrimSpace(os.Getenv("CHIRON_CLAUDE_BIN")),
		Model:          readEnv("CHIRON_MODEL", "sonnet"),
		FastModel:      readEnv("CHIRON_FAST_MODEL", "haiku"),
		Concurrency:    readInt("CHIRON_CONCURRENCY", 2),
		DailyCallLimit: readInt("CHIRON_DAILY_CALL_LIMIT", 0),

		Witems: loadWitems(),
	}
}

func loadWitems() Witems {
	return Witems{
		Enabled:        strings.EqualFold(strings.TrimSpace(os.Getenv("CHIRON_MODE")), "witems"),
		Addr:           readEnv("CHIRON_LISTEN", "0.0.0.0:8080"),
		AuthServiceURL: strings.TrimRight(strings.TrimSpace(os.Getenv("AUTH_SERVICE_URL")), "/"),
		OwnerUserID:    strings.TrimSpace(os.Getenv("CHIRON_OWNER_USER_ID")),
		Origin:         strings.TrimRight(strings.TrimSpace(os.Getenv("CHIRON_WITEMS_ORIGIN")), "/"),
		GatewayURL:     strings.TrimRight(strings.TrimSpace(os.Getenv("CLAUDE_GATEWAY_URL")), "/"),
		InternalToken:  strings.TrimSpace(os.Getenv("WITEMS_INTERNAL_TOKEN")),
	}
}

// Validate reports the first missing setting the Witems mode cannot start without.
func (w Witems) Validate() error {
	switch {
	case w.AuthServiceURL == "":
		return errors.New("CHIRON_MODE=witems needs AUTH_SERVICE_URL")
	case w.OwnerUserID == "":
		return errors.New("CHIRON_MODE=witems needs CHIRON_OWNER_USER_ID")
	case w.Origin == "":
		return errors.New("CHIRON_MODE=witems needs CHIRON_WITEMS_ORIGIN")
	case w.GatewayURL == "":
		return errors.New("CHIRON_MODE=witems needs CLAUDE_GATEWAY_URL")
	case w.InternalToken == "":
		return errors.New("CHIRON_MODE=witems needs WITEMS_INTERNAL_TOKEN (claude-gateway)")
	}
	return nil
}

// DefaultDataDir is ~/Library/Application Support/Chiron on macOS and
// $XDG_DATA_HOME/chiron (~/.local/share/chiron) elsewhere.
func DefaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".chiron"
	}
	return defaultDataDir(runtime.GOOS, home, os.Getenv("XDG_DATA_HOME"))
}

func defaultDataDir(goos, home, xdgDataHome string) string {
	if goos == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "Chiron")
	}
	if xdgDataHome != "" && filepath.IsAbs(xdgDataHome) {
		return filepath.Join(xdgDataHome, "chiron")
	}
	return filepath.Join(home, ".local", "share", "chiron")
}

func readInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func readEnv(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

package config

import (
	"path/filepath"
	"testing"
)

func TestDefaultDataDir(t *testing.T) {
	cases := []struct {
		goos, xdg, want string
	}{
		{"darwin", "", filepath.Join("/h", "Library", "Application Support", "Chiron")},
		{"darwin", "/x", filepath.Join("/h", "Library", "Application Support", "Chiron")},
		{"linux", "", filepath.Join("/h", ".local", "share", "chiron")},
		{"linux", "/x", filepath.Join("/x", "chiron")},
		{"linux", "relative", filepath.Join("/h", ".local", "share", "chiron")},
	}
	for _, tc := range cases {
		if got := defaultDataDir(tc.goos, "/h", tc.xdg); got != tc.want {
			t.Errorf("%s xdg=%q: got %q, want %q", tc.goos, tc.xdg, got, tc.want)
		}
	}
}

func TestWitemsValidate(t *testing.T) {
	full := Witems{AuthServiceURL: "a", OwnerUserID: "o", Origin: "https://w", GatewayURL: "g", InternalToken: "t"}
	if err := full.Validate(); err != nil {
		t.Fatalf("complete settings: %v", err)
	}
	missing := full
	missing.OwnerUserID = ""
	if err := missing.Validate(); err == nil {
		t.Fatal("missing owner must fail")
	}
}

func TestLoadReadsMode(t *testing.T) {
	t.Setenv("CHIRON_MODE", "Witems")
	t.Setenv("CHIRON_PORT", "-3")
	cfg := Load()
	if !cfg.Witems.Enabled {
		t.Fatal("CHIRON_MODE=Witems should enable the app mode (case-insensitive)")
	}
	if cfg.Port != 0 {
		t.Fatalf("negative port falls back to 0, got %d", cfg.Port)
	}
}

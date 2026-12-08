package main

import (
	"net"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/config"
)

func TestParseArgsDemo(t *testing.T) {
	base := config.Config{DataDir: "/real/data", OpenBrowser: true}
	var out strings.Builder
	cfg, showVersion, err := parseArgs([]string{"--demo", "--no-browser"}, base, &out)
	if err != nil || !cfg.Demo || showVersion || cfg.OpenBrowser {
		t.Fatalf("--demo → %+v version=%v err=%v", cfg, showVersion, err)
	}
	if cfg.DataDir != "/real/data" || cfg.Port != 0 {
		t.Errorf("parse alone must not choose folder or port: %+v", cfg)
	}
	if cfg, _, err := parseArgs([]string{"--port", "4800"}, base, &out); err != nil || cfg.Demo || cfg.Port != 4800 {
		t.Errorf("no --demo: %+v %v", cfg, err)
	}
	if cfg, _, err := parseArgs([]string{"--version"}, base, &out); err != nil || cfg.Demo {
		t.Errorf("--version: %+v %v", cfg, err)
	}
	// An example team never goes into a chosen data folder or the Witems mode.
	for _, args := range [][]string{{"--demo", "--data-dir", "/real/data"}, {"--data-dir=/x", "--demo"}} {
		if _, _, err := parseArgs(args, base, &out); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
	witems := base
	witems.Witems.Enabled = true
	if _, _, err := parseArgs([]string{"--demo"}, witems, &out); err == nil {
		t.Error("--demo accepted in the Witems mode")
	}
	if _, _, err := parseArgs([]string{"extra"}, base, &out); err == nil {
		t.Error("stray argument accepted")
	}
}

// listenDemo never meets a running real chiron: its default is next to the real port, busy → a free one.
func TestListenDemoPort(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	if ln, _, err := listenDemo(port); err == nil {
		_ = ln.Close()
		t.Error("an explicit busy port was accepted")
	}
	ln, existing, err := listenDemo(0)
	if err != nil || existing != "" {
		t.Fatalf("listenDemo(0) = %v %q", err, existing)
	}
	defer ln.Close()
	if got := ln.Addr().(*net.TCPAddr).Port; got == config.DefaultPort {
		t.Errorf("demo took the real port %d", got)
	}
}

// The framing switch for the screen-measuring harness: only chiron --demo in
// the standalone app, bound to loopback, with CHIRON_DEV_FRAME_ANCESTORS
// exactly "1". By default, with real data, in the Witems app mode (production)
// or on any other bind address framing stays refused.
func TestLocalFramesOnlyForDemoHarness(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == envDevFrames {
				return v
			}
			return ""
		}
	}
	loop := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 4721}
	loop6 := &net.TCPAddr{IP: net.IPv6loopback, Port: 4721}
	public := &net.TCPAddr{IP: net.IPv4zero, Port: 8080}
	lan := &net.TCPAddr{IP: net.IPv4(192, 168, 0, 10), Port: 4721}
	demo := config.Config{Demo: true}
	cases := []struct {
		name string
		cfg  config.Config
		addr net.Addr
		val  string
		want bool
	}{
		{"demo on loopback with 1", demo, loop, "1", true},
		{"demo on ipv6 loopback with 1", demo, loop6, "1", true},
		{"default (no variable)", demo, loop, "", false},
		{"other values", demo, loop, "true", false},
		{"real data", config.Config{}, loop, "1", false},
		{"witems app mode", config.Config{Witems: config.Witems{Enabled: true}}, public, "1", false},
		{"witems even with demo on loopback", config.Config{Demo: true, Witems: config.Witems{Enabled: true}}, loop, "1", false},
		{"bound to all interfaces", demo, public, "1", false},
		{"bound to a LAN address", demo, lan, "1", false},
		{"not a TCP address", demo, &net.UnixAddr{Name: "/tmp/x", Net: "unix"}, "1", false},
	}
	for _, tc := range cases {
		if got := localFramesAllowed(tc.cfg, tc.addr, env(tc.val)); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Release files have one name everywhere: chiron-v<version>-<os>-<arch>.tar.gz — the name the public
// release and the Homebrew cask use. goreleaser is not installed on every machine, so the
// name_template is rendered here by hand and `make release` is read with `make -n`.
func repoFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGoreleaserArchiveNames(t *testing.T) {
	cfg := repoFile(t, ".goreleaser.yaml")
	m := regexp.MustCompile(`(?m)^    name_template: "([^"]*)"$`).FindStringSubmatch(cfg)
	if m == nil {
		t.Fatal("archives[0].name_template not found in .goreleaser.yaml")
	}
	for _, tc := range []struct{ os, arch, want string }{
		{"darwin", "arm64", "chiron-v1.2.3-darwin-arm64"},
		{"darwin", "amd64", "chiron-v1.2.3-darwin-amd64"},
		{"linux", "amd64", "chiron-v1.2.3-linux-amd64"},
		{"linux", "arm64", "chiron-v1.2.3-linux-arm64"},
	} {
		got := strings.NewReplacer("{{ .ProjectName }}", "chiron", "{{ .Version }}", "1.2.3", "{{ .Os }}", tc.os, "{{ .Arch }}", tc.arch).Replace(m[1])
		if got != tc.want {
			t.Errorf("name_template renders %q, want %q", got, tc.want)
		}
	}
	if !strings.Contains(cfg, "formats: [tar.gz]") || strings.Contains(cfg, "format_overrides") || strings.Contains(cfg, "universal_binaries") {
		t.Error(".goreleaser.yaml must make tar.gz archives per architecture (no zip override, no universal binary)")
	}
}

func TestMakeReleaseArchiveNames(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not installed")
	}
	cmd := exec.Command("make", "-n", "-C", filepath.Join("..", ".."), "release", "VERSION=v1.2.3")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make -n release: %v\n%s", err, out)
	}
	// the loop is printed once with the shell variable, so look for the pattern that builds the names
	if !strings.Contains(string(out), "dist/release/chiron-v1.2.3-$t.tar.gz") || !strings.Contains(string(out), "darwin-arm64 darwin-amd64 linux-amd64 linux-arm64") {
		t.Errorf("make release does not name archives chiron-v<version>-<os>-<arch>.tar.gz:\n%s", out)
	}
	if strings.Contains(string(out), "macos-universal") {
		t.Errorf("make release still makes a macos-universal archive:\n%s", out)
	}
}

func TestReleaseDocsUseTheSameNames(t *testing.T) {
	doc := repoFile(t, "docs/RELEASING.md")
	if !strings.Contains(doc, "chiron-v<version>-<os>-<arch>.tar.gz") {
		t.Error("docs/RELEASING.md does not name the release files chiron-v<version>-<os>-<arch>.tar.gz")
	}
	for _, f := range []string{"docs/RELEASING.md", ".goreleaser.yaml", "Makefile"} {
		if strings.Contains(repoFile(t, f), "macos-universal") {
			t.Errorf("%s still mentions macos-universal", f)
		}
	}
}

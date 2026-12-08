package feedbackdraft

import (
	"os"
	"path/filepath"
	"testing"
)

// checkGolden compares got with testdata/<name>. CHIRON_UPDATE_GOLDEN=1 writes
// the file instead (only when a ko prompt change is intended).
func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("CHIRON_UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s: the Korean prompt changed (it must stay byte for byte the same as before AI output languages)\ngot:\n%s", name, got)
	}
}

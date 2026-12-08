package demo

import (
	"os"
	"testing"
)

// The developer's own locale must not change the tests: each test picks the
// example team's language itself (eachLang, or CHIRON_LANG in the test).
func TestMain(m *testing.M) {
	for _, k := range []string{"CHIRON_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		os.Unsetenv(k)
	}
	os.Exit(m.Run())
}

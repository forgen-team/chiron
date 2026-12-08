package statetrack

import (
	"os"
	"testing"

	"github.com/forgen-team/chiron/internal/i18n"
)

// The tests compare the Korean screen text (CHIRON_LANG=ko, the Korean
// setting); the English text is checked by the tests that set CHIRON_LANG=en.
// The developer's own locale must not change them.
func TestMain(m *testing.M) {
	os.Setenv(i18n.EnvLang, "ko")
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		os.Unsetenv(k)
	}
	os.Exit(m.Run())
}

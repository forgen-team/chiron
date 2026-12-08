package handlers

import (
	"os"
	"testing"
)

// The tests expect the default language (English) unless they set one: the
// developer's own locale (LC_ALL / LC_MESSAGES / LANG, e.g. a Korean Mac) must
// not change them.
func TestMain(m *testing.M) {
	for _, k := range []string{"CHIRON_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		os.Unsetenv(k)
	}
	os.Exit(m.Run())
}

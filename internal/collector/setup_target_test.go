package collector

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// --setup shows the standalone address with the port the app reads
// (CHIRON_PORT), not a fixed 4720 (6라운드 감사 X9).
func TestSetupHintUsesThePort(t *testing.T) {
	for _, tc := range []struct {
		env, want string
	}{
		{"4805", "http://127.0.0.1:4805"},
		{"", "http://127.0.0.1:4720"},
		{"not-a-port", "http://127.0.0.1:4720"},
	} {
		o := Options{ConfigPath: filepath.Join(t.TempDir(), "collector.json"), Now: time.Now,
			Getenv: func(k string) string {
				if k == "CHIRON_PORT" {
					return tc.env
				}
				return ""
			}}
		var out, errOut bytes.Buffer
		run(o, []string{"slack", "--setup"}, strings.NewReader("\n"), &out, &errOut)
		if !strings.Contains(out.String(), tc.want+" ") {
			t.Errorf("CHIRON_PORT=%q: hint %q does not show %s", tc.env, out.String(), tc.want)
		}
		if tc.env == "4805" && strings.Contains(out.String(), "4720") {
			t.Errorf("CHIRON_PORT=4805: hint still shows 4720: %q", out.String())
		}
	}
}

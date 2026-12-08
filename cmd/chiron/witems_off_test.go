//go:build !witems

package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/config"
)

// 공개판(-tags witems 없음): CHIRON_MODE=witems 는 조용히 단독판으로 돌지 않고, 포트를 열기 전에 무엇이 빠졌는지 알리고 끝난다.
func TestWitemsModeNotBuilt(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir(), Witems: config.Witems{Enabled: true, Addr: "127.0.0.1:0", AuthServiceURL: "http://auth.invalid",
		OwnerUserID: "o", Origin: "https://witems.test", GatewayURL: "http://gateway.invalid", InternalToken: "t"}}
	err := run(cfg)
	if !errors.Is(err, errWitemsNotBuilt) {
		t.Fatalf("run in the Witems mode without -tags witems: %v", err)
	}
	for _, want := range []string{"CHIRON_MODE=witems", "-tags witems", "make build-internal"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not name %q: %v", want, err)
		}
	}
}

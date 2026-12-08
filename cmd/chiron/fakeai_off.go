//go:build !chiron_fakeai

package main

import (
	"github.com/forgen-team/chiron/internal/aisend"
)

// withFake returns the real client. The fake AI exists only in binaries built
// with -tags chiron_fakeai (fakeai_on.go), never in `make build`.
func withFake(real aisend.Generator) aisend.Generator { return real }

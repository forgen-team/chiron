//go:build !witems

package main

import (
	"github.com/forgen-team/chiron/internal/config"
	httpapi "github.com/forgen-team/chiron/internal/http"
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/store"
)

// The public build has no Witems app mode (internal/witems is not compiled in).
// CHIRON_MODE=witems stops at start-up with errWitemsNotBuilt instead of being
// ignored — a standalone server must never start where a guarded app was meant.

var errWitemsNotBuilt error = i18n.E("cli.witems_not_built")

// witemsBuilt reports whether this binary can run CHIRON_MODE=witems: it cannot.
func witemsBuilt() error { return errWitemsNotBuilt }

// wireWitems is never reached: run stops on witemsBuilt first.
func wireWitems(*httpapi.RouterDependencies, config.Witems, *store.SQLiteStore) {
	panic(errWitemsNotBuilt)
}

// witemsStatus is never reached: run stops on witemsBuilt first.
func witemsStatus(*llm.ClaudeGatewayClient) handlers.ClaudeStatusSource {
	panic(errWitemsNotBuilt)
}

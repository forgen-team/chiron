//go:build witems

package main

import (
	"github.com/forgen-team/chiron/internal/config"
	httpapi "github.com/forgen-team/chiron/internal/http"
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/internal/witems"
)

// The Witems app mode (CHIRON_MODE=witems) is in binaries built with -tags witems
// (호스트 모드 빌드, `make build-internal`). The public build has witems_off.go instead.

// witemsBuilt reports whether this binary can run CHIRON_MODE=witems (nil: it can).
func witemsBuilt() error { return nil }

// wireWitems puts the Witems guard and the app files on the API.
func wireWitems(deps *httpapi.RouterDependencies, app config.Witems, st *store.SQLiteStore) {
	// No InternalToken: other Witems services get no internal API (no
	// collection path into teammate notes). The token is only for calls out to claude-gateway.
	// The Mac collector token opens /v1/collect/slack/{targets,messages,people,mentions,request,request/start,request/finish} and /v1/collect/cx/{targets,feedback,prs} only (handlers.CollectorPaths).
	guard := &witems.Guard{AuthServiceURL: app.AuthServiceURL, OwnerUserID: app.OwnerUserID, Origin: app.Origin,
		CollectorPaths: handlers.CollectorPaths, CheckCollector: st.CheckCollectorToken}
	deps.Guard = guard.Middleware
	deps.App = witems.AppHandler(version)
}

// witemsStatus reports the host claude-gateway in the shape of the local CLI status.
func witemsStatus(gw *llm.ClaudeGatewayClient) handlers.ClaudeStatusSource {
	return witems.GatewayStatus{Client: gw}
}

//go:build local

package gateway

import (
	"context"
	"net/http"

	"github.com/nebari-dev/javo/internal/buildinfo"
	"github.com/nebari-dev/javo/internal/config"
	"github.com/nebari-dev/javo/internal/gateway/agenttoken"
	"github.com/nebari-dev/javo/internal/gateway/authn"
)

// serviceTokens is the agent token broker as the Frames endpoint sees it.
type serviceTokens interface {
	Token(ctx context.Context, r agenttoken.Request) (agenttoken.Issued, error)
}

// mountFrames is the Frames endpoint of a binary built with the tag local:
// none. The server refuses frames.enabled in a local build before a gateway
// is built (refuseLeftOut), so go-sdk is not carried; one built with it
// anyway does not start.
func mountFrames(*http.ServeMux, *authn.Authenticator, serviceTokens, config.FramesCfg, bool) {
	panic(buildinfo.LeftOut("Frames (frames.enabled)"))
}

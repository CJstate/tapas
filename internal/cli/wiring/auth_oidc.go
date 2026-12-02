//go:build !local

package wiring

import (
	"github.com/nebari-dev/javo/internal/config"
	"github.com/nebari-dev/javo/internal/ext/authprovider"
	"github.com/nebari-dev/javo/internal/features/authoidc"
)

// oidcProvider signs people in through the identity provider c names.
// Discovery runs in the background for the life of the process. With
// offline (agentTokens.enabled) each sign-in is followed by the second
// request, which collects an offline token; the provider can mint and
// revoke either way.
func oidcProvider(c config.OIDC, urls config.URLs, offline bool) authprovider.Provider {
	if offline {
		return authoidc.New(c, urls, nil, authoidc.WithOfflineTokens())
	}
	return authoidc.New(c, urls, nil)
}

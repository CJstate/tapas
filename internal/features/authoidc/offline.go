package authoidc

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/nebari-dev/javo/internal/ext/authprovider"
)

// RFC 8693 names. oauth2 has no token-exchange grant, so the exchange is a
// plain form POST to the token endpoint.
const (
	grantTokenExchange = "urn:ietf:params:oauth:grant-type:token-exchange"
	tokenTypeAccess    = "urn:ietf:params:oauth:token-type:access_token"
	// maxTokenAnswer is the most of a token endpoint answer read, as oauth2
	// reads (internal/token.go doTokenRoundTrip).
	maxTokenAnswer = 1 << 20
)

var _ authprovider.OfflineMinter = (*Provider)(nil)

// Mint refreshes with the offline token, exchanges the fresh access token for
// one whose requested audience is audience and requested scope is scope (sent
// as given), verifies the issued token's signature, issuer and expiry, checks
// that its subject is the refreshed access token's, and returns it with its
// aud and exp as issued. It does not judge the audience: the broker does.
// Minted.Offline is set whenever the refresh succeeded, also with an error
// from what follows, because the provider may have rotated the token. Each
// request has the provider client's timeout. No error text carries a response
// body or a token: verification errors are not repeated, since go-oidc puts
// the JWKS answer's body in its own.
func (p *Provider) Mint(ctx context.Context, offline, audience, scope string) (authprovider.Minted, error) {
	d := p.discovery()
	if d == nil {
		return authprovider.Minted{}, fmt.Errorf("%w: discovery has not succeeded", authprovider.ErrUnavailable)
	}
	// One attempt: with the auth style left to detect, oauth2 sends a failed
	// refresh again with the secret in the form (internal/token.go:216-246),
	// which doubles a timeout and can present a token Keycloak already
	// rotated. A confidential client authenticates in the header, as exchange
	// and RevokeOffline do; a public client sends its id in the form
	// (internal/token.go:187-191). p.oauth builds a new Config per call, so
	// this changes no other caller.
	conf := p.oauth(d, "")
	conf.Endpoint.AuthStyle = oauth2.AuthStyleInParams
	if conf.ClientSecret != "" {
		conf.Endpoint.AuthStyle = oauth2.AuthStyleInHeader
	}
	// The refresh follows no redirect: a 307 or 308 would re-post the offline
	// token to wherever it points. A 3xx comes back as a RetrieveError with
	// no invalid_grant, so it is ErrUnavailable below.
	rctx := oidc.ClientContext(ctx, p.noRedirectClient())
	tok, err := conf.TokenSource(rctx, &oauth2.Token{RefreshToken: offline}).Token()
	ctx = oidc.ClientContext(ctx, p.client)
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) && re.ErrorCode == "invalid_grant" {
			return authprovider.Minted{}, authprovider.ErrRevoked
		}
		return authprovider.Minted{}, fmt.Errorf("%w: refresh: %s", authprovider.ErrUnavailable, errText(err))
	}
	// oauth2 keeps the token it was given when the answer has none.
	m := authprovider.Minted{Offline: tok.RefreshToken}

	refreshed, err := d.access.Verify(ctx, tok.AccessToken)
	if err != nil || refreshed.Subject == "" {
		return m, fmt.Errorf("%w: the refreshed access token did not verify", authprovider.ErrUnverifiable)
	}
	raw, err := p.exchange(ctx, d, tok.AccessToken, audience, scope)
	if err != nil {
		return m, err
	}
	issued, err := d.access.Verify(ctx, raw)
	if err != nil {
		return m, fmt.Errorf("%w: the issued token did not verify", authprovider.ErrUnverifiable)
	}
	if subtle.ConstantTimeCompare([]byte(issued.Subject), []byte(refreshed.Subject)) != 1 {
		return m, fmt.Errorf("%w: the issued token names another subject", authprovider.ErrUnverifiable)
	}
	m.Token, m.Expires, m.Audience = raw, issued.Expiry, issued.Audience
	return m, nil
}

// noRedirectClient is p.client (same transport and timeout) answering a
// redirect as the response itself. Followed, a 301, 302 or 303 from a proxy
// in front of the provider becomes a GET that a login page may answer 200,
// and a 307 or 308 re-posts the token to wherever it points.
func (p *Provider) noRedirectClient() *http.Client {
	c := *p.client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// exchange asks the token endpoint for an access token for audience and
// scope in place of subject (RFC 8693) and returns it unverified. The client
// authenticates as oauth2 does by default, in the Authorization header with
// both parts form-escaped (RFC 6749 2.3.1); a public client sends its id in
// the form.
func (p *Provider) exchange(ctx context.Context, d *discovered, subject, audience, scope string) (string, error) {
	form := url.Values{
		"grant_type":           {grantTokenExchange},
		"subject_token":        {subject},
		"subject_token_type":   {tokenTypeAccess},
		"requested_token_type": {tokenTypeAccess},
		"audience":             {audience},
	}
	if scope != "" {
		form.Set("scope", scope)
	}
	secret := p.secret()
	if secret == "" {
		form.Set("client_id", p.cfg.ClientID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.provider.Endpoint().TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("%w: token exchange: %s", authprovider.ErrUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if secret != "" {
		req.SetBasicAuth(url.QueryEscape(p.cfg.ClientID), url.QueryEscape(secret))
	}
	resp, err := p.noRedirectClient().Do(req)
	if err != nil {
		// A transport error names the token endpoint's URL, which holds no secret.
		return "", fmt.Errorf("%w: token exchange: %s", authprovider.ErrUnavailable, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenAnswer))
	if err != nil {
		return "", fmt.Errorf("%w: token exchange answer unreadable", authprovider.ErrUnavailable)
	}
	var out struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	_ = json.Unmarshal(body, &out)
	switch {
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		// Any answer that is not a success, 429 and 5xx included, is a
		// refusal: ErrUnavailable is only for no answer (Q51). Like errText:
		// the status and the OAuth error code, not the body.
		return "", fmt.Errorf("%w: token exchange answered %d (%s)", authprovider.ErrExchangeRefused, resp.StatusCode, out.Error)
	case out.AccessToken == "":
		return "", fmt.Errorf("%w: the token exchange answered no access token", authprovider.ErrUnverifiable)
	}
	return out.AccessToken, nil
}

// RevokeOffline asks the provider's revocation endpoint (RFC 7009) to end the
// offline token, with token_type_hint=refresh_token and the client
// authenticated as in exchange. Only a 2xx is final; Keycloak answers 200 for
// a token that is already dead. A provider with no revocation endpoint is a
// plain error, also final, since asking again cannot help. Every other
// outcome (discovery not finished, no answer, any other status) is
// ErrUnavailable, and an answer's status is in the text; the body is not read
// (Q102). A redirect is not followed: it is that other status.
func (p *Provider) RevokeOffline(ctx context.Context, offline string) error {
	d := p.discovery()
	if d == nil {
		return fmt.Errorf("%w: discovery has not succeeded", authprovider.ErrUnavailable)
	}
	if d.revocation == "" {
		return errors.New("the provider has no revocation endpoint")
	}
	form := url.Values{"token": {offline}, "token_type_hint": {"refresh_token"}}
	secret := p.secret()
	if secret == "" {
		form.Set("client_id", p.cfg.ClientID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.revocation, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("%w: revocation: %s", authprovider.ErrUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if secret != "" {
		req.SetBasicAuth(url.QueryEscape(p.cfg.ClientID), url.QueryEscape(secret))
	}
	resp, err := p.noRedirectClient().Do(req)
	if err != nil {
		// A transport error names the revocation endpoint's URL, which holds no secret.
		return fmt.Errorf("%w: revocation: %s", authprovider.ErrUnavailable, err)
	}
	// Drain a little so the connection can be reused; the body is never shown.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxTokenAnswer))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("%w: revocation endpoint answered %d", authprovider.ErrUnavailable, resp.StatusCode)
	}
	return nil
}

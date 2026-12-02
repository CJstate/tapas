// Package agenttoken is the agent token broker: it keeps each person's
// offline token, sealed, and hands a coding agent's request a short-lived
// token for one listed service, minted from it. The offline token never
// leaves the package.
package agenttoken

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/tink-crypto/tink-go/v2/tink"

	"github.com/nebari-dev/javo/internal/auth/token"
	"github.com/nebari-dev/javo/internal/ext/authprovider"
	"github.com/nebari-dev/javo/internal/store"
)

// Errors from Token, each matched with errors.Is.
var (
	// ErrOff is the switch being off: nothing was read.
	ErrOff = errors.New("agent tokens are off")
	// ErrServiceNotListed is a service not in agentTokens.services: nothing
	// was read and the provider was not asked.
	ErrServiceNotListed = errors.New("service not listed for agent tokens")
	// ErrSignInAgain means the person has no usable stored token: none was
	// collected, it does not open, the provider refused it, it was revoked
	// while a token was minted, or it is older than MaxAge.
	ErrSignInAgain = errors.New("sign in to Tapas again")
	// ErrUnavailable means no token can be handed out now and the stored
	// token is kept: the provider could not be asked, refused the exchange,
	// issued a token that does not verify or names another audience, or
	// another replica held the refresh lease past LeaseWait.
	ErrUnavailable = errors.New("agent token unavailable")
)

// ErrScopeTooLow is the agent token's scope being below the service's
// minTokenScope (Q77): nothing was read and the provider was not asked.
var ErrScopeTooLow = errors.New("agent token scope below the service's minimum")

// The refresh lease (Q89), with Q97's values: LeaseFor 30 s, Mint under
// MintDeadline 25 s, a loser re-reads every LeaseRecheck 250 ms for up to
// LeaseWait 5 s.
const LeaseFor, MintDeadline, LeaseRecheck, LeaseWait = 30 * time.Second, 25 * time.Second, 250 * time.Millisecond, 5 * time.Second

// AgentApp is the kind of an agent that is an app; its ID is the app's
// "namespace/name". The only kind until agentic jobs exist (Q45).
const AgentApp = "app"

// Agent is the coding agent a request came from. It is logged and
// otherwise ignored.
type Agent struct{ Kind, ID string }

// Request is a coding agent asking for a token for one service, built by
// authn.AgentRequest.
type Request struct {
	Person  string // the person's name, as in authz.Principal.ID
	Agent   Agent
	Service string // a name from agentTokens.services
	// TokenScope is the scope of the agent's own Tapas token (internal/auth/token). The broker
	// compares it with the service's MinScope only (Q77); above that the consumer decides per
	// operation what a scope may do (Q67).
	TokenScope token.Scope
}

// Issued is a token for one service and its exp.
type Issued struct {
	Token   string
	Expires time.Time
}

// Service is one entry of agentTokens.services.
type Service struct {
	Name, Audience, Scope string
	MinScope              token.Scope // from minTokenScope (Q77)
}

// Config is what New needs.
type Config struct {
	Services []Service
	Rows     *store.OfflineTokens
	Key      tink.AEAD
	Minter   authprovider.OfflineMinter
	MaxAge   time.Duration    // api.tokens.groupsMaxAge: how long after collection a stored token is used (Q75)
	Now      func() time.Time // nil means time.Now
}

// Broker hands out tokens minted from each person's stored offline token.
// A nil *Broker is the switch being off; every method is safe on it.
type Broker struct {
	services map[string]Service
	rows     *store.OfflineTokens
	vault    vault
	minter   authprovider.OfflineMinter
	maxAge   time.Duration
	now      func() time.Time
	cache    cache
	// leaseFor is LeaseFor; a test shortens it.
	leaseFor time.Duration
	// rotate is rows.Rotate; a test makes it block.
	rotate func(ctx context.Context, person, rev, sealed string) (string, error)
	// takeLease is rows.Lease; a test makes it slow.
	takeLease func(ctx context.Context, person, rev string, leaseFor time.Duration) (bool, error)
	locks     keyedLock
}

// New makes a broker. It refuses a nil Key, Rows or Minter, and a MaxAge
// that is not positive.
func New(c Config) (*Broker, error) {
	switch {
	case c.Key == nil:
		return nil, errors.New("agenttoken: no key")
	case c.Rows == nil:
		return nil, errors.New("agenttoken: no rows")
	case c.Minter == nil:
		return nil, errors.New("agenttoken: no minter")
	case c.MaxAge <= 0:
		return nil, fmt.Errorf("agenttoken: MaxAge %v is not positive", c.MaxAge)
	}
	b := &Broker{
		services: make(map[string]Service, len(c.Services)),
		rows:     c.Rows,
		vault:    vault{key: c.Key},
		minter:   c.Minter,
		maxAge:   c.MaxAge,
		now:      c.Now,
		leaseFor: LeaseFor,
	}
	b.rotate = b.rows.Rotate
	b.takeLease = b.rows.Lease
	if b.now == nil {
		b.now = time.Now
	}
	for _, s := range c.Services {
		b.services[s.Name] = s
	}
	return b, nil
}

// Enabled reports whether the switch is on.
func (b *Broker) Enabled() bool { return b != nil }

// Token hands the request's agent a token for the named service only (its
// aud is exactly the service's audience) and for the request's person,
// with its exp. Each token handed out, cache hits included, is one
// agent_token.issued line.
func (b *Broker) Token(ctx context.Context, r Request) (Issued, error) {
	if b == nil {
		return Issued{}, ErrOff
	}
	svc, ok := b.services[r.Service]
	if !ok {
		return Issued{}, ErrServiceNotListed
	}
	if !r.TokenScope.AtLeast(svc.MinScope) {
		return Issued{}, ErrScopeTooLow
	}
	iss, hit, err := b.token(ctx, r.Person, svc)
	if err != nil {
		return Issued{}, err
	}
	slog.Info("agent_token.issued", "person", r.Person, "agent_kind", r.Agent.Kind, "agent_id", r.Agent.ID,
		"service", svc.Name, "cached", hit)
	return iss, nil
}

// token answers from the cache, or mints under the person's lock. hit is
// whether the token came from the cache.
func (b *Broker) token(ctx context.Context, person string, svc Service) (iss Issued, hit bool, err error) {
	row, _, err := b.read(ctx, person)
	if err != nil {
		return Issued{}, false, err
	}
	if iss, ok := b.cache.get(person, svc.Name, row.Gen, b.now()); ok {
		return iss, true, nil
	}
	unlock := b.locks.lock(person)
	defer unlock()
	return b.mint(ctx, person, svc, 1)
}

// read is the person's live row and its token, opened. No row, a row past
// MaxAge (left for the janitor, Q75) and a row that does not open (deleted)
// are ErrSignInAgain, with the person's cache entries dropped.
func (b *Broker) read(ctx context.Context, person string) (store.OfflineToken, string, error) {
	row, err := b.rows.Get(ctx, person)
	if errors.Is(err, store.ErrNotFound) {
		b.cache.drop(person)
		return store.OfflineToken{}, "", ErrSignInAgain
	}
	if err != nil {
		return store.OfflineToken{}, "", fmt.Errorf("agenttoken: read the stored token: %w", err)
	}
	if b.now().Sub(row.CollectedAt) > b.maxAge {
		b.cache.drop(person)
		return store.OfflineToken{}, "", ErrSignInAgain
	}
	offline, err := b.vault.open(person, row.Sealed)
	if err != nil {
		if _, err := b.rows.DeleteRev(ctx, person, row.Rev); err != nil {
			return store.OfflineToken{}, "", fmt.Errorf("agenttoken: delete a stored token that does not open: %w", err)
		}
		b.cache.drop(person)
		return store.OfflineToken{}, "", ErrSignInAgain
	}
	return row, offline, nil
}

// mint runs under the person's lock: it reads the row again, answers from
// the cache when one that waited finds what the first one stored, takes the
// refresh lease and asks the provider. restarts is how many more times the
// call may start over with the row as it is now.
func (b *Broker) mint(ctx context.Context, person string, svc Service, restarts int) (Issued, bool, error) {
	row, offline, err := b.read(ctx, person)
	if err != nil {
		return Issued{}, false, err
	}
	if iss, ok := b.cache.get(person, svc.Name, row.Gen, b.now()); ok {
		return iss, true, nil
	}
	again := func() (Issued, bool, error) {
		if restarts == 0 {
			return Issued{}, false, ErrUnavailable
		}
		return b.mint(ctx, person, svc, restarts-1)
	}
	changed, leased, err := b.lease(ctx, row)
	if err != nil {
		return Issued{}, false, err
	}
	if changed {
		return again()
	}

	// Mint's deadline and the writes' below count from the same instant,
	// the start of the Lease call that took the lease, so a slow lease
	// commit does not let the lease pass while Mint still runs.
	mctx, cancel := context.WithDeadline(ctx, leased.Add(MintDeadline))
	m, merr := b.minter.Mint(mctx, offline, svc.Audience, svc.Scope)
	cancel()

	// The provider may have rotated the token: keep it even when the
	// caller has gone, or the stored one may be dead. The writes end when
	// the lease could pass: the database set refreshing_until no earlier
	// than leased plus leaseFor, so another replica cannot be let in while
	// these still run, and a hung write does not hold the person's lock
	// longer than the lease would keep other replicas out.
	wctx, wcancel := context.WithDeadline(context.WithoutCancel(ctx), leased.Add(b.leaseFor))
	defer wcancel()
	rotated, conflict := false, false
	if m.Offline != "" && m.Offline != offline {
		sealed, err := b.vault.seal(person, m.Offline)
		if err != nil {
			return Issued{}, false, err
		}
		_, err = b.rotate(wctx, person, row.Rev, sealed)
		switch {
		case err == nil:
			rotated = true
		case errors.Is(err, store.ErrNotFound):
			// Revoked, blocked, removed or deleted by another replica's
			// DeleteRev while this ran (Q48, Q74). One revocation ends
			// more than the token sent (Slice 1's C6), so the rotated
			// token is neither kept for revocation nor sent (Q90, Q103).
			b.cache.drop(person)
			return Issued{}, false, ErrSignInAgain
		case errors.Is(err, store.ErrConflict):
			conflict = true // another writer was first, and its value stays (Q61)
		default:
			return Issued{}, false, fmt.Errorf("agenttoken: keep the rotated token: %w", err)
		}
	}
	if !rotated {
		if err := b.rows.Release(wctx, person, row.Rev); err != nil {
			return Issued{}, false, fmt.Errorf("agenttoken: release the refresh lease: %w", err)
		}
	}

	switch {
	case errors.Is(merr, authprovider.ErrRevoked):
		return b.refused(ctx, person, row, again)
	case merr != nil && ctx.Err() != nil:
		// The caller went away, not the provider (owner, checkpoint C4).
		return Issued{}, false, ctx.Err()
	case merr != nil:
		slog.Error("agent_token.mint_failed", "service", svc.Name, "reason", mintFailure(merr))
		return Issued{}, false, ErrUnavailable
	}

	if !rotated {
		cur, err := b.rows.Get(ctx, person)
		switch {
		case errors.Is(err, store.ErrNotFound):
			// A revoke sends the token it moved (Q87); nothing rotated here.
			b.cache.drop(person)
			return Issued{}, false, ErrSignInAgain
		case err != nil:
			return Issued{}, false, fmt.Errorf("agenttoken: read the stored token: %w", err)
		case cur.Gen != row.Gen:
			// Revoked and signed in again while this ran (Q61).
			return again()
		}
	}

	if len(m.Audience) != 1 || m.Audience[0] != svc.Audience {
		slog.Error("agent_token.audience_mismatch", "service", svc.Name)
		return Issued{}, false, ErrUnavailable
	}
	iss := Issued{Token: m.Token, Expires: m.Expires}
	if !conflict {
		b.cache.put(person, svc.Name, row.Gen, iss, b.now())
	}
	return iss, false, nil
}

// lease takes the row's refresh lease (Q89). When another holds it, it
// re-reads every LeaseRecheck for up to LeaseWait: changed is true when the
// row has another rev or is gone, and the wait ending is ErrUnavailable.
// The database judges the lease by its own clock (Q105). leased is when the
// Lease call that took it started, on this replica's monotonic clock: the
// lease lasts at least leaseFor from then.
func (b *Broker) lease(ctx context.Context, row store.OfflineToken) (changed bool, leased time.Time, err error) {
	leased = time.Now()
	ok, err := b.takeLease(ctx, row.Person, row.Rev, b.leaseFor)
	if err != nil {
		return false, leased, fmt.Errorf("agenttoken: take the refresh lease: %w", err)
	}
	if ok {
		return false, leased, nil
	}
	tick := time.NewTicker(LeaseRecheck)
	defer tick.Stop()
	wait := time.NewTimer(LeaseWait)
	defer wait.Stop()
	for {
		select {
		case <-ctx.Done():
			return false, leased, ctx.Err()
		case <-wait.C:
			return false, leased, ErrUnavailable
		case <-tick.C:
		}
		cur, err := b.rows.Get(ctx, row.Person)
		if errors.Is(err, store.ErrNotFound) || err == nil && cur.Rev != row.Rev {
			return true, leased, nil
		}
		if err != nil {
			return false, leased, fmt.Errorf("agenttoken: read the stored token: %w", err)
		}
		leased = time.Now()
		ok, err := b.takeLease(ctx, row.Person, row.Rev, b.leaseFor)
		if err != nil {
			return false, leased, fmt.Errorf("agenttoken: take the refresh lease: %w", err)
		}
		if ok {
			return false, leased, nil
		}
	}
}

// refused handles the provider refusing the stored token (invalid_grant):
// it reads the row once more and deletes it only when it is the one that
// was refused. Another rev mints once more with the new token; no row is a
// revoke that moved it (Q87, Q95).
func (b *Broker) refused(ctx context.Context, person string, row store.OfflineToken, again func() (Issued, bool, error)) (Issued, bool, error) {
	cur, _, err := b.read(ctx, person)
	if err != nil {
		return Issued{}, false, err
	}
	if cur.Rev != row.Rev {
		return again()
	}
	if _, err := b.rows.DeleteRev(ctx, person, row.Rev); err != nil {
		return Issued{}, false, fmt.Errorf("agenttoken: delete a refused token: %w", err)
	}
	b.cache.drop(person)
	return Issued{}, false, ErrSignInAgain
}

// mintFailure is agent_token.mint_failed's reason for a Mint error (Q51).
func mintFailure(err error) string {
	switch {
	case errors.Is(err, authprovider.ErrExchangeRefused):
		return "exchange_refused"
	case errors.Is(err, authprovider.ErrUnverifiable):
		return "unverifiable"
	}
	return "unavailable"
}

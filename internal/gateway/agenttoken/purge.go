package agenttoken

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/tink-crypto/tink-go/v2/tink"

	"github.com/nebari-dev/javo/internal/ext/authprovider"
	"github.com/nebari-dev/javo/internal/store"
)

// PurgeOptions is how Purge waits for a minter that is not ready (Q68; the
// values are Q72's).
type PurgeOptions struct {
	Wait  time.Duration // from the start of Purge; zero means 2 minutes
	Every time.Duration // between two asks; zero means 5 seconds
}

func (o PurgeOptions) withDefaults() PurgeOptions {
	if o.Wait == 0 {
		o.Wait = 2 * time.Minute
	}
	if o.Every == 0 {
		o.Every = 5 * time.Second
	}
	return o
}

// Purge is for a start with the switch off (Q41): it ends at the provider
// and deletes every live row and then every waiting revocation (Q96). Per
// row: a value that does not open, or a nil key or minter, is deleted
// without a call; otherwise the token is sent to RevokeOffline before the
// row is deleted (Q68). While the answer is authprovider.ErrUnavailable (a
// refusal among them, Q102) it asks again every o.Every until o.Wait has
// passed since Purge began, one wait for the whole run, after which each
// remaining row is asked once (Q72); a row still unanswered then is kept,
// with no audit row, for the next start. No revocation endpoint is a final
// answer: the row is deleted (Q73). A live row is deleted with
// OfflineTokens.DeleteGen and the gen List read, as system:gateway, one
// agent_access.revoke audit row when it went (Q44): a row that a replica
// still running with the switch on stored after the read has a new gen and
// is kept for the next start (owner 2026-12-02). A waiting row is deleted
// with DeleteRevoking and no audit row (Q94). Blocks are left (Q60).
//
// When at least one row was read it logs one slog.Info agent_token.purged
// with rows (live and waiting read), revoked (a 2xx), not_revoked (no
// revocation endpoint) and kept; a row deleted without a call is counted in
// rows only, and a row whose delete removed nothing (DeleteGen or
// DeleteRevoking answered false) is counted kept. A table that could not be read, or a delete that failed, is one
// slog.Warn agent_token.purge_failed with reason list_failed or
// delete_failed, and an error. A context that ends stops the run with its
// error; the rows not done, and a row whose delete failed, are kept and
// counted kept. When it returns nil, every row it read is gone except
// those kept.
func Purge(ctx context.Context, rows *store.OfflineTokens, key tink.AEAD, minter authprovider.OfflineMinter, o PurgeOptions) error {
	o = o.withDefaults()
	p := purger{minter: minter, every: o.Every, deadline: time.Now().Add(o.Wait)}
	if key != nil {
		p.vault = &vault{key: key}
	}
	defer p.log()

	live, err := rows.List(ctx)
	if err != nil {
		return p.failed("list_failed", fmt.Errorf("agenttoken: list the stored tokens: %w", err))
	}
	p.rows += len(live)
	for i, r := range live {
		err := p.do(ctx, r.Person, r.Sealed, func() (bool, error) { return rows.DeleteGen(ctx, gateway, r.Person, r.Gen) })
		if err != nil {
			p.kept += len(live) - i - 1
			return err
		}
	}

	waiting, err := rows.Revoking(ctx)
	if err != nil {
		return p.failed("list_failed", fmt.Errorf("agenttoken: list the waiting revocations: %w", err))
	}
	p.rows += len(waiting)
	for i, w := range waiting {
		err := p.do(ctx, w.Person, w.Sealed, func() (bool, error) { return rows.DeleteRevoking(ctx, w.Person, w.ID) })
		if err != nil {
			p.kept += len(waiting) - i - 1
			return err
		}
	}
	return nil
}

// purger is one Purge run: its wait and its counts.
type purger struct {
	vault    *vault // nil: no key, nothing opens
	minter   authprovider.OfflineMinter
	every    time.Duration
	deadline time.Time

	// The counts of agent_token.purged; rows is set by Purge.
	rows, revoked, notRevoked, kept int
}

// do handles one row: open, ask, then delete or keep. The row is counted
// kept when the context ends before it is done, when its delete fails
// (that error is returned), or when its delete removed nothing. revoked and not_revoked count only rows that went.
func (p *purger) do(ctx context.Context, person, sealed string, del func() (bool, error)) error {
	if err := ctx.Err(); err != nil {
		p.kept++
		return err
	}
	asked := false
	var a answer
	if offline, ok := p.open(person, sealed); ok && p.minter != nil {
		var err error
		if a, err = p.ask(ctx, offline); err != nil {
			p.kept++
			return err
		}
		if a == answerWaits {
			p.kept++
			return nil
		}
		asked = true
	}
	// A row whose delete failed is still in the table: it is kept (C2).
	gone, err := del()
	if err != nil {
		p.kept++
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return p.failed("delete_failed", fmt.Errorf("agenttoken: delete a stored token: %w", err))
	}
	// A delete that removed nothing (a sign-in replaced the row after the
	// read, or another replica deleted it first) is counted kept, not
	// revoked or not_revoked (controller ruling, fix round 1).
	if !gone {
		p.kept++
		return nil
	}
	switch {
	case asked && a == answerRevoked:
		p.revoked++
	case asked && a == answerNotSent:
		p.notRevoked++
	}
	return nil
}

func (p *purger) open(person, sealed string) (string, bool) {
	if p.vault == nil {
		return "", false
	}
	offline, err := p.vault.open(person, sealed)
	return offline, err == nil
}

// ask sends offline to the minter, and while the answer is
// authprovider.ErrUnavailable asks again every p.every as long as the next
// ask would come before p.deadline (Q72). An error is only the context's.
func (p *purger) ask(ctx context.Context, offline string) (answer, error) {
	for {
		a, _ := revokeOffline(ctx, p.minter, offline)
		if a != answerWaits || time.Until(p.deadline) < p.every {
			return a, nil
		}
		t := time.NewTimer(p.every)
		select {
		case <-ctx.Done():
			t.Stop()
			return answerWaits, ctx.Err()
		case <-t.C:
		}
	}
}

func (p *purger) failed(reason string, err error) error {
	slog.Warn("agent_token.purge_failed", "reason", reason)
	return err
}

// log is agent_token.purged, when at least one row was read.
func (p *purger) log() {
	if p.rows == 0 {
		return
	}
	slog.Info("agent_token.purged", "rows", p.rows, "revoked", p.revoked, "not_revoked", p.notRevoked, "kept", p.kept)
}

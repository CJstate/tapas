package frames

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

const probeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"tapas-start-check","version":"0"}}}`

// Probe posts an MCP initialize to base + "/mcp" without a token. A 401 with a
// WWW-Authenticate Bearer challenge logs frames.ready and returns nil; any
// other answer, or none, logs frames.unreachable with the status or error and
// returns that error. It reads no body, and the log and error carry no token.
func Probe(ctx context.Context, base string, hc *http.Client) error {
	fail := func(err error, attrs ...any) error {
		slog.Warn("frames.unreachable", append([]any{"url", base, "err", err}, attrs...)...)
		return err
	}
	target, err := url.JoinPath(base, "mcp")
	if err != nil {
		return fail(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(probeBody))
	if err != nil {
		return fail(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := hc.Do(req)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized && isBearer(resp.Header.Values("WWW-Authenticate")) {
		slog.Info("frames.ready", "url", base)
		return nil
	}
	return fail(fmt.Errorf("frames answered status %d", resp.StatusCode), "status", resp.StatusCode)
}

func isBearer(challenges []string) bool {
	for _, c := range challenges {
		if f := strings.Fields(c); len(f) > 0 && strings.EqualFold(f[0], "Bearer") {
			return true
		}
	}
	return false
}

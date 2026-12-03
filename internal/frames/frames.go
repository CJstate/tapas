// Package frames holds what the gateway's Frames endpoint and its start probe
// share. It imports no go-sdk: the agent helper and the server command import
// it, and a local build must not link the MCP SDK.
package frames

import "context"

// Route is the gateway's mount for the Frames MCP endpoint.
const Route = "/frames/mcp"

// Tools are the Frames tools forwarded.
var Tools = []string{"list_frames", "get_frame"}

// Refused are Frames tools that are hidden and answered with the approval
// text, never forwarded.
var Refused = []string{"create_frame", "update_frame"}

// TokenSource gives the Frames token of the person a request acts for.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// Refusal is an error whose Message (a reasons text) the agent may read.
type Refusal struct{ Message string }

func (r *Refusal) Error() string { return r.Message }

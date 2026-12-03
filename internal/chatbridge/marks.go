package chatbridge

import (
	"encoding/json"
	"strings"
)

// TapasServer is the name pi-setup.mjs gives Tapas's MCP endpoint in pi's
// mcp.json. Only its results are read for marks: another server could claim
// a plan of Tapas's.
const TapasServer = "tapas"

// tapasToolPrefix starts the name pi gives a tool of that server.
const tapasToolPrefix = "mcp__" + TapasServer + "__"

// Kinds of a Tapas tool call the browser shows apart from a plain result.
const (
	// MarkApproval is a change held for the person's approval: its plan.
	MarkApproval = "approval"
	// MarkDenied is a call the platform's policy refused.
	MarkDenied = "denied"
)

// toolMetadata is what the browser is told about a tool call besides its
// result, as the part's toolMetadata: {"tapas": {"kind": ..., ...}} for a
// Tapas tool's plan waiting for approval ({planId, approveUrl}) or a call
// the policy denied ({message}). Nil for every other call.
//
// The mark is the MCP result's structured content, which pi keeps in two
// places: while the tool runs, in the result's structuredContent (pi's MCP
// adapter puts the server's whole result there); once saved, only in the
// details, where chat-results.mjs copies it. details is read first.
func toolMetadata(toolName string, isError bool, details, structured json.RawMessage) map[string]any {
	var d struct {
		Server            string          `json:"server"`
		StructuredContent json.RawMessage `json:"structuredContent"`
	}
	_ = json.Unmarshal(details, &d)
	if d.Server != TapasServer && (d.Server != "" || !strings.HasPrefix(toolName, tapasToolPrefix)) {
		return nil
	}
	raw := d.StructuredContent
	if len(raw) == 0 {
		var r struct {
			StructuredContent json.RawMessage `json:"structuredContent"`
		}
		_ = json.Unmarshal(structured, &r)
		raw = r.StructuredContent
	}
	var m struct {
		State      string `json:"state"`
		PlanID     string `json:"planId"`
		ApproveURL string `json:"approveUrl"`
		Outcome    string `json:"outcome"`
		Message    string `json:"message"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	switch {
	case !isError && m.State == "awaiting_approval" && m.PlanID != "":
		mark := map[string]any{"kind": MarkApproval, "planId": m.PlanID}
		if m.ApproveURL != "" {
			mark["approveUrl"] = m.ApproveURL
		}
		return map[string]any{"tapas": mark}
	// broker.DeniedOutcome, not imported: the bridge runs in the chat app.
	case isError && m.Outcome == "denied_policy" && m.Message != "":
		return map[string]any{"tapas": map[string]any{"kind": MarkDenied, "message": m.Message}}
	}
	return nil
}

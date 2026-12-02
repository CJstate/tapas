package chat

import (
	"context"
	"errors"
	"net/http"

	"github.com/nebari-dev/javo/internal/chatbridge"
	"github.com/nebari-dev/javo/internal/controller/workspace"
	"github.com/nebari-dev/javo/internal/gateway/problem"
	"github.com/nebari-dev/javo/internal/model"
	"github.com/nebari-dev/javo/internal/reasons"
)

// A conversation opened in a pi terminal app is held by that app: pi in
// the terminal opens the chat's session file (pod/files/agents/pi-start.sh),
// and two pi must never write one file. Whoever has the app running holds
// it, so the gateway decides from the app's record and, while the app is
// stopping, from whether its workload is still there (terminalOf). The
// bridge keeps a latch besides (chatbridge.RouteHold): set when the app
// starts, it refuses a message sent in the moment before the app's record
// says it runs. The gateway lifts it once no app holds the conversation,
// the first time chat finds it still set (callFree).

// errHeld is the bridge's answer for a conversation it holds (CodeHeld).
var errHeld = errors.New("chat bridge holds the conversation")

// heldProblem refuses a message to a conversation term holds.
func heldProblem(term *ChatTerminal) *problem.Details {
	p := problem.New(http.StatusConflict, reasons.Msg(reasons.MsgChatHeld, term.DisplayName))
	p.Reason = string(reasons.MsgChatHeld)
	return p
}

// terminalOf is owner's pi terminal app that continues conversation id,
// the one that holds it first; nil when there is none.
func (a *API) terminalOf(ctx context.Context, owner, id string) (*ChatTerminal, error) {
	owned, err := a.DB.Apps().List(ctx, owner, false)
	if err != nil {
		return nil, problem.Internal("listing apps", err)
	}
	var found *ChatTerminal
	for i := range owned {
		app := &owned[i]
		if app.Owner != owner || app.AgentConversation != id {
			continue
		}
		holds, err := a.holds(ctx, app)
		if err != nil {
			return nil, err
		}
		if found == nil || (holds && !found.Holds) {
			found = &ChatTerminal{Name: app.Name, DisplayName: app.DisplayName, Phase: phaseOf(app, holds), Holds: holds}
		}
	}
	return found, nil
}

// holds reports whether app may have pi running on its conversation: its
// record says so (model.App.Holds), or it says stopped while the workload
// is still there, as a Pod being deleted is.
func (a *API) holds(ctx context.Context, app *model.App) (bool, error) {
	if app.Holds(app.AgentConversation) {
		return true, nil
	}
	if a.Observe == nil {
		return false, nil
	}
	st, err := a.Observe(ctx, workspace.RefOf(app))
	if err != nil {
		// Not known to be gone: still held.
		a.Log.Warn("terminal app state", "app", app.ID, "error", err)
		return true, nil
	}
	return st != nil, nil
}

// phaseOf is the phase shown for a terminal app: Stopping while it is
// stopped but still holds the conversation.
func phaseOf(app *model.App, holds bool) string {
	switch {
	case app.Paused && holds:
		return "Stopping"
	case app.Paused:
		return "Stopped"
	case app.Status.Phase == "":
		return "Pending"
	}
	return app.Status.Phase
}

// callFree is call for a request about conversation id. When the bridge
// still holds it, which it does after the terminal app that held it has
// stopped, the hold is lifted and the request sent again, once: the caller
// has checked that no app holds it.
func (a *API) callFree(ctx context.Context, t target, method, path string, body any, id string) (*http.Response, error) {
	resp, err := a.call(ctx, t, method, path, body)
	if !errors.Is(err, errHeld) {
		return resp, err
	}
	free, err := a.call(ctx, t, http.MethodDelete, "/v1/conversations/"+id+"/hold", nil)
	if err != nil {
		return nil, err
	}
	free.Body.Close()
	resp, err = a.call(ctx, t, method, path, body)
	if errors.Is(err, errHeld) {
		return nil, chatProblem(http.StatusConflict, reasons.MsgChatBusy)
	}
	return resp, err
}

// Hold takes the conversation app continues from its owner's chat before
// app starts (apps.ConversationHold): the chat's pi for it is stopped and
// none starts until the gateway lifts the hold. With no chat app running
// there is no pi of chat's to stop, and the app's record keeps chat off
// the conversation once it runs. Refused while a chat reply streams.
func (a *API) Hold(ctx context.Context, app *model.App) error {
	if a.Off || a.Addr == nil || app.AgentConversation == "" {
		return nil
	}
	found, tpl, err := a.findAppOf(ctx, app.Owner)
	if err != nil {
		return err
	}
	if found == nil || found.Status.Phase != "Running" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	t, err := a.targetOf(ctx, found, tpl)
	if err != nil {
		return err
	}
	resp, err := a.call(ctx, t, http.MethodPost, "/v1/conversations/"+app.AgentConversation+"/hold", nil)
	var se interface{ GetStatus() int }
	switch {
	case errors.As(err, &se) && se.GetStatus() == http.StatusNotFound:
		// Chat has not saved it: pi in the terminal starts a new session.
		return nil
	case err != nil:
		return err
	}
	resp.Body.Close()
	return nil
}

// terminal opens the conversation in the caller's pi terminal app.
func (a *API) terminal(ctx context.Context, in *idInput) (*terminalOutput, error) {
	if a.Terminals == nil {
		return nil, problem.Unavailable()
	}
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	t, err := a.chatApp(ctx)
	if err != nil {
		return nil, err
	}
	// The conversation must be one chat saved; its title names the app.
	resp, err := a.call(ctx, t, http.MethodGet, "/v1/conversations", nil)
	if err != nil {
		return nil, err
	}
	var list chatbridge.ConversationList
	if err := decode(resp, &list); err != nil {
		return nil, err
	}
	title, saved := "", false
	for _, c := range list.Items {
		if c.ID == in.ID {
			title, saved = c.Title, true
		}
	}
	if !saved {
		return nil, chatProblem(http.StatusNotFound, reasons.MsgChatNotFound)
	}
	ws, err := a.Terminals.OpenConversation(ctx, in.ID, title, t.app.File)
	if err != nil {
		return nil, err
	}
	return &terminalOutput{Body: *ws}, nil
}

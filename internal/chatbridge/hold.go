package chatbridge

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
)

// hold hands conversation id to a pi terminal app: no pi is started for it
// until unhold, and the bridge's own is stopped and waited for. A reply
// streaming, or any request using pi, refuses it: the terminal app is not
// started then. Holding a conversation already held is not an error.
func (b *Bridge) hold(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, saved := sessionFile(b.cfg.Sessions, id); !saved {
		writeError(w, http.StatusNotFound, CodeNotFound, "There is no such conversation.")
		return
	}
	b.mu.Lock()
	if c, ok := b.convs[id]; ok {
		if c.refs > 0 || c.run != nil {
			b.mu.Unlock()
			writeError(w, http.StatusConflict, CodeBusy, "A reply is still streaming. Wait for it to finish, or stop it.")
			return
		}
		b.stopLocked(id)
	}
	b.held[id] = true
	gone := b.closing[id]
	b.mu.Unlock()
	if gone != nil {
		select {
		case <-gone:
		case <-r.Context().Done():
			// Still held: the gateway tries again, or releases it.
			writeError(w, http.StatusServiceUnavailable, CodePiFailed, "Pi did not stop in time.")
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// unhold lets the bridge start pi for conversation id again. The gateway
// calls it once the terminal app that held it has stopped.
func (b *Bridge) unhold(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	delete(b.held, r.PathValue("id"))
	b.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// saved answers a conversation read from its session file, without pi:
// what chat shows while a terminal app holds it. It is the branch pi
// would continue, from the file's last entry back to its first.
func (b *Bridge) saved(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	path, ok := sessionFile(b.cfg.Sessions, id)
	if !ok {
		writeError(w, http.StatusNotFound, CodeNotFound, "There is no such conversation.")
		return
	}
	msgs, err := savedMessages(path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, CodePiFailed, "The conversation could not be read.")
		return
	}
	writeJSON(w, http.StatusOK, History{ID: id, Messages: Messages(msgs)})
}

// savedMessages reads the messages of a session file's current branch, as
// pi does on opening it (pi 1.4.0, SessionManager._buildIndex): every entry
// but the header has an id and its parent's, the last entry is where the
// conversation is, and the branch is the chain of parents back from it.
// Lines that are not JSON are skipped, as pi skips them.
func savedMessages(path string) ([]json.RawMessage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	type entry struct {
		Type     string          `json:"type"`
		ID       string          `json:"id"`
		ParentID *string         `json:"parentId"`
		Message  json.RawMessage `json:"message"`
	}
	byID := map[string]entry{}
	leaf := ""
	rd := bufio.NewReaderSize(f, 64<<10)
	for {
		line, err := readLine(rd)
		if err != nil {
			break
		}
		var e entry
		if json.Unmarshal(line, &e) != nil || e.Type == "session" || e.ID == "" {
			continue
		}
		byID[e.ID] = e
		leaf = e.ID
	}
	var branch []json.RawMessage
	seen := map[string]bool{}
	for id := leaf; id != "" && !seen[id]; {
		seen[id] = true
		e, ok := byID[id]
		if !ok {
			break
		}
		if e.Type == "message" && len(e.Message) > 0 {
			branch = append(branch, e.Message)
		}
		id = ""
		if e.ParentID != nil {
			id = *e.ParentID
		}
	}
	for i, j := 0, len(branch)-1; i < j; i, j = i+1, j-1 {
		branch[i], branch[j] = branch[j], branch[i]
	}
	return branch, nil
}

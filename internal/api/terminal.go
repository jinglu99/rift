package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"rift/internal/protocol"
	"rift/internal/tasks"
	"rift/internal/terminal"
)

const terminalOwnerMsg = "只有设备主人能使用终端"

// statusReplaced tells the client another window took the terminal over, so it must not reconnect by itself.
const statusReplaced websocket.StatusCode = 4000

// mountTerminal serves the owner's terminal (decision 0058); it is running arbitrary commands, so owner only.
func (s Services) mountTerminal(mux *http.ServeMux) {
	if s.Terminals == nil {
		return
	}
	mux.Handle("GET /v1/tasks/{id}/terminal", ownerGuard(terminalOwnerMsg, s.fromElsewhere(s.terminal)))
	mux.Handle("POST /v1/tasks/{id}/terminal/close", ownerGuard(terminalOwnerMsg, s.fromElsewhere(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if _, err := s.Tasks.Task(r.Context(), id); err != nil {
			reply(w, 0, nil, err)
			return
		}
		s.Terminals.CloseTask(id)
		w.WriteHeader(http.StatusNoContent)
	})))
}

const remoteTerminalOff = "这台设备不允许从其他设备打开终端"

// fromElsewhere refuses a terminal opened through the remote listener once the owner turned that off here (decision
// 0111); on the device's own socket nothing is checked.
func (s Services) fromElsewhere(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Remote && s.DeviceSettings != nil && !s.DeviceSettings.RemoteTerminal() {
			writeError(w, http.StatusForbidden, remoteTerminalOff)
			return
		}
		h(w, r)
	}
}

func (s Services) terminal(w http.ResponseWriter, r *http.Request) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		writeError(w, http.StatusUpgradeRequired, "终端要用 WebSocket 连接")
		return
	}
	id := r.PathValue("id")
	dir, err := s.Tasks.TerminalDir(r.Context(), id)
	if errors.Is(err, tasks.ErrProjectGone) || errors.Is(err, tasks.ErrChatFolderGone) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		reply(w, 0, nil, err)
		return
	}
	q := r.URL.Query()
	since, _ := strconv.ParseInt(q.Get("since"), 10, 64)
	a, hello, replay, err := s.Terminals.Attach(id, dir, dim(q.Get("cols")), dim(q.Get("rows")), q.Get("session"), max(since, 0))
	switch {
	case errors.Is(err, terminal.ErrTooMany):
		writeError(w, http.StatusTooManyRequests, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer a.Detach()
	s.pumpTerminal(w, r, a, hello, replay)
}

// pumpTerminal carries one attachment over a WebSocket until either side ends it.
func (s Services) pumpTerminal(w http.ResponseWriter, r *http.Request, a *terminal.Attachment, hello terminal.Hello, replay []byte) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	c.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	if writeControl(ctx, c, protocol.TerminalMessage{Type: protocol.TerminalHello, SessionID: hello.SessionID,
		Offset: hello.Offset, Restarted: hello.Restarted, Truncated: hello.Truncated}) != nil {
		return
	}
	for len(replay) > 0 {
		n := min(len(replay), 32<<10)
		if c.Write(ctx, websocket.MessageBinary, replay[:n]) != nil {
			return
		}
		replay = replay[n:]
	}
	go readTerminal(ctx, cancel, c, a)

	ping := s.TerminalPing
	if ping == 0 {
		ping = 25 * time.Second
	}
	tick := time.NewTicker(ping)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			c.Close(websocket.StatusGoingAway, "")
			return
		case b := <-a.Out():
			if c.Write(ctx, websocket.MessageBinary, b) != nil {
				return
			}
		case <-tick.C:
			// Two missed pongs drop the connection; the relay also cuts streams silent for 10 minutes (decision 0050).
			go func() {
				pctx, pcancel := context.WithTimeout(ctx, 2*ping)
				defer pcancel()
				if c.Ping(pctx) != nil {
					cancel()
				}
			}()
		case <-a.Done():
			for len(a.Out()) > 0 {
				if c.Write(ctx, websocket.MessageBinary, <-a.Out()) != nil {
					return
				}
			}
			replaced, exited, code := a.Ended()
			switch {
			case exited:
				_ = writeControl(ctx, c, protocol.TerminalMessage{Type: protocol.TerminalExit, Code: code})
				c.Close(websocket.StatusNormalClosure, "")
			case replaced:
				c.Close(statusReplaced, "终端在别处打开了")
			default:
				c.Close(websocket.StatusTryAgainLater, "")
			}
			return
		}
	}
}

func readTerminal(ctx context.Context, cancel context.CancelFunc, c *websocket.Conn, a *terminal.Attachment) {
	defer cancel()
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		if typ == websocket.MessageBinary {
			if a.Write(data) != nil {
				return
			}
			continue
		}
		var m protocol.TerminalMessage
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m.Type {
		case protocol.TerminalResize:
			if m.Cols > 0 && m.Rows > 0 && m.Cols <= 1000 && m.Rows <= 1000 {
				_ = a.Resize(uint16(m.Cols), uint16(m.Rows))
			}
		case protocol.TerminalClose:
			a.Close()
		}
	}
}

func writeControl(ctx context.Context, c *websocket.Conn, m protocol.TerminalMessage) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return c.Write(ctx, websocket.MessageText, b)
}

// dim reads a terminal dimension; anything outside 1–1000 means "use the default".
func dim(v string) uint16 {
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 1000 {
		return 0
	}
	return uint16(n)
}

// closeTerminals ends the terminals of archived and deleted tasks (decision 0058).
func (s Services) closeTerminals(ids ...string) {
	if s.Terminals == nil {
		return
	}
	for _, id := range ids {
		s.Terminals.CloseTask(id)
	}
}

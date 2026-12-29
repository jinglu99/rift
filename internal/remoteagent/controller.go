package remoteagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"rift/internal/agent"
	"rift/internal/auth"
	"rift/internal/policy"
	"rift/internal/protocol"
)

// RemoteOptions configures one execution-device (A-side) remote Agent controller session.
type RemoteOptions struct {
	Client   *http.Client
	DeviceID string
	Agent    protocol.AgentKind
	Spec     agent.SessionSpec
	// Endpoint overrides the default https://<DeviceID>:<Port>/v1/remote-agent URL (used in unit tests).
	Endpoint string
	PollWait time.Duration
	// GoneAfter is how long the agent device may be out of reach before the task gives it up; default 2 minutes, since a
	// connection that broke unnoticed is back within one (decision 0244).
	GoneAfter  time.Duration
	Delegation *Delegation
}

type localApproval struct {
	ch chan approvalDecision
}

type approvalDecision struct {
	decision protocol.Decision
	message  string
}

// Controller implements agent.Session (plus ModelController & PlanController) on execution device A,
// driving a hosted CLI on device B over peerlink while executing all tools locally through Executor.
type Controller struct {
	client    *http.Client
	endpoint  string
	runID     string
	pollWait  time.Duration
	goneAfter time.Duration
	exec      *Executor
	// delegation, when set, authorizes every request as the task's creator rather than this device's owner.
	delegation *Delegation

	ctx    context.Context
	cancel context.CancelFunc
	events chan protocol.Event
	done   chan struct{}

	mu         sync.Mutex
	closed     bool
	localPerms map[string]*localApproval
	// seenMCP caches completed reverse MCP responses by RequestID so reconnects never double-execute a tool.
	seenMCP     map[string]MCPHTTPResponse
	inFlightMCP map[string]bool
	wg          sync.WaitGroup
}

// StartRemote opens a hosted run on agent device B and returns an agent.Session for tasks.Manager.
func StartRemote(ctx context.Context, opt RemoteOptions) (agent.Session, error) {
	if opt.Client == nil {
		return nil, errors.New("缺少跨机连接客户端")
	}
	if opt.DeviceID == "" && opt.Endpoint == "" {
		return nil, errors.New("缺少 Agent 设备 ID")
	}
	endpoint := endpointOf(opt.DeviceID, opt.Endpoint)
	pollWait := opt.PollWait
	if pollWait <= 0 {
		pollWait = 15 * time.Second
	}
	goneAfter := opt.GoneAfter
	if goneAfter <= 0 {
		goneAfter = 2 * time.Minute
	}
	runID := "run_" + randHex(10)
	projectFiles := collectProjectFiles(opt.Spec.Workdir)

	sctx, cancel := context.WithCancel(context.Background())
	c := &Controller{
		client:      opt.Client,
		endpoint:    endpoint,
		runID:       runID,
		pollWait:    pollWait,
		goneAfter:   goneAfter,
		delegation:  opt.Delegation,
		ctx:         sctx,
		cancel:      cancel,
		events:      make(chan protocol.Event, 256),
		done:        make(chan struct{}),
		localPerms:  map[string]*localApproval{},
		seenMCP:     map[string]MCPHTTPResponse{},
		inFlightMCP: map[string]bool{},
	}
	c.exec = &Executor{Workdir: opt.Spec.Workdir, Approve: c.approveLocal, Began: opt.Spec.Began, Guard: opt.Spec.Guard}

	resp, err := c.rpc(ctx, Request{
		Op:           OpOpen,
		RunID:        runID,
		Agent:        opt.Agent,
		SessionID:    opt.Spec.SessionID,
		Resume:       opt.Spec.Resume,
		Model:        opt.Spec.Model,
		Effort:       opt.Spec.Effort,
		Plan:         opt.Spec.Plan,
		ProjectFiles: projectFiles,
	})
	if err != nil {
		cancel()
		return nil, fmt.Errorf("启动远端 Agent 失败：%w", err)
	}
	if !resp.OK {
		cancel()
		msg := resp.Error
		if msg == "" {
			msg = "远端设备拒绝启动 Agent"
		}
		return nil, errors.New(msg)
	}

	go c.pollLoop()
	return c, nil
}

func endpointOf(deviceID, override string) string {
	if override != "" {
		return override
	}
	return fmt.Sprintf("https://%s:%d/v1/remote-agent", deviceID, protocol.Port)
}

func collectProjectFiles(workdir string) map[string]string {
	if workdir == "" {
		return nil
	}
	out := map[string]string{}
	for _, rel := range []string{"CLAUDE.md", "AGENTS.md", ".claude/CLAUDE.md", ".claude/AGENTS.md"} {
		p := filepath.Join(workdir, filepath.FromSlash(rel))
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxProjectFileBytes {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		out[rel] = string(b)
	}
	return out
}

func (c *Controller) Events() <-chan protocol.Event { return c.events }
func (c *Controller) Done() <-chan struct{}         { return c.done }

func (c *Controller) rpc(ctx context.Context, req Request) (Response, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return Response{}, err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	if c.delegation != nil {
		tok, err := c.delegation.Token(ctx)
		if err != nil {
			return Response{}, &statusError{code: http.StatusForbidden, msg: err.Error()}
		}
		hreq.Header.Set(auth.DelegationHeader, tok)
	}
	resp, err := c.client.Do(hreq)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var out Response
	if err := json.Unmarshal(raw, &out); err != nil {
		if resp.StatusCode != http.StatusOK {
			return Response{}, fmt.Errorf("远端 Agent 返回 %d", resp.StatusCode)
		}
		return Response{}, fmt.Errorf("解析远端 Agent 响应失败：%w", err)
	}
	if resp.StatusCode != http.StatusOK {
		msg := out.Error
		if msg == "" {
			msg = fmt.Sprintf("远端 Agent 返回 %d", resp.StatusCode)
		}
		return out, &statusError{code: resp.StatusCode, msg: msg}
	}
	return out, nil
}

// statusError is a definite answer from the agent device, as opposed to a broken connection.
type statusError struct {
	code int
	msg  string
}

func (e *statusError) Error() string { return e.msg }

// final reports whether retrying cannot help: the run is gone or the caller is not allowed.
func final(err error) bool {
	var se *statusError
	return errors.As(err, &se) && (se.code == http.StatusNotFound || se.code == http.StatusForbidden || se.code == http.StatusBadRequest)
}

func (c *Controller) call(ctx context.Context, req Request) error {
	_, err := c.ask(ctx, req)
	return err
}

func (c *Controller) ask(ctx context.Context, req Request) (Response, error) {
	var none Response
	req.Op = OpCall
	req.RunID = c.runID
	req.CallID = "call_" + randHex(8)
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := c.rpc(ctx, req)
		if err == nil {
			if resp.OK {
				return resp, nil
			}
			if resp.Refused {
				return none, &agent.RefusedError{Msg: resp.Error}
			}
			if resp.Error != "" {
				return none, errors.New(resp.Error)
			}
			return none, errors.New("远端 Agent 执行控制命令失败")
		}
		lastErr = err
		if ctx.Err() != nil {
			return none, ctx.Err()
		}
		if final(err) {
			return none, err
		}
		time.Sleep(150 * time.Millisecond)
	}
	return none, lastErr
}

// Send lists attachments by path: they stay on this device, and the agent's file tools read them here.
func (c *Controller) Send(ctx context.Context, in agent.UserInput) error {
	return c.call(ctx, Request{Method: MethodSend, Text: agent.TextWithFiles(in)})
}

func (c *Controller) Interrupt(ctx context.Context) error {
	return c.call(ctx, Request{Method: MethodInterrupt})
}

// Title has the agent device name the conversation; one from before titles refuses. It ends with the session.
func (c *Controller) Title(ctx context.Context, content string) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(c.ctx, cancel)()
	resp, err := c.ask(ctx, Request{Method: MethodTitle, Text: content})
	switch {
	case c.ctx.Err() != nil:
		return "", agent.ErrClosed
	case err != nil:
		return "", err
	case resp.Text == "":
		return "", agent.ErrNoAnswer
	}
	return resp.Text, nil
}

func (c *Controller) SetModel(ctx context.Context, model string) error {
	return c.call(ctx, Request{Method: MethodSetModel, Model: model})
}

func (c *Controller) SetEffort(ctx context.Context, effort protocol.Effort) error {
	return c.call(ctx, Request{Method: MethodSetEffort, Effort: effort})
}

func (c *Controller) SetPlanMode(ctx context.Context, on bool) error {
	return c.call(ctx, Request{Method: MethodSetPlanMode, Plan: on})
}

// Respond settles either a local rift_exec tool approval or a remote interactive prompt (AskUserQuestion / ExitPlanMode).
func (c *Controller) Respond(ctx context.Context, requestID string, d protocol.Decision, message string, updatedInput map[string]any) error {
	c.mu.Lock()
	local, ok := c.localPerms[requestID]
	if ok {
		delete(c.localPerms, requestID)
	}
	c.mu.Unlock()
	if ok {
		select {
		case local.ch <- approvalDecision{decision: d, message: message}:
		default:
		}
		return nil
	}
	return c.call(ctx, Request{
		Method:       MethodRespondPermission,
		RequestID:    requestID,
		Decision:     d,
		Message:      message,
		UpdatedInput: updatedInput,
	})
}

func (c *Controller) approveLocal(ctx context.Context, tool string, input map[string]any) (protocol.Decision, string) {
	reqID := "rexe_" + randHex(8)
	ap := &localApproval{ch: make(chan approvalDecision, 1)}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return protocol.DecisionDeny, "会话已关闭"
	}
	c.localPerms[reqID] = ap
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.localPerms, reqID)
		c.mu.Unlock()
	}()

	ev := protocol.Event{
		Type:      protocol.EventPermissionRequest,
		RequestID: reqID,
		Tool:      tool,
		Input:     input,
	}
	if tool == "Bash" {
		if cmd, _ := input["command"].(string); cmd != "" {
			ev.SuggestedPrefix = policy.SuggestPrefix(cmd)
		}
	}
	select {
	case c.events <- ev:
	case <-c.ctx.Done():
		return protocol.DecisionDeny, "会话已关闭"
	case <-ctx.Done():
		return protocol.DecisionDeny, "操作已取消"
	}

	select {
	case res := <-ap.ch:
		return res.decision, res.message
	case <-c.ctx.Done():
		return protocol.DecisionDeny, "会话已关闭"
	case <-ctx.Done():
		return protocol.DecisionDeny, "操作已取消"
	}
}

func (c *Controller) handleMCPRequest(req MCPHTTPRequest) {
	c.mu.Lock()
	if cached, ok := c.seenMCP[req.RequestID]; ok {
		c.mu.Unlock()
		c.sendMCPReply(req.RequestID, cached)
		return
	}
	if c.inFlightMCP[req.RequestID] {
		c.mu.Unlock()
		return
	}
	c.inFlightMCP[req.RequestID] = true
	c.mu.Unlock()

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		resp := c.exec.HandleHTTP(c.ctx, req.Body)
		c.mu.Lock()
		delete(c.inFlightMCP, req.RequestID)
		c.seenMCP[req.RequestID] = resp
		c.mu.Unlock()
		c.sendMCPReply(req.RequestID, resp)
	}()
}

func (c *Controller) sendMCPReply(requestID string, resp MCPHTTPResponse) {
	began := time.Now()
	for attempt := 0; attempt < 5 || time.Since(began) < c.goneAfter; attempt++ {
		if c.ctx.Err() != nil {
			return
		}
		rctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
		_, err := c.rpc(rctx, Request{
			Op:          OpReply,
			RunID:       c.runID,
			RequestID:   requestID,
			Status:      resp.Status,
			ContentType: resp.ContentType,
			Body:        resp.Body,
		})
		cancel()
		if err == nil || final(err) {
			return
		}
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(min(time.Duration(attempt+1)*300*time.Millisecond, 5*time.Second)):
		}
	}
}

func (c *Controller) pollLoop() {
	defer func() {
		c.cancel()
		c.wg.Wait()
		c.mu.Lock()
		expired := make([]string, 0, len(c.localPerms))
		for id, ap := range c.localPerms {
			expired = append(expired, id)
			select {
			case ap.ch <- approvalDecision{decision: protocol.DecisionDeny, message: "会话已结束"}:
			default:
			}
		}
		c.localPerms = map[string]*localApproval{}
		c.mu.Unlock()
		for _, id := range expired {
			c.events <- protocol.Event{Type: protocol.EventPermissionResolved, RequestID: id, Decision: protocol.DecisionDeny, Reason: protocol.ResolvedByExpiry}
		}
		close(c.events)
		close(c.done)
	}()

	var cursor int64
	consecutiveErrs := 0
	reached := time.Now()
	for {
		if c.ctx.Err() != nil {
			return
		}
		pctx, cancel := context.WithTimeout(c.ctx, c.pollWait+10*time.Second)
		resp, err := c.rpc(pctx, Request{
			Op:     OpPoll,
			RunID:  c.runID,
			Cursor: cursor,
			WaitMS: int(c.pollWait / time.Millisecond),
		})
		cancel()
		if err != nil {
			if c.ctx.Err() != nil {
				return
			}
			consecutiveErrs++
			if final(err) {
				c.events <- c.refused(err)
				return
			}
			if consecutiveErrs >= 5 && time.Since(reached) >= c.goneAfter {
				c.events <- protocol.Event{Type: protocol.EventError, Text: "与 Agent 设备的连接已断开：" + err.Error(), Broke: protocol.BrokeLink}
				return
			}
			select {
			case <-c.ctx.Done():
				return
			case <-time.After(min(time.Duration(consecutiveErrs)*400*time.Millisecond, 5*time.Second)):
			}
			continue
		}
		consecutiveErrs = 0
		reached = time.Now()
		if resp.NextCursor > cursor {
			cursor = resp.NextCursor
		}
		for _, entry := range resp.Entries {
			switch entry.Kind {
			case EntryEvent:
				if entry.Event != nil {
					select {
					case c.events <- *entry.Event:
					case <-c.ctx.Done():
						return
					}
				}
			case EntryMCPRequest:
				if entry.MCPReq != nil {
					c.handleMCPRequest(*entry.MCPReq)
				}
			case EntryClosed:
				return
			}
		}
		if resp.Closed {
			return
		}
	}
}

// refused is the last event of a run the agent device turned away; a share already taken back on rift-server ends it as an interrupt.
func (c *Controller) refused(err error) protocol.Event {
	if c.delegation != nil {
		ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
		defer cancel()
		if c.delegation.Revoked(ctx) {
			return protocol.Event{Type: protocol.EventError, Text: revokedReason, Status: protocol.TaskInterrupted}
		}
	}
	return protocol.Event{Type: protocol.EventError, Text: "Agent 设备上的会话已结束：" + err.Error(), Broke: protocol.BrokeLink}
}

func (c *Controller) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		<-c.done
		return nil
	}
	c.closed = true
	c.mu.Unlock()

	cctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	_, _ = c.rpc(cctx, Request{Op: OpClose, RunID: c.runID})
	cancel()

	c.cancel()
	<-c.done
	return nil
}

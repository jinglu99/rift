package remoteagent

import (
	"context"
	"net/http"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// Adapter runs an engine on another device (B) while tools execute here; it is what tasks.Manager sees.
type Adapter struct {
	Client   *http.Client
	DeviceID string
	Engine   protocol.AgentKind
	// Endpoint overrides https://<DeviceID>:<Port>/v1/remote-agent (tests).
	Endpoint string
	PollWait time.Duration
	// Delegation is set when the task's creator is not this device's owner; every request then carries its token.
	Delegation *Delegation
}

func (a *Adapter) Kind() protocol.AgentKind { return a.Engine }

// Detect asks the agent device which engines it can host.
func (a *Adapter) Detect(ctx context.Context) protocol.AgentInfo {
	c := &Controller{client: a.Client, endpoint: endpointOf(a.DeviceID, a.Endpoint), delegation: a.Delegation}
	resp, err := c.rpc(ctx, Request{Op: OpCaps})
	if err == nil {
		for _, in := range resp.Agents {
			if in.Kind == a.Engine {
				return in
			}
		}
	}
	return protocol.AgentInfo{Kind: a.Engine}
}

func (a *Adapter) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	return StartRemote(ctx, RemoteOptions{Client: a.Client, DeviceID: a.DeviceID, Agent: a.Engine, Spec: spec, Endpoint: a.Endpoint, PollWait: a.PollWait,
		Delegation: a.Delegation})
}

func (a *Adapter) Commands(context.Context, string) ([]protocol.SlashCommand, error) {
	return nil, agent.ErrNotImplemented
}

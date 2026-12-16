package remoteagent

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"rift/internal/protocol"
	"rift/internal/token"
)

// revokedReason is what a task hears when the share or delegation it ran under was taken back.
const revokedReason = "这台设备的分享或授权已被收回，远端 Agent 已停止"

// refreshBefore renews a delegation token this long before it expires, so a long poll never carries a dead one.
const refreshBefore = time.Minute

// Delegation is how execution device E acts for User on agent device Agent: rift-server signs short-lived tokens (decision 0072).
type Delegation struct {
	User  string
	Agent string
	// ServerPubkey verifies that a token really names User and Agent before E relies on it.
	ServerPubkey ed25519.PublicKey
	Fetch        func(ctx context.Context, user, agent string) (protocol.DelegationTokenResponse, error)
	// Reach is told how to dial and pin the agent device, which E's own device list may not include.
	Reach func(protocol.AccessibleDevice) error
	Now   func() time.Time

	mu  sync.Mutex
	tok string
	exp time.Time
}

// Token returns a valid delegation token, fetching a new one when the cached one is about to expire.
func (d *Delegation) Token(ctx context.Context) (string, error) {
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tok != "" && now().Add(refreshBefore).Before(d.exp) {
		return d.tok, nil
	}
	resp, err := d.Fetch(ctx, d.User, d.Agent)
	if err != nil {
		return "", fmt.Errorf("无法代发起人使用这台 Agent 设备：%w", err)
	}
	claims, err := token.VerifyDelegation(d.ServerPubkey, resp.Token, now())
	if err != nil || claims.User != d.User || claims.Agent != d.Agent || resp.Agent.DeviceID != d.Agent {
		return "", errors.New("服务端返回的授权和这次任务不符，已拒绝使用")
	}
	if d.Reach != nil {
		if err := d.Reach(resp.Agent); err != nil {
			return "", err
		}
	}
	d.tok, d.exp = resp.Token, time.Unix(claims.Expires, 0)
	return d.tok, nil
}

// Revoked asks rift-server, bypassing the cache, whether the delegation is gone; an unreachable or failing server does not count.
func (d *Delegation) Revoked(ctx context.Context) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.Fetch(ctx, d.User, d.Agent)
	var se interface{ HTTPStatus() int }
	return errors.As(err, &se) && (se.HTTPStatus() == http.StatusForbidden || se.HTTPStatus() == http.StatusNotFound)
}

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"reflect"
	"time"

	"rift/internal/protocol"
	"rift/internal/server/tsapi"
)

// PolicyStore reads and conditionally writes the tailnet policy.
type PolicyStore interface {
	Policy(ctx context.Context) ([]byte, string, error)
	SetPolicy(ctx context.Context, policy []byte, etag string) error
}

var riftTagOwners = map[string]any{
	protocol.TagDevice: []any{"autogroup:admin"},
	protocol.TagClient: []any{"autogroup:admin"},
}

// riftGrant lets Rift clients and devices reach riftd's port on Rift devices (device-discovery.md 3.2).
var riftGrant = map[string]any{
	"src": []any{protocol.TagClient, protocol.TagDevice},
	"dst": []any{protocol.TagDevice},
	"ip":  []any{fmt.Sprintf("tcp:%d", protocol.Port)},
}

// mergePolicy adds Rift's tag owners and grant, leaving every other entry untouched.
func mergePolicy(raw []byte) ([]byte, bool, error) {
	var p map[string]any
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, false, fmt.Errorf("parse tailnet policy: %w", err)
	}
	if p == nil {
		p = map[string]any{}
	}
	changed := false
	owners, _ := p["tagOwners"].(map[string]any)
	if owners == nil {
		owners = map[string]any{}
	}
	for tag, want := range riftTagOwners {
		if !reflect.DeepEqual(owners[tag], want) {
			owners[tag] = want
			changed = true
		}
	}
	p["tagOwners"] = owners
	grants, _ := p["grants"].([]any)
	found := false
	for _, g := range grants {
		if reflect.DeepEqual(g, riftGrant) {
			found = true
			break
		}
	}
	if !found {
		p["grants"] = append(grants, riftGrant)
		changed = true
	}
	if !changed {
		return raw, false, nil
	}
	out, err := json.Marshal(p)
	if err != nil {
		return nil, false, fmt.Errorf("encode tailnet policy: %w", err)
	}
	return out, true, nil
}

// EnsurePolicy writes Rift's entries if they are missing, retrying when someone else edits concurrently.
func EnsurePolicy(ctx context.Context, ps PolicyStore) (bool, error) {
	for attempt := 0; ; attempt++ {
		raw, etag, err := ps.Policy(ctx)
		if err != nil {
			return false, err
		}
		next, changed, err := mergePolicy(raw)
		if err != nil || !changed {
			return false, err
		}
		err = ps.SetPolicy(ctx, next, etag)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, tsapi.ErrConflict) || attempt == 2 {
			return false, err
		}
	}
}

// MaintainPolicy re-checks the policy every interval so manual edits that drop Rift's entries are undone.
func MaintainPolicy(ctx context.Context, ps PolicyStore, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if changed, err := EnsurePolicy(ctx, ps); err != nil {
			log.Printf("tailnet 访问规则检查失败：%v", err)
		} else if changed {
			log.Printf("已写入 Rift 需要的 tailnet 访问规则")
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

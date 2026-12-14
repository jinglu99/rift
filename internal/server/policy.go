package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/tailscale/hujson"

	"rift/internal/protocol"
	"rift/internal/server/tsapi"
)

// PolicyStore reads and conditionally writes the tailnet policy.
type PolicyStore interface {
	Policy(ctx context.Context) ([]byte, string, error)
	SetPolicy(ctx context.Context, policy []byte, etag string) error
}

// riftTagOwners are the owners each Rift tag must have; owners an admin added are kept.
var riftTagOwners = map[string][]string{
	protocol.TagServer: {"autogroup:admin"},
	protocol.TagDevice: {"autogroup:admin", protocol.TagServer},
	protocol.TagClient: {"autogroup:admin", protocol.TagServer},
}

// riftGrant lets Rift clients and devices reach riftd's port on Rift devices (device-discovery.md 3.2).
var riftGrant = map[string]any{
	"src": []any{protocol.TagClient, protocol.TagDevice},
	"dst": []any{protocol.TagDevice},
	"ip":  []any{fmt.Sprintf("tcp:%d", protocol.Port)},
}

// mergePolicy adds Rift's tag owners and grant as a HuJSON patch, keeping every other entry and comment.
func mergePolicy(raw []byte) ([]byte, bool, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	v, err := hujson.Parse(raw)
	if err != nil {
		return nil, false, fmt.Errorf("parse tailnet policy: %w", err)
	}
	std := v.Clone()
	std.Standardize()
	var p map[string]any
	if err := json.Unmarshal(std.Pack(), &p); err != nil {
		return nil, false, fmt.Errorf("parse tailnet policy: %w", err)
	}
	type op struct {
		Op    string `json:"op"`
		Path  string `json:"path"`
		Value any    `json:"value"`
	}
	var ops []op
	owners, ok := p["tagOwners"].(map[string]any)
	if !ok {
		ops = append(ops, op{"add", "/tagOwners", riftTagOwners})
	} else {
		for _, tag := range slices.Sorted(maps.Keys(riftTagOwners)) {
			have, _ := owners[tag].([]any)
			next := slices.Clone(have)
			for _, o := range riftTagOwners[tag] {
				if !slices.Contains(have, any(o)) {
					next = append(next, o)
				}
			}
			if len(next) != len(have) || have == nil {
				ops = append(ops, op{"add", "/tagOwners/" + pointerEscape(tag), next})
			}
		}
	}
	if grants, ok := p["grants"].([]any); !ok {
		ops = append(ops, op{"add", "/grants", []any{riftGrant}})
	} else if !slices.ContainsFunc(grants, func(g any) bool { return reflect.DeepEqual(g, riftGrant) }) {
		ops = append(ops, op{"add", "/grants/-", riftGrant})
	}
	if len(ops) == 0 {
		return raw, false, nil
	}
	patch, err := json.Marshal(ops)
	if err != nil {
		return nil, false, fmt.Errorf("encode policy patch: %w", err)
	}
	if err := v.Patch(patch); err != nil {
		return nil, false, fmt.Errorf("patch tailnet policy: %w", err)
	}
	v.Format()
	return v.Pack(), true, nil
}

func pointerEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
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

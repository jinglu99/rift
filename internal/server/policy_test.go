package server

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tailscale/hujson"

	"rift/internal/server/tsapi"
	"rift/internal/server/tsapi/tsapitest"
)

const existing = `{"acls":[{"action":"accept","src":["*"],"dst":["*:*"]}],"tagOwners":{"tag:ci":["alice@example.com"]},"grants":[{"src":["group:eng"],"dst":["tag:ci"],"ip":["*"]}],"ssh":[]}`

func decode(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	b, err := hujson.Standardize(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestEnsurePolicyKeepsOtherRules(t *testing.T) {
	f := tsapitest.New(existing)
	defer f.Close()
	c := tsapi.New(f.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)
	ctx := context.Background()

	changed, err := EnsurePolicy(ctx, c)
	if err != nil || !changed {
		t.Fatalf("first ensure = %v %v", changed, err)
	}
	got := decode(t, f.Policy())
	before := decode(t, []byte(existing))
	if !reflect.DeepEqual(got["acls"], before["acls"]) || !reflect.DeepEqual(got["ssh"], before["ssh"]) {
		t.Fatalf("unrelated sections changed: %s", f.Policy())
	}
	owners := got["tagOwners"].(map[string]any)
	if !reflect.DeepEqual(owners["tag:ci"], []any{"alice@example.com"}) ||
		!reflect.DeepEqual(owners["tag:rift-server"], []any{"autogroup:admin"}) ||
		!reflect.DeepEqual(owners["tag:rift-device"], []any{"autogroup:admin", "tag:rift-server"}) ||
		!reflect.DeepEqual(owners["tag:rift-client"], []any{"autogroup:admin", "tag:rift-server"}) {
		t.Fatalf("tagOwners = %v", owners)
	}
	for _, tag := range []string{"tag:rift-device", "tag:rift-client"} {
		if _, err := c.CreateAuthKey(ctx, []string{tag}, time.Hour); err != nil {
			t.Fatalf("key for %s after ensure: %v", tag, err)
		}
	}
	grants := got["grants"].([]any)
	if len(grants) != 2 || !reflect.DeepEqual(grants[0], before["grants"].([]any)[0]) || !reflect.DeepEqual(grants[1], riftGrant) {
		t.Fatalf("grants = %v", grants)
	}

	if changed, err := EnsurePolicy(ctx, c); err != nil || changed {
		t.Fatalf("second ensure = %v %v, want no write", changed, err)
	}

	f.EditPolicy(existing)
	if changed, err := EnsurePolicy(ctx, c); err != nil || !changed {
		t.Fatalf("after manual removal = %v %v", changed, err)
	}
}

func TestEnsurePolicyKeepsAddedOwners(t *testing.T) {
	f := tsapitest.New(`{"tagOwners":{"tag:rift-device":["autogroup:admin","bob@example.com"]}}`)
	defer f.Close()
	c := tsapi.New(f.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)
	if _, err := EnsurePolicy(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	owners := decode(t, f.Policy())["tagOwners"].(map[string]any)
	if want := []any{"autogroup:admin", "bob@example.com", "tag:rift-server"}; !reflect.DeepEqual(owners["tag:rift-device"], want) {
		t.Fatalf("tag:rift-device owners = %v, want %v", owners["tag:rift-device"], want)
	}
}

func TestEnsurePolicyEmptyAndInvalid(t *testing.T) {
	f := tsapitest.New(`{}`)
	defer f.Close()
	c := tsapi.New(f.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)
	if _, err := EnsurePolicy(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if g := decode(t, f.Policy())["grants"].([]any); len(g) != 1 {
		t.Fatalf("grants = %v", g)
	}
	if _, _, err := mergePolicy([]byte("not json")); err == nil {
		t.Fatal("invalid policy accepted")
	}
}

// racer edits the policy between our read and write, once.
type racer struct {
	*tsapi.Client
	f     *tsapitest.Server
	raced int
}

func (r *racer) SetPolicy(ctx context.Context, p []byte, etag string) error {
	if r.raced < 1 {
		r.raced++
		r.f.EditPolicy(`{"tagOwners":{"tag:other":["x@example.com"]}}`)
	}
	return r.Client.SetPolicy(ctx, p, etag)
}

func TestEnsurePolicyRetriesOnConflict(t *testing.T) {
	f := tsapitest.New(`{}`)
	defer f.Close()
	r := &racer{Client: tsapi.New(f.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil), f: f}
	if changed, err := EnsurePolicy(context.Background(), r); err != nil || !changed {
		t.Fatalf("ensure = %v %v", changed, err)
	}
	owners := decode(t, f.Policy())["tagOwners"].(map[string]any)
	if owners["tag:other"] == nil || owners["tag:rift-device"] == nil {
		t.Fatalf("concurrent edit lost: %v", owners)
	}
}

type alwaysConflict struct{ *tsapi.Client }

func (alwaysConflict) SetPolicy(context.Context, []byte, string) error { return tsapi.ErrConflict }

func TestEnsurePolicyGivesUp(t *testing.T) {
	f := tsapitest.New(`{}`)
	defer f.Close()
	_, err := EnsurePolicy(context.Background(), alwaysConflict{tsapi.New(f.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)})
	if !errors.Is(err, tsapi.ErrConflict) {
		t.Fatalf("err = %v", err)
	}
}

const commented = `// Our tailnet policy.
{
	// Only admins may tag.
	"tagOwners": {
		"tag:ci": ["alice@example.com"], // CI runners
	},
	"grants": [
		// Engineers reach CI.
		{"src": ["group:eng"], "dst": ["tag:ci"], "ip": ["*"]},
	],
	"ssh": [], // none yet
}
`

func TestEnsurePolicyKeepsComments(t *testing.T) {
	f := tsapitest.New(commented)
	defer f.Close()
	c := tsapi.New(f.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)
	if changed, err := EnsurePolicy(context.Background(), c); err != nil || !changed {
		t.Fatalf("ensure = %v %v", changed, err)
	}
	got := string(f.Policy())
	for _, c := range []string{"// Our tailnet policy.", "// Only admins may tag.", "// CI runners", "// Engineers reach CI.", "// none yet"} {
		if !strings.Contains(got, c) {
			t.Fatalf("comment %q lost:\n%s", c, got)
		}
	}
	m := decode(t, []byte(got))
	owners := m["tagOwners"].(map[string]any)
	if owners["tag:ci"] == nil || owners["tag:rift-device"] == nil || owners["tag:rift-client"] == nil {
		t.Fatalf("tagOwners = %v", owners)
	}
	if g := m["grants"].([]any); len(g) != 2 || !reflect.DeepEqual(g[1], riftGrant) {
		t.Fatalf("grants = %v", g)
	}
	if changed, err := EnsurePolicy(context.Background(), c); err != nil || changed {
		t.Fatalf("second ensure = %v %v, want no write", changed, err)
	}
}

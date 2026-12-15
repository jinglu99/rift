package tsapi

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/server/tsapi/tsapitest"
)

func TestCreateAuthKeyNeedsOwnedTags(t *testing.T) {
	f := tsapitest.New(`{}`)
	defer f.Close()
	c := New(f.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)
	_, err := c.CreateAuthKey(context.Background(), []string{"tag:rift-device"}, time.Hour)
	if err == nil || !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "not permitted") {
		t.Fatalf("key for a tag the client does not own: err = %v", err)
	}
	if len(f.Keys()) != 0 {
		t.Fatalf("keys = %+v", f.Keys())
	}
}

func TestCreateAuthKey(t *testing.T) {
	f := tsapitest.New(`{"tagOwners":{"tag:rift-device":["tag:rift-server"]}}`)
	defer f.Close()
	c := New(f.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)
	key, err := c.CreateAuthKey(context.Background(), []string{"tag:rift-device"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ks := f.Keys()
	if len(ks) != 1 || ks[0].Key != key || !ks[0].Preauthorized || ks[0].Reusable || ks[0].ExpirySeconds != 3600 || !slices.Equal(ks[0].Tags, []string{"tag:rift-device"}) {
		t.Fatalf("keys = %+v", ks)
	}
}

func TestErrorsDoNotLeakSecrets(t *testing.T) {
	f := tsapitest.New(`{}`)
	defer f.Close()
	bad := New(f.URL, tsapitest.ClientID, "wrong-secret-value", nil)
	_, err := bad.CreateAuthKey(context.Background(), []string{"tag:x"}, time.Hour)
	if err == nil || strings.Contains(err.Error(), "wrong-secret-value") || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v", err)
	}

	f.FailKeys(true)
	c := New(f.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)
	_, err = c.CreateAuthKey(context.Background(), []string{"tag:x"}, time.Hour)
	if err == nil || strings.Contains(err.Error(), "fake-access") || !strings.Contains(err.Error(), "500") {
		t.Fatalf("err = %v", err)
	}
}

func TestPolicyIfMatch(t *testing.T) {
	f := tsapitest.New(`{"a":1}`)
	defer f.Close()
	c := New(f.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)
	ctx := context.Background()
	p, etag, err := c.Policy(ctx)
	if err != nil || string(p) != `{"a":1}` || etag == "" {
		t.Fatalf("policy = %s %q %v", p, etag, err)
	}
	f.EditPolicy(`{"a":2}`)
	if err := c.SetPolicy(ctx, []byte(`{"a":3}`), etag); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale write err = %v", err)
	}
	_, etag, _ = c.Policy(ctx)
	if err := c.SetPolicy(ctx, []byte(`{"a":3}`), etag); err != nil {
		t.Fatal(err)
	}
	if string(f.Policy()) != `{"a":3}` {
		t.Fatalf("policy = %s", f.Policy())
	}
}

func TestDeleteDevice(t *testing.T) {
	f := tsapitest.New(`{}`)
	defer f.Close()
	c := New(f.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)
	ctx := context.Background()
	if err := c.DeleteDevice(ctx, "nA"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteDevice(ctx, "gone1"); err != nil {
		t.Fatalf("already deleted node: %v", err)
	}
	f.FailDeletes(true)
	if err := c.DeleteDevice(ctx, "nB"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("failing API: err = %v", err)
	}
	if got := f.Deleted(); !slices.Equal(got, []string{"nA"}) {
		t.Fatalf("deleted = %v", got)
	}
}

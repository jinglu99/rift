package riftbind

import (
	"errors"
	"testing"

	"rift/internal/update"
)

type network bool

func (n network) MayDownload() bool { return bool(n) }

func TestUpdatesNeedAnAddressAndAKey(t *testing.T) {
	defer func(v, u, k string) { version, updateURL, updateKey = v, u, k }(version, updateURL, updateKey)
	b := NewNode(t.TempDir(), "phone")
	if o := b.updates(); o.URL != "" {
		t.Fatalf("a build without an address updates from %s", o.URL)
	}
	version, updateURL = "0.1.4", "https://example.com/releases"
	if o := b.updates(); o.URL != updateURL || o.Version != "0.1.4" || len(o.Key) == 0 {
		t.Fatalf("release build = %+v", o)
	}
	updateKey = "broken"
	if o := b.updates(); o.URL != "" {
		t.Fatal("updates without a key to check them with")
	}
	if _, err := b.UpdatePackage(); !errors.Is(err, update.ErrNotReady) {
		t.Fatalf("package before the start: %v", err)
	}
}

func TestDownloadsByItselfOnlyWhereItCostsNothing(t *testing.T) {
	b := NewNode(t.TempDir(), "phone")
	may := b.updates().AutoDownload
	for _, want := range []bool{true, false} {
		b.WatchNetwork(network(want))
		if may() != want {
			t.Errorf("may download = %v, want %v", !want, want)
		}
	}
}

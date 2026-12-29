package protocol

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// firstRelease says which release brought each protocol. Raising Version adds the release that will bring it.
var firstRelease = map[int]string{
	3: "0.1.2",
	4: "0.1.4",
}

func TestMismatch(t *testing.T) {
	const tooOld, tooNew = "那台设备上的 Rift 太旧", "这边的 Rift 太旧"
	for _, c := range []struct {
		name         string
		ours, theirs Protocols
		want         string
	}{
		{"the same", Protocols{4, 4}, Protocols{4, 4}, ""},
		{"we are newer and still speak theirs", Protocols{4, 6}, Protocols{4, 4}, ""},
		{"they are newer and still speak ours", Protocols{4, 4}, Protocols{4, 6}, ""},
		{"the ranges only touch", Protocols{4, 5}, Protocols{5, 7}, ""},
		{"they are too old", Protocols{5, 6}, Protocols{4, 4}, tooOld},
		{"we are too old", Protocols{4, 4}, Protocols{5, 6}, tooNew},
	} {
		if got := c.ours.Mismatch(c.theirs); (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if got := (Info{Protocol: 4}).Protocols(); got != (Protocols{4, 4}) {
		t.Errorf("a release that names one protocol speaks %+v", got)
	}
	if got := (Info{Protocol: 4, ProtocolLatest: 6}).Protocols(); got != (Protocols{4, 6}) {
		t.Errorf("a device that names both speaks %+v", got)
	}
}

// TestSpeaksWithEarlierReleases fails when this build no longer speaks what a release CompatibleReleases back speaks.
func TestSpeaksWithEarlierReleases(t *testing.T) {
	if MinVersion > Version {
		t.Fatalf("MinVersion %d is above Version %d", MinVersion, Version)
	}
	if firstRelease[Version] == "" {
		t.Fatalf("protocol %d is new: add the release that brings it to firstRelease", Version)
	}
	b, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatal(err)
	}
	from, speaks := oldestSupported(t, strings.TrimSpace(string(b)), releases(t))
	if MinVersion > speaks {
		t.Fatalf("a device still on %s speaks protocol %d, this build only %d and later: keep the old ways, or change CompatibleReleases", from, speaks, MinVersion)
	}
}

func TestOldestSupported(t *testing.T) {
	all := []string{"0.1.4", "0.1.5", "0.1.6", "0.1.7", "0.1.8", "0.1.9", "0.1.10"}
	for current, want := range map[string]string{"0.1.7": "0.1.4", "0.1.8": "0.1.5", "0.1.9": "0.1.6", "0.1.10": "0.1.7", "0.1.5": "0.1.4"} {
		if got, _ := oldestSupported(t, current, all); got != want {
			t.Errorf("%s has to work with %s, want %s", current, got, want)
		}
	}
}

// releases lists what has been released, by the release notes each one must have, and by firstRelease for those from before the notes.
func releases(t *testing.T) []string {
	t.Helper()
	notes, err := filepath.Glob("../../docs/releases/v*.md")
	if err != nil || len(notes) == 0 {
		t.Fatalf("no release notes: %v", err)
	}
	var out []string
	for _, n := range notes {
		out = append(out, strings.TrimSuffix(strings.TrimPrefix(filepath.Base(n), "v"), ".md"))
	}
	for _, r := range firstRelease {
		out = append(out, r)
	}
	return out
}

// oldestSupported is the release CompatibleReleases before current, and the protocol it speaks.
func oldestSupported(t *testing.T, current string, all []string) (string, int) {
	t.Helper()
	var upTo []string
	for _, r := range all {
		if compare(t, r, current) <= 0 {
			upTo = append(upTo, r)
		}
	}
	slices.SortFunc(upTo, func(a, b string) int { return compare(t, a, b) })
	upTo = slices.Compact(upTo)
	if len(upTo) == 0 {
		t.Fatalf("no release up to %s", current)
	}
	from := upTo[max(len(upTo)-1-CompatibleReleases, 0)]
	speaks := 0
	for p, r := range firstRelease {
		if compare(t, r, from) <= 0 {
			speaks = max(speaks, p)
		}
	}
	return from, speaks
}

func compare(t *testing.T, a, b string) int {
	t.Helper()
	parse := func(s string) []int {
		var out []int
		for _, p := range strings.Split(s, ".") {
			n, err := strconv.Atoi(p)
			if err != nil {
				t.Fatalf("version %q: %v", s, err)
			}
			out = append(out, n)
		}
		return out
	}
	return slices.Compare(parse(a), parse(b))
}

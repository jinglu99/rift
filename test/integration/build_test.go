package integration

import (
	"os/exec"
	"strings"
	"testing"
)

// The fake tailnet trusts callers' self-reported identity; a release riftd must not contain it (decision 0014).
func TestReleaseBuildHasNoFakeTailnet(t *testing.T) {
	for _, tags := range []string{"", "rifttest"} {
		out, err := exec.Command("go", "list", "-tags", tags, "-deps", "rift/cmd/riftd").CombinedOutput()
		if err != nil {
			t.Fatalf("go list: %v\n%s", err, out)
		}
		has := strings.Contains(string(out), "rift/internal/tailnet/fake\n")
		if tags == "" && has {
			t.Fatal("release riftd depends on the fake tailnet")
		}
		if tags == "rifttest" && !has {
			t.Fatal("rifttest riftd does not include the fake tailnet; this check would prove nothing")
		}
	}
}

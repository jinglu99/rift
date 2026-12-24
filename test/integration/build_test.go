package integration

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"rift/internal/protocol"
	"rift/internal/server/tsapi/tsapitest"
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

// Tailscale is off until it is redesigned (decision 0157): the programs people run must not contain a way onto a tailnet.
func TestReleaseBuildHasNoTailscale(t *testing.T) {
	for _, pkg := range []string{"rift/cmd/riftd", "rift/cmd/rift-server", "rift/mobile/native/riftbind"} {
		out, err := exec.Command("go", "list", "-deps", pkg).CombinedOutput()
		if err != nil {
			t.Fatalf("go list %s: %v\n%s", pkg, err, out)
		}
		for _, dep := range []string{"rift/internal/tailnet/ts\n", "tailscale.com/tsnet\n"} {
			if strings.Contains(string(out), dep) {
				t.Errorf("%s depends on %s", pkg, strings.TrimSpace(dep))
			}
		}
	}
}

// A server upgraded with its old Tailscale credentials still set leaves Tailscale alone, and its devices reach each
// other through its relay.
func TestReleaseBuildsIgnoreTailscaleCredentials(t *testing.T) {
	ts := tsapitest.New(`{}`)
	t.Cleanup(ts.Close)
	t.Setenv("TS_OAUTH_CLIENT_ID", tsapitest.ClientID)
	t.Setenv("TS_OAUTH_CLIENT_SECRET", tsapitest.ClientSecret)
	t.Setenv("TS_API_URL", ts.URL)
	base, _, _ := startReleaseServer(t, os.Environ())
	b := buildRiftd(t, "")
	box := prepareRiftd(t, b, []string{"--name", "box"})
	box.start()
	boxID := login(t, box, base).DeviceID
	desk := prepareRiftd(t, b, []string{"--name", "desk"})
	desk.start()
	if st := login(t, desk, base); st.ServerTailnet || st.Tailnet || st.TryDirect || !st.ServerRelay {
		t.Fatalf("account = %+v", st)
	}
	eventually(t, "desk reaches box through the relay", func() bool {
		var info protocol.Info
		return desk.do("GET", "/v1/devices/"+boxID+"/v1/info", nil, &info) == 200 && info.Name == "box"
	})
	if n := len(ts.Keys()); n != 0 || strings.Contains(string(ts.Policy()), "tag:rift") {
		t.Fatalf("Tailscale was used: %d keys, policy %s", n, ts.Policy())
	}
}

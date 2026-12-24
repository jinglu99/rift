package protocol

import (
	"net/http"
	"testing"
)

// The desktop, the app and the web reach rift-server only through this list (decision 0062); renaming a device is on it (decision 0109),
// and so is reading the providers the server keeps, for the web when no device of the account is online (decision 0110).
func TestAccountForwardAllowed(t *testing.T) {
	cases := []struct {
		method, rest string
		want         bool
	}{
		{http.MethodPatch, "devices/d_1", true},
		{http.MethodDelete, "devices/d_1", true},
		{http.MethodPatch, "devices", false},
		{http.MethodPatch, "devices/d_1/shares", false},
		{http.MethodPut, "devices/d_1", false},
		{http.MethodPatch, "devices/../trust", false},
		{http.MethodPatch, "devices/d%2F1", false},
		{http.MethodPatch, "trust", false},
		{http.MethodGet, "providers", true},
		{http.MethodGet, "env-vars", true},
		{http.MethodPut, "env-vars/ev_1", false},
		{http.MethodDelete, "env-vars/ev_1", false},
		{http.MethodPut, "env-vars-held", false},
		{http.MethodGet, "agent-prefs", true},
		{http.MethodPut, "agent-prefs/claude-code", true},
		{http.MethodPut, "agent-prefs", false},
		{http.MethodGet, "agent-prefs/claude-code", false},
		{http.MethodDelete, "agent-prefs/claude-code", false},
		{http.MethodGet, "agent-profiles", false},
		{http.MethodPut, "agent-profiles/ap_1", false},
		{http.MethodGet, "providers/p_1", false},
		{http.MethodPut, "providers/p_1", false},
		{http.MethodPost, "providers", false},
		{http.MethodDelete, "providers/p_1?revision=3", false},
	}
	for _, tc := range cases {
		if got := AccountForwardAllowed(tc.method, tc.rest); got != tc.want {
			t.Errorf("%s %s = %v, want %v", tc.method, tc.rest, got, tc.want)
		}
	}
}

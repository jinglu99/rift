package protocol

import (
	"net/http"
	"testing"
)

// The desktop, the app and the web reach rift-server only through this list (decision 0062); renaming a device is on it (decision 0109).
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
	}
	for _, tc := range cases {
		if got := AccountForwardAllowed(tc.method, tc.rest); got != tc.want {
			t.Errorf("%s %s = %v, want %v", tc.method, tc.rest, got, tc.want)
		}
	}
}

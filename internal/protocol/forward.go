package protocol

import (
	"net/http"
	"strings"
)

// AccountForwardAllowed reports whether method on rift-server /v1/<rest> may be forwarded for the desktop, the app or the web (decision 0062).
func AccountForwardAllowed(method, rest string) bool {
	return plainPath(rest) && accountForwardable(method, rest)
}

// accountForwardable lists the account routes the desktop and app may reach through riftd; anything else is 404.
func accountForwardable(method, rest string) bool {
	seg := strings.Split(rest, "/")
	switch {
	case rest == "account", rest == "users", rest == "accessible-devices":
		return method == http.MethodGet
	// What the server keeps about the providers, for when no device of the account is online to ask (decision 0110).
	case rest == "providers":
		return method == http.MethodGet
	case rest == "password":
		return method == http.MethodPut
	case rest == "login-codes":
		return method == http.MethodPost
	case rest == "devices":
		return method == http.MethodGet
	case len(seg) == 2 && seg[0] == "devices" && seg[1] != "":
		return method == http.MethodDelete || method == http.MethodPatch
	case len(seg) == 3 && seg[0] == "devices" && seg[1] != "" && seg[2] == "shares":
		return method == http.MethodGet || method == http.MethodPut || method == http.MethodDelete
	case rest == "agent-prefs":
		return method == http.MethodGet
	case len(seg) == 2 && seg[0] == "agent-prefs" && seg[1] != "":
		return method == http.MethodPut
	case rest == "agent-profiles":
		return method == http.MethodGet || method == http.MethodPost
	case len(seg) == 2 && seg[0] == "agent-profiles" && seg[1] != "":
		return method == http.MethodPut || method == http.MethodDelete
	case rest == "admin/users":
		return method == http.MethodGet
	case rest == "admin/invites":
		return method == http.MethodPost
	case len(seg) == 4 && seg[0] == "admin" && seg[1] == "users" && seg[2] != "":
		return method == http.MethodPost && (seg[3] == "disable" || seg[3] == "enable" || seg[3] == "reset-password")
	}
	return false
}

// plainPath allows only letters, digits, '_', '-' and single '/' separators, so nothing can be re-decoded into "..", a query or another route.
func plainPath(rest string) bool {
	for _, seg := range strings.Split(rest, "/") {
		if seg == "" {
			return false
		}
		for _, c := range seg {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
				return false
			}
		}
	}
	return true
}

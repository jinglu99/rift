// Package auth decides who a request comes from: the local owner over the
// local socket, or a remote user via tailnet tags + a server-signed identity token.
package auth

import (
	"context"
	"net/http"
)

type Principal struct {
	UserID string
	Local  bool
}

type ctxKey struct{}

func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

// Local marks every request on this listener as the device owner.
func Local(owner string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ctxKey{}, Principal{UserID: owner, Local: true})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Remote will check WhoIs tags + identity token + sharing rules; until then it rejects everything.
func Remote(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	})
}

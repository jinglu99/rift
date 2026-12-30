package api

import (
	"context"
	"net/http"
	"strings"
)

// seenThrough has what changes a task, the board or a boss done to the end once it is here, also when the page is closed
// or the network goes away meanwhile. Given up halfway, a task counted as at work with nothing sent to its agent, and
// all that came after waited in line for good (decision 0274).
func seenThrough(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && changesTasks(r.URL.Path) {
			r = r.WithContext(context.WithoutCancel(r.Context()))
		}
		next.ServeHTTP(w, r)
	})
}

func changesTasks(path string) bool {
	for _, p := range []string{"/v1/tasks", "/v1/todos", "/v1/categories", "/v1/hub/reports"} {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

package api

import (
	"net/http"
	"strconv"

	"rift/internal/auth"
	"rift/internal/protocol"
)

// search finds only the caller's own tasks, because hits show conversation text (decisions 0054, 0062);
// a caller without an identity gets an empty list, which also hides whether anything matched.
func (s Services) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 0
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit 必须在 1 到 100 之间")
			return
		}
		limit = n
	}
	p, ok := auth.From(r.Context())
	if !ok || !p.Owner && p.UserID == "" {
		writeJSON(w, http.StatusOK, []protocol.TaskSearchHit{})
		return
	}
	// Given more than once, workdir names every folder of one project group on this device (decision 0130).
	hits, err := s.Tasks.Search(r.Context(), creator(p), q.Get("q"), q["workdir"], limit)
	reply(w, http.StatusOK, hits, err)
}

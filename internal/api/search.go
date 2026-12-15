package api

import (
	"net/http"
	"strconv"

	"rift/internal/auth"
	"rift/internal/protocol"
)

// search answers only the device owner: tasks record no creator until sharing (M6), so anyone else
// gets an empty list, which also hides whether anything matched (decision 0054).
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
	if p, ok := auth.From(r.Context()); !ok || !p.Owner {
		writeJSON(w, http.StatusOK, []protocol.TaskSearchHit{})
		return
	}
	hits, err := s.Tasks.Search(r.Context(), q.Get("q"), q.Get("workdir"), limit)
	reply(w, http.StatusOK, hits, err)
}

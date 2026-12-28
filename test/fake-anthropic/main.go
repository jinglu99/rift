// Command fake-anthropic is a stand-in Anthropic Messages provider on loopback for integration tests, e2e and manual checks; it prints its URL.
//
// GET /v1/models lists --models in two pages (has_more / last_id); POST /v1/messages answers when the model is listed.
// POST /v1/responses does the same in OpenAI's shapes, streamed when asked (decision 0212).
// A wrong key gets 401 and an unknown model 400, in Anthropic's error shape. With --seen, the key each answered
// request carried is appended to that file, one per line, so a test can check which key really arrived. With
// --one-credential, a request carrying both x-api-key and Authorization gets 400, as some local gateways answer.
package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "loopback address to listen on")
	key := flag.String("key", "", "the only key accepted (x-api-key or Authorization: Bearer)")
	models := flag.String("models", "claude-sonnet-fake,claude-opus-fake,claude-haiku-fake", "comma-separated model ids")
	seen := flag.String("seen", "", "file to append the key of each answered Messages request to")
	one := flag.Bool("one-credential", false, "refuse requests that carry both x-api-key and Authorization")
	flag.Parse()
	record := func(string) {}
	if *seen != "" {
		record = recordSeen(*seen)
	}
	if err := run(*addr, *key, splitModels(*models), record, *one); err != nil {
		fmt.Fprintln(os.Stderr, "fake-anthropic:", err)
		os.Exit(1)
	}
}

func splitModels(s string) []string {
	var out []string
	for _, m := range strings.Split(s, ",") {
		if m = strings.TrimSpace(m); m != "" {
			out = append(out, m)
		}
	}
	return out
}

func run(addr, key string, models []string, record func(string), one bool) error {
	l, err := listen(addr, key, models)
	if err != nil {
		return err
	}
	fmt.Printf("http://%s\n", l.Addr())
	h := handler(key, models, record)
	if one {
		h = oneCredential(h)
	}
	go func() { _ = http.Serve(l, h) }()
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	<-ch
	return l.Close()
}

// listen refuses anything but loopback: this program hands out a fixed key's answers to whoever connects.
func listen(addr, key string, models []string) (net.Listener, error) {
	if key == "" {
		return nil, errors.New("--key is required")
	}
	if len(models) == 0 {
		return nil, errors.New("--models is empty")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("--addr: %w", err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, fmt.Errorf("--addr %s is not a loopback address", addr)
	}
	return net.Listen("tcp", addr)
}

// recordSeen appends each key to path, one per line.
func recordSeen(path string) func(string) {
	return func(key string) {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		defer f.Close()
		_, _ = fmt.Fprintln(f, key)
	}
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, status int, typ, msg string) {
	reply(w, status, map[string]any{"type": "error", "error": map[string]string{"type": typ, "message": msg}})
}

// oneCredential turns down a request that carries its key twice, before looking at the key.
func oneCredential(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "" && r.Header.Get("Authorization") != "" {
			reply(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "credential_conflict", "message": "conflicting credentials"}})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func handler(key string, models []string, record func(string)) http.Handler {
	authed := func(r *http.Request) bool {
		return r.Header.Get("x-api-key") == key || r.Header.Get("Authorization") == "Bearer "+key
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		if !authed(r) {
			apiError(w, http.StatusUnauthorized, "authentication_error", "invalid x-api-key")
			return
		}
		half := (len(models) + 1) / 2
		page, more := models[:half], true
		if r.URL.Query().Get("after_id") != "" {
			page, more = models[half:], false
		}
		data := []map[string]string{}
		for _, m := range page {
			data = append(data, map[string]string{"type": "model", "id": m, "display_name": strings.ToUpper(m)})
		}
		last := ""
		if len(page) > 0 {
			last = page[len(page)-1]
		}
		reply(w, http.StatusOK, map[string]any{"data": data, "has_more": more && half < len(models), "first_id": page[0], "last_id": last})
	})
	mux.HandleFunc("POST /v1/messages", func(w http.ResponseWriter, r *http.Request) {
		if !authed(r) {
			apiError(w, http.StatusUnauthorized, "authentication_error", "invalid x-api-key")
			return
		}
		var req struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			apiError(w, http.StatusBadRequest, "invalid_request_error", "body is not JSON")
			return
		}
		if !slices.Contains(models, req.Model) {
			apiError(w, http.StatusBadRequest, "invalid_request_error", "model: "+req.Model+" does not exist")
			return
		}
		record(cmp.Or(r.Header.Get("x-api-key"), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
		reply(w, http.StatusOK, map[string]any{"id": "msg_fake", "type": "message", "role": "assistant", "model": req.Model,
			"content": []map[string]string{{"type": "text", "text": "h"}}, "stop_reason": "max_tokens",
			"usage": map[string]int{"input_tokens": 1, "output_tokens": 1}})
	})
	mux.HandleFunc("POST /v1/responses", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		refuse := func(status int, msg string) {
			reply(w, status, map[string]any{"error": map[string]string{"type": "invalid_request_error", "message": msg}})
		}
		switch {
		case !authed(r):
			refuse(http.StatusUnauthorized, "Incorrect API key provided")
			return
		case json.NewDecoder(r.Body).Decode(&req) != nil:
			refuse(http.StatusBadRequest, "body is not JSON")
			return
		case !slices.Contains(models, req.Model):
			refuse(http.StatusBadRequest, "The model "+req.Model+" does not exist")
			return
		}
		record(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		done := map[string]any{"id": "resp_fake", "object": "response", "status": "completed", "model": req.Model}
		if !req.Stream {
			reply(w, http.StatusOK, done)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range []map[string]any{
			{"type": "response.created", "response": map[string]string{"id": "resp_fake"}},
			{"type": "response.output_text.delta", "delta": "h"},
			{"type": "response.completed", "response": done},
		} {
			b, _ := json.Marshal(e)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e["type"], b)
			_ = http.NewResponseController(w).Flush()
		}
	})
	return mux
}

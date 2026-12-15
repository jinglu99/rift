// Package tsapitest is a fake Tailscale API for tests: OAuth, auth keys, device deletion and the tailnet policy.
package tsapitest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/tailscale/hujson"

	"rift/internal/protocol"
)

const (
	ClientID     = "fake-client"
	ClientSecret = "fake-secret"
)

// ClientTags are the tags on the fake OAuth client, as an admin sets them up for rift-server.
var ClientTags = []string{protocol.TagServer}

// Key is an auth key the fake issued.
type Key struct {
	Key           string
	Tags          []string
	Preauthorized bool
	Reusable      bool
	ExpirySeconds int
}

type Server struct {
	*httptest.Server

	mu       sync.Mutex
	keys     []Key
	policy   []byte
	version  int
	failKeys bool
	deleted  []string
	failDel  bool
}

// New starts a fake with the given initial policy (JSON).
func New(policy string) *Server {
	s := &Server{policy: []byte(policy), version: 1}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v2/oauth/token", s.oauth)
	mux.HandleFunc("POST /api/v2/tailnet/-/keys", s.auth(s.createKey))
	mux.HandleFunc("GET /api/v2/tailnet/-/acl", s.auth(s.getPolicy))
	mux.HandleFunc("POST /api/v2/tailnet/-/acl", s.auth(s.setPolicy))
	mux.HandleFunc("DELETE /api/v2/device/{id}", s.auth(s.deleteDevice))
	s.Server = httptest.NewServer(mux)
	return s
}

// FailKeys makes key creation return HTTP 500 until called with false.
func (s *Server) FailKeys(fail bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failKeys = fail
}

// FailDeletes makes device deletion return HTTP 500 until called with false.
func (s *Server) FailDeletes(fail bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failDel = fail
}

// Deleted lists the node IDs deleted so far, in order.
func (s *Server) Deleted() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.deleted...)
}

func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failDel {
		http.Error(w, `{"message":"boom"}`, http.StatusInternalServerError)
		return
	}
	// Node IDs starting with "gone" behave like nodes someone already deleted in the console.
	if strings.HasPrefix(r.PathValue("id"), "gone") {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	s.deleted = append(s.deleted, r.PathValue("id"))
	w.WriteHeader(http.StatusOK)
}

func (s *Server) Keys() []Key {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Key(nil), s.keys...)
}

func (s *Server) Policy() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.policy...)
}

// EditPolicy changes the policy behind rift-server's back, like an admin in the console.
func (s *Server) EditPolicy(policy string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.policy = []byte(policy)
	s.version++
}

func (s *Server) oauth(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	if r.Form.Get("client_id") != ClientID || r.Form.Get("client_secret") != ClientSecret {
		http.Error(w, `{"message":"invalid client"}`, http.StatusUnauthorized)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "fake-access", "expires_in": 3600})
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fake-access" {
			http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failKeys {
		http.Error(w, `{"message":"boom"}`, http.StatusInternalServerError)
		return
	}
	var body struct {
		Capabilities struct {
			Devices struct {
				Create struct {
					Reusable      bool     `json:"reusable"`
					Preauthorized bool     `json:"preauthorized"`
					Tags          []string `json:"tags"`
				} `json:"create"`
			} `json:"devices"`
		} `json:"capabilities"`
		ExpirySeconds int `json:"expirySeconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"message":"bad body"}`, http.StatusBadRequest)
		return
	}
	c := body.Capabilities.Devices.Create
	if !s.mayIssueLocked(c.Tags) {
		http.Error(w, fmt.Sprintf(`{"message":"requested tags %v are invalid or not permitted"}`, c.Tags), http.StatusBadRequest)
		return
	}
	// The key encodes its tags so the fake tailnet can tag the device that joins with it.
	k := Key{Key: fmt.Sprintf("tskey-auth-fake%d-%s", len(s.keys)+1, strings.Join(c.Tags, ",")),
		Tags: c.Tags, Preauthorized: c.Preauthorized, Reusable: c.Reusable, ExpirySeconds: body.ExpirySeconds}
	s.keys = append(s.keys, k)
	_ = json.NewEncoder(w).Encode(map[string]string{"key": k.Key})
}

func (s *Server) getPolicy(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("ETag", strconv.Quote(strconv.Itoa(s.version)))
	if r.Header.Get("Accept") == "application/hujson" {
		_, _ = w.Write(s.policy)
		return
	}
	v, _ := hujson.Parse(s.policy)
	v.Standardize()
	_, _ = w.Write(v.Pack())
}

func (s *Server) setPolicy(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Header.Get("If-Match") != strconv.Quote(strconv.Itoa(s.version)) {
		http.Error(w, `{"message":"precondition failed"}`, http.StatusPreconditionFailed)
		return
	}
	if _, err := hujson.Parse(body); err != nil {
		http.Error(w, `{"message":"invalid policy"}`, http.StatusBadRequest)
		return
	}
	s.policy = body
	s.version++
	_, _ = w.Write(body)
}

// TagsFromKey reads the tags a fake key was issued for; empty for keys the fake did not issue.
func TagsFromKey(key string) []string {
	_, tags, ok := strings.Cut(strings.TrimPrefix(key, "tskey-auth-fake"), "-")
	if !ok || !strings.HasPrefix(key, "tskey-auth-fake") || tags == "" {
		return nil
	}
	return strings.Split(tags, ",")
}

// mayIssueLocked mirrors Tailscale: a key carries exactly the client's tags, or only tags the client's tags own.
func (s *Server) mayIssueLocked(tags []string) bool {
	if len(tags) == 0 {
		return false
	}
	if len(tags) == len(ClientTags) && !slices.ContainsFunc(tags, func(t string) bool { return !slices.Contains(ClientTags, t) }) {
		return true
	}
	std, err := hujson.Standardize(append([]byte(nil), s.policy...))
	if err != nil {
		return false
	}
	var p struct {
		TagOwners map[string][]string `json:"tagOwners"`
	}
	if json.Unmarshal(std, &p) != nil {
		return false
	}
	for _, t := range tags {
		if !slices.ContainsFunc(p.TagOwners[t], func(o string) bool { return slices.Contains(ClientTags, o) }) {
			return false
		}
	}
	return true
}

// Package mobilenet is prototype C: a gomobile-bound tsnet node for the phone (m1-prototypes.md 3.7).
package mobilenet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"rift/internal/protocol"
	"rift/internal/serverclient"
	"rift/internal/tailnet/ts"
)

const riftdPort = 7443

var joinPattern = regexp.MustCompile(`https?://[^\s'"#]+#[A-Za-z0-9_-]+`)

// Node is one embedded tailnet member; the app keeps a single instance for its lifetime.
type Node struct {
	dir string

	mu     sync.Mutex
	state  string
	errMsg string
	net    *ts.Network
	client *serverclient.Client
}

func NewNode(dataDir string) *Node {
	return &Node{dir: dataDir, state: "idle"}
}

func (n *Node) set(state, errMsg string) {
	n.mu.Lock()
	n.state, n.errMsg = state, errMsg
	n.mu.Unlock()
}

// Joined reports whether a previous Start saved an identity, so the join command is no longer needed.
func (n *Node) Joined() bool {
	_, err := os.Stat(filepath.Join(n.dir, "identity.json"))
	return err == nil
}

// Start joins (when joinArg is given and nothing is saved) and comes online in the background; poll Status.
func (n *Node) Start(joinArg, name string) {
	n.mu.Lock()
	if n.state == "starting" || n.state == "running" {
		n.mu.Unlock()
		return
	}
	n.state, n.errMsg = "starting", ""
	n.mu.Unlock()
	go func() {
		if err := n.start(context.Background(), joinArg, name); err != nil {
			n.set("error", err.Error())
			return
		}
		n.set("running", "")
	}()
}

func (n *Node) start(ctx context.Context, joinArg, name string) error {
	tmp := filepath.Join(n.dir, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return fmt.Errorf("data dir: %w", err)
	}
	// Android apps have no HOME, cache dir or /tmp; tsnet panics without somewhere to keep log state.
	os.Setenv("TS_LOGS_DIR", n.dir)
	os.Setenv("TMPDIR", tmp)
	idPath := filepath.Join(n.dir, "account.json")
	var id serverclient.Saved
	err := serverclient.LoadJSON(idPath, &id)
	authKey := ""
	if err != nil {
		if joinArg == "" {
			return errors.New("还没有登录，请粘贴安装命令里的登录码")
		}
		// Accept the whole one-line install command as well as the bare `<url>#<code>`.
		if m := joinPattern.FindString(joinArg); m != "" {
			joinArg = m
		}
		url, code, perr := serverclient.ParseLoginLink(joinArg)
		if perr != nil {
			return perr
		}
		req := protocol.LoginRequest{Code: code, Device: protocol.LoginDevice{Name: name, Kind: protocol.KindServer, Platform: "android/arm64"}}
		if id, authKey, err = serverclient.Login(ctx, nil, url, req); err != nil {
			return fmt.Errorf("登录失败：%w", err)
		}
	}
	nw := ts.New(filepath.Join(n.dir, "tailnet"))
	upCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if err := nw.Up(upCtx, authKey, name); err != nil {
		return fmt.Errorf("连接 tailnet 失败：%w", err)
	}
	client := serverclient.New(id, nil)
	if err := client.Register(ctx, nw.Self().NodeID); err != nil {
		nw.Close()
		return fmt.Errorf("向服务端登记失败：%w", err)
	}
	if authKey != "" {
		if err := serverclient.SaveJSON(idPath, id); err != nil {
			nw.Close()
			return err
		}
	}
	n.mu.Lock()
	n.net, n.client = nw, client
	n.mu.Unlock()
	return nil
}

type peerJSON struct {
	NodeID string `json:"node_id"`
	Name   string `json:"name"`
	Online bool   `json:"online"`
}

type statusJSON struct {
	State string     `json:"state"`
	Error string     `json:"error,omitempty"`
	Self  string     `json:"self,omitempty"`
	Peers []peerJSON `json:"peers"`
}

// Status returns JSON: the node state, its own name and the Rift devices on the tailnet.
func (n *Node) Status() string {
	n.mu.Lock()
	out := statusJSON{State: n.state, Error: n.errMsg, Peers: []peerJSON{}}
	nw := n.net
	n.mu.Unlock()
	if nw != nil {
		out.Self = nw.Self().Name
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		peers, err := nw.Peers(ctx)
		cancel()
		if err != nil {
			out.Error = err.Error()
		}
		for _, p := range peers {
			if p.HasTag(protocol.TagDevice) {
				out.Peers = append(out.Peers, peerJSON{NodeID: p.NodeID, Name: p.Name, Online: p.Online})
			}
		}
	}
	sort.Slice(out.Peers, func(i, j int) bool { return out.Peers[i].Name < out.Peers[j].Name })
	b, _ := json.Marshal(out)
	return string(b)
}

type infoJSON struct {
	OK     bool   `json:"ok"`
	Millis int64  `json:"ms"`
	Status int    `json:"status,omitempty"`
	Body   string `json:"body,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Info fetches /v1/info from a device over the tailnet with a fresh connection, reporting how long it took.
func (n *Node) Info(nodeID string) string {
	start := time.Now()
	res := n.info(nodeID)
	res.Millis = time.Since(start).Milliseconds()
	b, _ := json.Marshal(res)
	return string(b)
}

func (n *Node) info(nodeID string) infoJSON {
	n.mu.Lock()
	nw, client := n.net, n.client
	n.mu.Unlock()
	if nw == nil {
		return infoJSON{Error: "还没有连上 tailnet"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tok, err := client.Token(ctx)
	if err != nil {
		return infoJSON{Error: fmt.Sprintf("取身份令牌失败：%v", err)}
	}
	hc := &http.Client{Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return nw.Dial(ctx, nodeID, riftdPort)
		},
	}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://riftd/v1/info", nil)
	req.Header.Set("Authorization", "Rift "+tok)
	resp, err := hc.Do(req)
	if err != nil {
		return infoJSON{Error: err.Error()}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return infoJSON{OK: resp.StatusCode == http.StatusOK, Status: resp.StatusCode, Body: string(body)}
}

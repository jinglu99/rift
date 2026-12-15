// Package mobilenode is the Rift node inside the phone app: it joins the tailnet as a client,
// discovers devices and forwards the app's requests to them through a loopback port (decision 0025).
package mobilenode

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rift/internal/devices"
	"rift/internal/discovery"
	"rift/internal/protocol"
	"rift/internal/serverclient"
	"rift/internal/tailnet"
)

// ErrNotJoined means the app has no saved identity and needs a join link.
var ErrNotJoined = errors.New("还没有加入 Rift，请扫描电脑上的“添加手机”二维码")

// dialTimeout is short because a request right after the app resumes can sit on a dead path (prototype C).
const dialTimeout = 3 * time.Second

type Options struct {
	// DataDir holds identity.json and the tailnet state; it must be private to the app.
	DataDir  string
	Name     string
	Platform string
	Network  tailnet.Network
	// HTTP reaches rift-server; nil uses the default client.
	HTTP *http.Client
}

type Node struct {
	url    string
	secret string
	nw     tailnet.Network
	srv    *http.Server
	disc   *discovery.Discoverer
	rt     http.RoundTripper
	ctx    context.Context
	cancel context.CancelFunc
}

func identityPath(dir string) string { return filepath.Join(dir, "identity.json") }

// Joined reports whether the app has joined before and can come online without a link.
func Joined(dataDir string) bool {
	_, err := os.Stat(identityPath(dataDir))
	return err == nil
}

// Start joins with link if given, otherwise comes back online with the saved identity.
func Start(ctx context.Context, o Options, link string) (*Node, error) {
	idPath := identityPath(o.DataDir)
	id, err := serverclient.LoadIdentity(idPath)
	joined := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	switch {
	case link != "" && joined:
		return nil, errors.New("这部手机已经加入过 Rift")
	case link == "" && !joined:
		return nil, ErrNotJoined
	}
	authKey := ""
	if link != "" {
		serverURL, code, err := serverclient.ParseJoinLink(link)
		if err != nil {
			return nil, err
		}
		if id, authKey, err = serverclient.Join(ctx, o.HTTP, serverURL, code); err != nil {
			return nil, joinError(serverURL, err)
		}
	}
	if err := o.Network.Up(ctx, authKey, o.Name); err != nil {
		return nil, fmt.Errorf("连接 tailnet 失败：%w", err)
	}
	client := serverclient.New(id, o.HTTP)
	if link != "" {
		reg := protocol.RegisterDeviceRequest{NodeID: o.Network.Self().NodeID, Name: o.Name, Platform: o.Platform}
		if err := client.Register(ctx, reg); err != nil {
			o.Network.Close()
			return nil, fmt.Errorf("向服务端登记失败：%w", err)
		}
		if err := serverclient.SaveIdentity(idPath, id); err != nil {
			o.Network.Close()
			return nil, err
		}
	}

	dir := devices.NewDirectory(nil)
	dialer := devices.Dialer{
		Dial: func(ctx context.Context, nodeID string, port int) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, dialTimeout)
			defer cancel()
			return o.Network.Dial(ctx, nodeID, port)
		},
		Token: client.Token,
	}
	rt := dialer.Transport()
	secret, err := newSecret()
	if err != nil {
		o.Network.Close()
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		o.Network.Close()
		return nil, fmt.Errorf("listen on loopback: %w", err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	n := &Node{
		url:    "http://" + ln.Addr().String(),
		secret: secret,
		nw:     o.Network,
		rt:     rt,
		ctx:    runCtx,
		cancel: cancel,
		disc: &discovery.Discoverer{Net: o.Network, Server: client, Dir: dir,
			Client: &http.Client{Transport: rt, Timeout: 30 * time.Second}},
	}
	n.srv = &http.Server{Handler: handler(secret, dir, devices.Proxy(dir, rt)), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = n.srv.Serve(ln) }()
	go n.disc.Run(runCtx)
	return n, nil
}

// joinError turns join failures into messages for the join screen; the server does not say whether a code was wrong, used or expired.
func joinError(serverURL string, err error) error {
	var se *serverclient.StatusError
	switch {
	case errors.As(err, &se) && se.Status == http.StatusUnauthorized:
		return errors.New("加入码无效或已过期（24 小时内有效，只能用一次），请在电脑上重新生成二维码")
	case errors.As(err, &se):
		return fmt.Errorf("服务端拒绝了加入：%s", se.Message)
	default:
		return fmt.Errorf("连不上服务端 %s，请确认手机能上网后重试", serverURL)
	}
}

func newSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate secret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// URL is the loopback address the app's screens talk to.
func (n *Node) URL() string { return n.url }

// Secret must accompany every loopback request as `Authorization: Local <secret>`.
func (n *Node) Secret() string { return n.secret }

// Resume drops pooled tailnet connections and refreshes the device list after the app returns to the foreground.
func (n *Node) Resume() {
	if c, ok := n.rt.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
	go n.disc.Refresh(n.ctx)
}

func (n *Node) Close() error {
	n.cancel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := n.srv.Shutdown(ctx)
	if cerr := n.nw.Close(); err == nil {
		err = cerr
	}
	return err
}

// handler only offers the device list and forwarding; other apps on the phone can reach the port, so every request needs the secret.
func handler(secret string, dir *devices.Directory, proxy http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, dir.List())
	})
	mux.Handle("/v1/devices/{id}/{rest...}", proxy)
	want := []byte("Local " + secret)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("Authorization"))
		if subtle.ConstantTimeCompare(got, want) != 1 {
			writeJSON(w, http.StatusUnauthorized, protocol.ErrorResponse{Error: "请求没有带上正确的密钥"})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v1/devices") {
			mux.ServeHTTP(w, r)
			return
		}
		writeJSON(w, http.StatusNotFound, protocol.ErrorResponse{Error: "手机上没有这个接口"})
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

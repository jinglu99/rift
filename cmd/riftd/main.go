package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"rift/internal/account"
	"rift/internal/agent"
	"rift/internal/agent/agy"
	"rift/internal/agent/claude"
	"rift/internal/agentinstall"
	"rift/internal/agenttools"
	"rift/internal/api"
	"rift/internal/auth"
	"rift/internal/boss"
	"rift/internal/deviceaddr"
	"rift/internal/devices"
	"rift/internal/devicesettings"
	"rift/internal/discovery"
	"rift/internal/envrun"
	"rift/internal/envvars"
	"rift/internal/extensions"
	"rift/internal/hub"
	"rift/internal/keepawake"
	"rift/internal/localsettings"
	"rift/internal/memory"
	"rift/internal/netproxy"
	"rift/internal/peerlink"
	"rift/internal/policy"
	"rift/internal/portmap"
	"rift/internal/projectmarks"
	"rift/internal/prompt"
	"rift/internal/protocol"
	"rift/internal/providers"
	"rift/internal/relay"
	"rift/internal/remoteagent"
	"rift/internal/serverclient"
	"rift/internal/service"
	"rift/internal/store"
	"rift/internal/sysload"
	"rift/internal/tailnet"
	"rift/internal/tasks"
	"rift/internal/terminal"
	"rift/internal/token"
	"rift/internal/update"
	"rift/internal/variant"
	"rift/internal/wake"
	"rift/internal/workdirs"
	"rift/internal/works"
)

// version is set by `make build` from the VERSION file.
var version = "dev"

// variantName is the edition this build is, set by make from RIFT_APP_VARIANT (decision 0156).
var variantName = ""

// updateURL is the releases page this build looks for newer versions on, set only by the release workflow; without it
// riftd never updates itself.
var updateURL = ""

// updateKey stands in for the built-in release key in integration tests; there is no way to change it at run time.
var updateKey = ""

// updateEvery shortens the time between looks at whether the device is idle, also only for integration tests.
var updateEvery = "1m"

// restartInto is how up asks to go on as the program that has just been put in this one's place, at that path.
type restartInto string

func (p restartInto) Error() string { return "restart into " + string(p) }

// closeLimit is how long up may take to close before the new program starts regardless. Closing waits for agents, and one
// can leave a process behind that never ends; a service manager would put an end to that, but none is stopping riftd here.
const closeLimit = 15 * time.Second

func main() {
	v, err := variant.Named(variantName)
	if err != nil {
		log.Fatal(err)
	}
	// Agents start this binary through a link of that name (decision 0180).
	if filepath.Base(os.Args[0]) == envrun.Name {
		os.Exit(envrun.Run(os.Args[1:], envrun.Options{TaskFile: os.Getenv(envrun.TaskFileEnv), Environ: os.Environ(),
			Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}))
	}
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "up":
		err := up(v, os.Args[2:])
		if next, ok := errors.AsType[restartInto](err); ok {
			err = goOnAs(string(next))
		}
		if err != nil {
			log.Fatal(err)
		}
	case "login":
		if err := loginCmd(v, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "workdir":
		if err := workdirCmd(v, os.Args[2:]); err != nil {
			log.Fatal(err)
		}
	case "service":
		if err := svc(v, os.Args[2:]); err != nil {
			log.Fatal(err)
		}
	case "mcp":
		if err := mcpCmd(v, os.Args[2:]); err != nil {
			log.Fatal(err)
		}
	case "code":
		if err := codeCmd(v, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "version":
		fmt.Println(version)
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: riftd up [--name 设备名] [--socket path] [--data-dir dir] [--dev-listen addr] [--no-tailnet] | riftd login <服务端地址> | riftd login <服务端地址>#<登录码> [--switch] [--name 设备名] [--data-dir dir] [--no-tailnet] | riftd workdir list|add <目录>|remove <目录> | riftd service install|uninstall [--name 设备名] [--dry-run] | riftd mcp [--socket path] | riftd code [--data-dir dir] | riftd version")
	os.Exit(2)
}

// remote is what exists only while the device is logged in.
type remote struct {
	dir       *devices.Directory
	proxy     http.Handler
	multi     *peerlink.MultiListener
	dialer    *peerlink.Dialer
	closeIdle func()
	// stream carries requests whose answer takes long and streams back, such as relayed model requests.
	stream http.RoundTripper
	// agents talks to other devices' /v1/remote-agent; no client timeout because polls are long-lived.
	agents *http.Client
	client *serverclient.Client
	// listed is whether dir says which devices there are.
	listed func() bool
}

// delegatedAgent reaches deviceID for a shared user through a rift-server delegation, failing unless the server vouches for it now.
func (rm *remote) delegatedAgent(ctx context.Context, deviceID string, kind protocol.AgentKind, userID string) (agent.Adapter, error) {
	serverPub, err := rm.client.Saved().Pubkey()
	if err != nil {
		return nil, err
	}
	d := &remoteagent.Delegation{User: userID, Agent: deviceID, ServerPubkey: serverPub, Fetch: rm.client.DelegationToken,
		Reach: func(dev protocol.AccessibleDevice) error {
			if _, err := rm.dialer.CheckPin(dev.DeviceID, dev.Pubkey); err != nil {
				return err
			}
			rm.dialer.AddDelegated(peerlink.Target{DeviceID: dev.DeviceID, Pubkey: dev.Pubkey, NodeID: dev.NodeID,
				TailnetOnline: dev.NodeID != "", RelayOnline: dev.RelayOnline})
			return nil
		}}
	if _, err := d.Token(ctx); err != nil {
		return nil, err
	}
	return &remoteagent.Adapter{Client: rm.agents, DeviceID: deviceID, Engine: kind, Delegation: d}, nil
}

// sessionHolder holds the remote half, which appears and disappears as the device logs in and out.
type sessionHolder struct{ cur atomic.Pointer[remote] }

func (s *sessionHolder) services() api.Joined {
	rm := s.cur.Load()
	if rm == nil {
		return api.Joined{}
	}
	return api.Joined{Devices: rm.dir, Proxy: rm.proxy}
}

func (s *sessionHolder) listed() bool {
	rm := s.cur.Load()
	return rm != nil && rm.listed()
}

// ports is how port mappings reach other devices; empty while logged out.
func (s *sessionHolder) ports() api.PortReach {
	rm := s.cur.Load()
	if rm == nil {
		return api.PortReach{}
	}
	return api.PortReach{Devices: rm.dir, Dial: portmap.DialVia(rm.agents.Transport)}
}

// portOf is the port in a listen address, 0 when there is none.
func portOf(addr string) int {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(p)
	return n
}

func platform() string { return runtime.GOOS + "/" + runtime.GOARCH }

// loginCmd logs in through the running riftd if there is one, otherwise on its own so an installer can log in first
// and register the background service afterwards. It always logs in as a server (decision 0061).
func loginCmd(v variant.Variant, args []string) error {
	fs := flag.NewFlagSet("login", flag.ExitOnError)
	home, _ := os.UserHomeDir()
	socket := fs.String("socket", filepath.Join(home, v.DataDir, "riftd.sock"), "local socket of a running riftd")
	dataDir := fs.String("data-dir", filepath.Join(home, v.DataDir), "where the task database and config live")
	host, _ := os.Hostname()
	name := fs.String("name", host, "device name shown to you on other devices")
	confirm := fs.Bool("switch", false, "log in as another account than last time, clearing this device's task history")
	noTailnet := fs.Bool("no-tailnet", false, "do not join tailnet; use server relay only")
	newNetwork := networkFlag(fs)
	var target string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		target, args = args[0], args[1:]
	}
	_ = fs.Parse(args)
	if target == "" && fs.NArg() > 0 {
		target = fs.Arg(0)
	}
	if target == "" {
		usage()
	}
	req := protocol.LocalLoginRequest{Kind: protocol.KindServer, ConfirmSwitch: *confirm}
	if strings.Contains(target, "#") {
		req.CodeLink = target
	} else {
		p := prompt.Terminal()
		srv, err := serverclient.CheckServerURL(target)
		if err != nil {
			return err
		}
		req.ServerURL = srv
		if req.Login, err = p.Ask("登录名："); err != nil {
			return err
		}
		if req.Password, err = p.Secret("密码："); err != nil {
			return err
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	st, err := loginViaSocket(ctx, *socket, req)
	if errors.Is(err, errNoRiftd) {
		st, err = loginAlone(ctx, *dataDir, *name, *noTailnet, newNetwork, req)
	}
	var e *account.Error
	if errors.As(err, &e) && e.SwitchFrom != "" {
		return fmt.Errorf("这台设备上次登录的是 %s，换账号会清空本机的任务记录；确认要换的话加上 --switch 重新运行", e.SwitchFrom)
	}
	if err != nil {
		return fmt.Errorf("登录失败：%w", err)
	}
	fmt.Printf("已登录 %s，设备名 %s\n", st.Account.Login, *name)
	return nil
}

var errNoRiftd = errors.New("riftd is not running")

// agentTools points agents at this binary's mcp subcommand; without a usable path they simply run without Rift's tools.
func agentTools(socket string) *tasks.AgentTools {
	exe, err := os.Executable()
	if err != nil {
		log.Printf("agent tools off: %v", err)
		return nil
	}
	abs, err := filepath.Abs(socket)
	if err != nil {
		log.Printf("agent tools off: %v", err)
		return nil
	}
	return &tasks.AgentTools{Command: exe, Socket: abs}
}

// codeCmd prints this device's check code, for a server without a screen of its own; it asks no one, riftd included.
func codeCmd(v variant.Variant, args []string) error {
	fs := flag.NewFlagSet("code", flag.ExitOnError)
	home, _ := os.UserHomeDir()
	dataDir := fs.String("data-dir", filepath.Join(home, v.DataDir), "where the device key lives")
	_ = fs.Parse(args)
	key, err := peerlink.LoadKey(filepath.Join(*dataDir, "device.key"))
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("这台设备还没有登录过，没有核对码")
	}
	if err != nil {
		return err
	}
	fmt.Println(envvars.Code(token.KeyHash(key.Public().(ed25519.PublicKey))))
	return nil
}

// mcpCmd is the MCP server an agent starts over stdio; it reaches riftd through the local socket with its task's token.
func mcpCmd(v variant.Variant, args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	home, _ := os.UserHomeDir()
	socket := fs.String("socket", filepath.Join(home, v.DataDir, "riftd.sock"), "local socket of the running riftd")
	only := fs.String("only", "", "offer just these tools, separated by commas")
	remember := fs.Bool("memory", false, "offer the memory tools")
	hub := fs.String("hub", "", "offer these tools to reach other tasks, separated by commas")
	_ = fs.Parse(args)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	tok := os.Getenv(agenttools.TokenEnv)
	tools := agenttools.Tools{Publish: agenttools.SocketPublisher(*socket, tok), EnvRefs: agenttools.SocketEnvRefs(*socket, tok), Only: *only}
	if *remember {
		tools.Memory = agenttools.SocketMemory(*socket, tok)
	}
	if *hub != "" {
		tools.Hub, tools.HubTools, tools.View = agenttools.SocketHub(*socket, tok), *hub, agenttools.SocketViewer(*socket, tok)
	}
	if err := agenttools.Serve(ctx, os.Stdin, os.Stdout, tools); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

func loginViaSocket(ctx context.Context, socket string, req protocol.LocalLoginRequest) (protocol.LocalAccount, error) {
	hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	}}, Timeout: 3 * time.Minute}
	body, _ := json.Marshal(req)
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://riftd/v1/login", bytes.NewReader(body))
	if err != nil {
		return protocol.LocalAccount{}, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(hreq)
	if err != nil {
		return protocol.LocalAccount{}, errNoRiftd
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		var e protocol.SwitchAccountResponse
		_ = json.Unmarshal(raw, &e)
		return protocol.LocalAccount{}, &account.Error{Status: resp.StatusCode, Msg: e.Error, SwitchFrom: e.SwitchFrom}
	}
	var st protocol.LocalAccount
	if err := json.Unmarshal(raw, &st); err != nil || st.Account == nil {
		return protocol.LocalAccount{}, fmt.Errorf("riftd 返回的登录状态无法解析")
	}
	return st, nil
}

func loginAlone(ctx context.Context, dataDir, name string, noTailnet bool, newNetwork func(string) tailnet.Network, req protocol.LocalLoginRequest) (protocol.LocalAccount, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return protocol.LocalAccount{}, fmt.Errorf("create data dir: %w", err)
	}
	keepPrivate(dataDir)
	st, err := store.Open(ctx, filepath.Join(dataDir, "riftd.db"))
	if err != nil {
		return protocol.LocalAccount{}, err
	}
	defer st.Close()
	mem, err := memory.Open(ctx, filepath.Join(dataDir, "memory.db"))
	if err != nil {
		return protocol.LocalAccount{}, err
	}
	defer mem.Close()
	home, _ := os.UserHomeDir()
	m, err := account.Open(ctx, account.Options{DataDir: dataDir, Name: name, Platform: platform(), Kind: protocol.KindServer,
		Home: home, NewNetwork: newNetwork, NoTailnet: noTailnet, NoRelayListen: true,
		Switch: func(ctx context.Context) error { return errors.Join(st.DeleteAll(ctx), mem.DeleteAll(ctx)) }})
	if err != nil {
		return protocol.LocalAccount{}, err
	}
	defer m.Close()
	if err := m.Login(ctx, req); err != nil {
		return protocol.LocalAccount{}, err
	}
	return m.Status(), nil
}

func up(v variant.Variant, args []string) error {
	fs := flag.NewFlagSet("up", flag.ExitOnError)
	home, _ := os.UserHomeDir()
	socket := fs.String("socket", filepath.Join(home, v.DataDir, "riftd.sock"), "local socket for the desktop app")
	devListen := fs.String("dev-listen", "", "also serve the API on this TCP address as the local owner (development only)")
	dataDir := fs.String("data-dir", filepath.Join(home, v.DataDir), "where the task database and config live")
	host, _ := os.Hostname()
	name := fs.String("name", host, "device name shown to you on other devices")
	noTailnet := fs.Bool("no-tailnet", false, "do not join tailnet; use server relay only")
	newNetwork := networkFlag(fs)
	refresh := refreshFlag(fs)
	readWait := readWaitFlag(fs)
	installOpts := installFlag(fs)
	_ = fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	keepPrivate(*dataDir)
	st, err := store.Open(ctx, filepath.Join(*dataDir, "riftd.db"))
	if err != nil {
		return err
	}
	defer st.Close()
	wd, err := workdirs.Open(filepath.Join(*dataDir, "config.json"))
	if err != nil {
		return err
	}
	var (
		sess sessionHolder
		acct atomic.Pointer[account.Manager]
	)
	trust := func() (auth.Trust, bool) {
		if m := acct.Load(); m != nil {
			return m.Trust()
		}
		return auth.Trust{}, false
	}
	kept := localsettings.NewStore(filepath.Join(*dataDir, "local-settings.json"))
	provSvc := &providers.Service{Local: kept, LocalSecrets: providers.NewSecrets(filepath.Join(*dataDir, "local-provider-secrets.json")), Secrets: providers.NewSecrets(filepath.Join(*dataDir, "provider-secrets.json")), Prober: providers.NewProber(),
		Account: func() (providers.Backend, string, []string, bool) {
			m := acct.Load()
			if m == nil {
				return nil, "", nil, false
			}
			s := m.Session()
			if s == nil {
				return nil, "", nil, false
			}
			var own []string
			if rm := sess.cur.Load(); rm != nil {
				for _, d := range rm.dir.List() {
					if d.Mine && d.Kind != protocol.KindPhone {
						own = append(own, d.Info.DeviceID)
					}
				}
			}
			return s.Client, s.Client.Saved().DeviceID, own, true
		}}
	keyRecord, err := providers.OpenKeySync(filepath.Join(*dataDir, "provider-key-sync.json"))
	if err != nil {
		return err
	}
	provSvc.KeySync = keyRecord
	provSvc.Devices = func() []protocol.Device {
		if rm := sess.cur.Load(); rm != nil {
			return rm.dir.List()
		}
		return nil
	}
	provSvc.Dial = func() http.RoundTripper {
		if rm := sess.cur.Load(); rm != nil {
			return rm.stream
		}
		return nil
	}
	envSvc := &envvars.Service{Store: envvars.NewStore(filepath.Join(*dataDir, "env-vars.json")), Devices: provSvc.Devices, Dial: provSvc.Dial, Secret: memory.Secret,
		Later: func(d time.Duration, run func()) {
			time.AfterFunc(d, func() {
				if ctx.Err() == nil {
					run()
				}
			})
		},
		Account: func() (envvars.Backend, string, bool) {
			if m := acct.Load(); m != nil {
				if s := m.Session(); s != nil {
					return s.Client, s.Client.Saved().DeviceID, true
				}
			}
			return nil, "", false
		},
		SelfKey: func() string {
			if m := acct.Load(); m != nil {
				if s := m.Session(); s != nil {
					return token.KeyHash(s.Key.Public().(ed25519.PublicKey))
				}
			}
			return ""
		},
		DeviceKey: func(deviceID string) (string, error) {
			rm := sess.cur.Load()
			if rm == nil {
				return "", errors.New("not connected")
			}
			pub, err := rm.dialer.PeerKey(deviceID)
			if err != nil {
				return "", err
			}
			return token.KeyHash(pub), nil
		}}
	// The device's own settings are the same whoever asks, over the local socket or from another device (decision 0116).
	devSettings, err := devicesettings.Open(filepath.Join(*dataDir, "device-settings.json"))
	if err != nil {
		return err
	}
	devSettings.CanKeepAwake = keepawake.Supported(runtime.GOOS)
	provSvc.Settings, provSvc.Proxies = devSettings, devSettings
	wayOut, err := netproxy.Open(devSettings.Proxy)
	if err != nil {
		return err
	}
	defer wayOut.Close()
	// Claude Code prefers the proxies in the user's settings.json to those in its environment.
	withSettings := func(kind protocol.AgentKind, env []string) []string {
		if kind == protocol.AgentClaudeCode {
			return append(slices.Clone(env), claude.SettingsProxies(home)...)
		}
		return env
	}
	agentProxy := func(kind protocol.AgentKind, env []string) ([]string, func()) {
		return wayOut.For(kind, withSettings(kind, env))
	}
	loginProxy := func(kind protocol.AgentKind, env []string) (vars, args []string, release func(), err error) {
		vars, end := agentProxy(kind, env)
		if kind != protocol.AgentClaudeCode {
			return vars, nil, end, nil
		}
		args, cleanup, err := claude.LoginSettings(vars)
		return vars, args, func() { end(); cleanup() }, err
	}
	agentEnv := func(ctx context.Context, kind protocol.AgentKind) ([]string, error) {
		env, err := agent.PrepareEnv(ctx, agent.EnvInitRequest{Agent: kind, Dir: home, DeviceScript: wd.DeviceAgentEnv().Agents[kind]})
		if env == nil {
			env = os.Environ()
		}
		return withSettings(kind, env), err
	}
	provSvc.StartEnv = func(ctx context.Context) []string {
		// Kept for the requests after this one, so not cut short with it.
		env, err := agentEnv(context.WithoutCancel(ctx), protocol.AgentClaudeCode)
		if err != nil {
			log.Printf("providers: startup environment for a request outside a task: %v", err)
		}
		return env
	}
	provSvc.DeviceName = func(deviceID string) string {
		if rm := sess.cur.Load(); rm != nil {
			if d, ok := rm.dir.Get(deviceID); ok {
				return d.Info.Name
			}
		}
		return ""
	}
	entry, err := provSvc.OpenEntry()
	if err != nil {
		return err
	}
	defer entry.Close()
	extSvc := extensions.Service{Provider: extensions.Provider{Lib: extensions.Open(filepath.Join(*dataDir, "extensions")),
		Settings: devSettings, Home: home},
		Fetch: func(ctx context.Context, deviceID, id string) (protocol.ExtensionExport, string, error) {
			rm := sess.cur.Load()
			if rm == nil {
				return protocol.ExtensionExport{}, "", extensions.ErrNoDevice
			}
			ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
			return extensions.Remote{Device: rm.dir.Get, Client: rm.agents}.Fetch(ctx, deviceID, id)
		}}
	cc := claude.New()
	cc.Proxy = func(env []string) ([]string, func()) { return agentProxy(protocol.AgentClaudeCode, env) }
	cc.Startup = func() string { return wd.DeviceAgentEnv().Agents[protocol.AgentClaudeCode] }
	// The slash-command probe loads what the owner's own tasks load.
	probeExtensions := func(kind protocol.AgentKind) func(context.Context) *agent.Extensions {
		return func(ctx context.Context) *agent.Extensions {
			x, err := extSvc.ForTask(ctx, kind, !agent.SharedUser(ctx))
			if err != nil {
				return nil
			}
			return x
		}
	}
	cc.Extensions = probeExtensions(protocol.AgentClaudeCode)
	ag := agy.New()
	ag.Proxy = func(env []string) ([]string, func()) { return agentProxy(protocol.AgentAntigravity, env) }
	ag.Extensions = probeExtensions(protocol.AgentAntigravity)
	iopt := installOpts()
	ag.Unsupported = iopt.Unsupported
	adapters := []agent.Adapter{cc, ag}
	forgetDetect := func(protocol.AgentKind) {
		for _, a := range adapters {
			if f, ok := a.(agent.DetectForgetter); ok {
				f.ForgetDetect()
			}
		}
	}
	iopt.OnDone = forgetDetect
	installer := agentinstall.New(iopt)
	defer installer.Close()
	agentHost := remoteagent.NewHost(remoteagent.HostOptions{DataDir: *dataDir, Home: home, FilesDir: v.FilesDir, Adapters: adapters,
		// Whoever borrows this device's agent gets neither the owner's library nor what the agents installed here.
		Extensions: func(context.Context) *agent.Extensions { return extensions.HostOnly(home) },
		PrepareEnv: func(ctx context.Context, kind protocol.AgentKind, dir string) ([]string, error) {
			return agent.PrepareEnv(ctx, agent.EnvInitRequest{
				Agent:        kind,
				Dir:          dir,
				DeviceScript: wd.DeviceAgentEnv().Agents[kind],
			})
		}})
	defer agentHost.Close()
	selfID := func() string {
		if m := acct.Load(); m != nil {
			if s := m.Session(); s != nil {
				return s.Client.Saved().DeviceID
			}
		}
		return ""
	}
	memStore, err := memory.Open(ctx, filepath.Join(*dataDir, "memory.db"))
	if err != nil {
		return err
	}
	defer memStore.Close()
	memSvc := &memory.Service{Store: memStore, Self: selfID, Known: envSvc.AllValues, Home: home,
		Devices: provSvc.Devices, Dial: provSvc.Dial, SelfKey: envSvc.SelfKey, DeviceKey: envSvc.DeviceKey}
	if memSvc.Kept, err = memory.OpenPlaces(filepath.Join(*dataDir, "memory-places.json")); err != nil {
		return err
	}
	memSvc.Nudge = func() { memSvc.Sync(ctx) }
	bosses, err := boss.Open(filepath.Join(*dataDir, "categories.json"))
	if err != nil {
		return err
	}
	bosses.Self = selfID
	memSvc.Categories = func() []string {
		var ids []string
		for _, c := range bosses.List() {
			ids = append(ids, c.ID)
		}
		return ids
	}
	marks, err := projectmarks.Open(filepath.Join(*dataDir, "project-marks.json"))
	if err != nil {
		return err
	}
	marks.Self = selfID
	catSync := &boss.Syncer{Store: bosses, Self: selfID, Devices: provSvc.Devices, Dial: provSvc.Dial}
	bosses.Nudge = func() { catSync.Sync(ctx) }
	// Logged in and listed on rift-server, this device goes by the name it has there (decision 0109).
	selfName := func() string {
		if rm := sess.cur.Load(); rm != nil {
			if n := rm.dir.SelfName(); n != "" {
				return n
			}
		}
		return *name
	}
	hubTools := &hub.Tools{Home: home, Library: extSvc.List, Scan: extSvc.Scan, Host: devSettings.HostAllowed, Own: devSettings.OwnTools}
	agentProcs := &auth.Processes{}
	// One that cannot be read must not keep riftd from starting: the works say so themselves.
	together, err := works.Open(filepath.Join(*dataDir, "works.json"))
	if err != nil {
		return err
	}
	terms := terminal.New(terminal.Options{})
	defer terms.Close()
	tm, err := tasks.New(ctx, tasks.Options{Guard: policy.NewGuard(home, *dataDir), AgentProcess: agentProcs.Track, Bosses: bosses, Works: together, Marks: marks, Store: st, Workdirs: wd, Adapters: adapters, DataDir: *dataDir, AgentTools: agentTools(*socket), ChatRoot: filepath.Join(home, v.FilesDir, "chats"),
		Extensions: extSvc.Provider,
		EnvVars:    envSvc,
		Keys: func() (map[string]string, error) {
			keys, err := provSvc.KeyNames(ctx)
			vars, verr := envSvc.AllValues()
			for v, name := range vars {
				if _, ok := keys[v]; !ok {
					keys[v] = "环境变量「" + name + "」的值"
				}
			}
			return keys, errors.Join(err, verr)
		},
		Memory: memSvc,
		// Where memories belong follows from the projects here and whose they are.
		ProjectsMoved: func() { memSvc.Sync(ctx) },
		MemoryOn:      devSettings.Memory,
		Online:        wake.Online,
		WorktreeRoot:  filepath.Join(home, v.FilesDir, "worktrees"),
		GroupRoot:     filepath.Join(home, v.FilesDir, "projects"),
		Home:          home,
		Shared: func(uid string) ([]string, bool) {
			t, ok := trust()
			sh, shared := t.Shares[uid]
			return sh.Workdirs, ok && shared && !t.Disabled[uid]
		},
		SelfDeviceID: selfID,
		ReadWait:     *readWait,
		ReadEvery:    *readWait / 5,
		Peers:        &hub.Peers{Self: selfID, Devices: provSvc.Devices, Listed: sess.listed, Dial: provSvc.Dial},
		Tools:        hubTools.List,
		Terminals:    terms,
		CopyExtension: func(ctx context.Context, device, id string) (string, error) {
			got, err := extSvc.ImportFromDevice(ctx, device, []string{id})
			if err != nil || len(got) == 0 {
				return "", err
			}
			return got[0].Name, nil
		},
		DeviceName: func(id string) string {
			if id == selfID() {
				return selfName()
			}
			for _, d := range provSvc.Devices() {
				if d.Info.DeviceID == id {
					return d.Info.Name
				}
			}
			return ""
		},
		Provider: func(ctx context.Context, taskID, id string, env []string) (tasks.ProviderRoute, error) {
			l, err := provSvc.Launch(ctx, taskID, id, withSettings(protocol.AgentClaudeCode, env))
			return tasks.ProviderRoute{Protocols: l.Provider.Protocols, Host: protocol.HostOf(l.Provider.BaseURL), ViaDeviceID: l.ViaDeviceID, Env: l.Env, Switch: l.Switch, Release: l.Release}, err
		},
		Providers: func(ctx context.Context) ([]protocol.ProviderConfig, error) {
			v, err := provSvc.List(ctx)
			var out []protocol.ProviderConfig
			for _, p := range v.Providers {
				out = append(out, p.Provider)
			}
			return out, err
		},
		RemoteAgent: func(ctx context.Context, deviceID string, kind protocol.AgentKind, onBehalfOf string) (agent.Adapter, error) {
			rm := sess.cur.Load()
			if rm == nil {
				return nil, errors.New("这台设备还没有登录，不能使用其他设备上的 Agent")
			}
			if onBehalfOf != "" {
				return rm.delegatedAgent(ctx, deviceID, kind, onBehalfOf)
			}
			dev, ok := rm.dir.Get(deviceID)
			switch {
			case !ok:
				return nil, errors.New("找不到这台 Agent 设备，或者你不能使用它")
			case !dev.Online:
				return nil, errors.New("Agent 设备现在离线，请稍后再试或改用本机的 Agent")
			case dev.Error != "":
				return nil, errors.New(dev.Error)
			}
			return &remoteagent.Adapter{Client: rm.agents, DeviceID: deviceID, Engine: kind}, nil
		}})
	if err != nil {
		return err
	}
	defer tm.Close()
	bosses.Changed = func() {
		tm.BossesChanged(ctx)
		// A project may have been given to a boss this device had not heard of.
		tm.FollowProjects()
	}
	markSync := &projectmarks.Syncer{Store: marks, Self: selfID, Devices: provSvc.Devices, Dial: provSvc.Dial, Asks: tm.PutWith, Answer: tm.MarkKeysAt}
	marks.Nudge, marks.Changed = func() { markSync.Sync(ctx) }, tm.ProjectsSaid
	go tm.FollowProjects()
	provSvc.MayRelay, provSvc.MayAsk = tm.MayRelay, tm.MayAsk
	memSvc.Stand, memSvc.Here = tm.MemoryStand, tm.MemoriesHere
	// The loopback entry ends a task's process when its model requests can no longer go the way they started.
	provSvc.EndTask = func(taskID, why string) {
		if err := tm.RelayFailed(context.Background(), taskID, why); err != nil && !errors.Is(err, tasks.ErrNotRunning) {
			log.Printf("没能结束任务 %s 的进程：%v", taskID, err)
		}
	}
	extSvc.Changed = tm.ForgetCommands
	portMaps := portmap.NewMapper()
	defer portMaps.CloseAll()
	ports := portmap.NewHost(func(port int) bool {
		return portMaps.Owns(port) || port == portOf(*devListen)
	})
	defer ports.CloseAll()
	grants, err := portmap.OpenGrants(filepath.Join(*dataDir, "port-grants.json"), time.Now)
	if err != nil {
		return err
	}
	// keepGrants ends what is open to people keep says no to.
	keepGrants := func(keep func(userID string) bool) {
		if err := grants.Keep(func(g protocol.PortGrant) bool { return keep(g.UserID) }); err != nil {
			log.Printf("没能收回开放的网页：%v", err)
		}
		ports.CloseUnless(func(user string, _ int) bool { return user == "" || keep(user) })
	}
	sharedWith := func() map[string]string {
		t, _ := trust()
		out := map[string]string{}
		for id, sh := range t.Shares {
			if !t.Disabled[id] {
				out[id] = sh.Name
			}
		}
		return out
	}
	awake := keepawake.New(ctx, devSettings.KeepAwake, keepawake.Caffeinate)
	awake.Follow()
	devSettings.Changed = func() {
		tm.ForgetCommands()
		awake.Follow()
		if !devSettings.RemotePorts() {
			ports.CloseAll()
		}
	}

	provSvc.SelfName = selfName
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find my own program: %w", err)
	}
	if err := envrun.Install(tasks.EnvBinDir(*dataDir), self); err != nil {
		log.Printf("没能准备 rift-env，任务里用不了环境变量：%v", err)
	}
	// How riftd was installed only changes with a restart: registering the service starts it afresh.
	installed := service.Info(v, runtime.GOOS, home, self)
	var restarting atomic.Bool
	updates, err := newUpdates(installed.ManagedBy, filepath.Join(*dataDir, "update"), update.InstallOptions{
		Program: self,
		Busy: func() (protocol.UpdateBusy, error) {
			b, err := tm.Busy(ctx)
			b.Hosted, b.Relays, b.Installs, b.Terminals = agentHost.Running(), provSvc.Relaying(), installer.Running(), terms.Running()
			return b, err
		},
		Hold: tm.Cleaning,
		Auto: devSettings.AutoUpdate,
		Restart: func() {
			// Whoever asked for it over the API still gets an answer.
			time.AfterFunc(time.Second, func() {
				restarting.Store(true)
				time.AfterFunc(closeLimit, func() {
					log.Printf("%s 内没能全部关闭，直接启动新版本", closeLimit)
					log.Fatal(goOnAs(self))
				})
				stop()
			})
		},
	})
	if err != nil {
		return err
	}
	// Remotely the directory is what tells the account's own computers from everything else (decision 0107).
	remoteSvc := api.Services{Tasks: tm, Workdirs: wd, Terminals: terms, Remote: true, Categories: catSync, ProjectMarks: markSync, RemoteAgent: agentHost.Handler(), Providers: provSvc, EnvVars: envSvc, Memories: memSvc,
		Installer: installer, LoginDone: forgetDetect, LoginProxy: loginProxy, AgentEnv: agentEnv, Joined: sess.services, Extensions: extSvc, DeviceSettings: devSettings, Ports: ports,
		PortGrants: grants, SharedWith: sharedWith, Updates: updates}
	sampler := sysload.New(*dataDir)
	info := func(r *http.Request) protocol.Info {
		in := protocol.Info{
			Name:            *name,
			Owner:           os.Getenv("USER"),
			Platform:        platform(),
			RiftdVersion:    version,
			ProviderSharing: true,
			Hub:             true,
			BossAsks:        true,
			TodoAsks:        true,
			Cleans:          true,
			CutNotes:        true,
			Steers:          true,
			ModelLimits:     true,
			TellsAskers:     true,
			TellsProjects:   true,
			MakesProjects:   true,
			SwitchesAgent:   true,
			Queues:          true,
			SharesProjects:  true,
			Settles:         true,
			ClearsTodos:     true,
			SharesMemories:  true,
			MovesTodos:      true,
			RefersTodos:     true,
			HandsTodos:      true,
			EditsRules:      true,
			TellsWork:       true,
			Merges:          true,
			HearsCleaned:    true,
			KeepsWorks:      true,
			Protocol:        protocol.MinVersion,
			ProtocolLatest:  protocol.Version,
			Workdirs:        wd.All(),
			Load:            load(r.Context(), tm, sampler),
			Service:         installed,
		}
		in.Name = selfName()
		var tailnetIPs []netip.Addr
		if m := acct.Load(); m != nil {
			if s := m.Session(); s != nil {
				saved := s.Client.Saved()
				in.DeviceID = saved.DeviceID
				in.ServerURL = saved.ServerURL
				in.Owner = saved.Account.DisplayName
				if in.Owner == "" {
					in.Owner = saved.Account.Login
				}
				// Its tailnet addresses exist only while the tailnet is up; the other ones are read from the interfaces each time,
				// since a VPN may have come or gone (decision 0121).
				if nw := s.Network(); nw != nil {
					tailnetIPs = nw.Self().IPs
				}
			}
		}
		in.Addresses = deviceaddr.Local(tailnetIPs)
		for _, a := range adapters {
			found := a.Detect(r.Context())
			if card := agent.CardOf(a); card.Name != "" {
				found.Card = &card
			}
			in.Agents = append(in.Agents, found)
		}
		return in
	}
	m, err := account.Open(ctx, account.Options{
		DataDir: *dataDir, Name: *name, Platform: platform(), Kind: protocol.KindComputer, Home: home,
		NewNetwork: newNetwork, NoTailnet: *noTailnet, Refresh: *refresh,
		Switch: func(ctx context.Context) error {
			return errors.Join(tm.Purge(ctx), provSvc.Forget(), envSvc.Forget(), memSvc.Forget(ctx), bosses.Forget(), marks.Forget())
		},
		OnTailnetUp: func(nw tailnet.Network) {
			rm := sess.cur.Load()
			if rm == nil {
				return
			}
			if rm.multi != nil {
				if ln, err := nw.Listen(protocol.Port); err == nil {
					rm.multi.Add(ln)
				} else {
					log.Printf("监听 tailnet 失败：%v", err)
				}
			}
			if rm.dialer != nil {
				rm.dialer.ResetCooldowns()
				rm.dialer.CloseAllRelayConns()
			}
			if rm.closeIdle != nil {
				rm.closeIdle()
			}
		},
		Renamed: func(deviceID, name string) {
			if rm := sess.cur.Load(); rm != nil {
				rm.dir.Rename(deviceID, name)
			}
		},
		Stopped: func(bool) {
			sess.cur.Store(nil)
			portMaps.CloseAll()
			ports.CloseAll()
			keepGrants(func(string) bool { return false })
			// Keys belong to the account that typed them in; logout and removal drop them with the login.
			if err := provSvc.Forget(); err != nil {
				log.Printf("清除模型供应商密钥失败：%v", err)
			}
			if err := envSvc.Forget(); err != nil {
				log.Printf("清除环境变量失败：%v", err)
			}
			tm.InterruptOthers(context.Background(), func(string) bool { return true })
			agentHost.Revalidate(func(string, string, bool) bool { return false })
		},
		TrustChanged: func(_, now protocol.Trust) {
			keep := map[string]bool{}
			for _, sh := range now.Shares {
				keep[sh.UserID] = true
			}
			for _, id := range now.DisabledUsers {
				delete(keep, id)
			}
			tm.InterruptOthers(context.Background(), func(uid string) bool { return !keep[uid] })
			keepGrants(func(uid string) bool { return keep[uid] })
			delegated := map[string]bool{}
			for _, g := range now.Delegations {
				delegated[auth.DelegationKey(g.UserID, g.ExecDeviceID)] = true
			}
			disabled := map[string]bool{}
			for _, id := range now.DisabledUsers {
				disabled[id] = true
			}
			agentHost.Revalidate(func(uid, device string, viaDelegation bool) bool {
				if viaDelegation && !delegated[auth.DelegationKey(uid, device)] {
					return false
				}
				return uid == now.OwnerID && !disabled[uid] || keep[uid]
			})
		},
		Start: func(s *account.Session) error {
			return serveRemote(ctx, s, &sess, trust, info, remoteSvc, *refresh)
		},
	})
	if err != nil {
		return err
	}
	acct.Store(m)
	defer m.Close()
	// Before the account goes: a task that uses another device would otherwise fail for want of it, instead of being cut
	// off by the restart.
	defer tm.Close()

	localSvc := &localsettings.Service{Store: kept, ImportProviders: provSvc.Import, Account: func() (localsettings.AccountPrefs, bool) {
		if s := m.Session(); s != nil {
			return s.Client, true
		}
		return nil, false
	}}
	svc := api.Services{Tasks: tm, Workdirs: wd, Terminals: terms, Joined: sess.services, Account: m, LocalSettings: localSvc, Providers: provSvc, EnvVars: envSvc, Memories: memSvc, Installer: installer, LoginDone: forgetDetect, LoginProxy: loginProxy, AgentEnv: agentEnv,
		Extensions: extSvc, DeviceSettings: devSettings, PortMaps: portMaps, PortReach: sess.ports,
		PortGrants: grants, SharedWith: sharedWith, Updates: updates}
	local := auth.LocalFrom(agentProcs, api.Handler(info, svc))

	if err := os.MkdirAll(filepath.Dir(*socket), 0o700); err != nil {
		return fmt.Errorf("create socket dir: %w", err)
	}
	_ = os.Remove(*socket)
	ln, err := net.Listen("unix", *socket)
	if err != nil {
		return fmt.Errorf("listen %s: %w", *socket, err)
	}
	if err := os.Chmod(*socket, 0o600); err != nil {
		return fmt.Errorf("chmod socket: %w", err)
	}
	go serve(ctx, ln, local)
	log.Printf("riftd %s listening on %s", version, *socket)
	go updates.Run(ctx)

	if *devListen != "" {
		dl, err := net.Listen("tcp", *devListen)
		if err != nil {
			return fmt.Errorf("listen %s: %w", *devListen, err)
		}
		go serve(ctx, dl, local)
		log.Printf("dev API on http://%s", *devListen)
	}
	<-ctx.Done()
	if restarting.Load() {
		return restartInto(self)
	}
	return nil
}

// goOnAs replaces this process with the program now at path. The service manager sees neither an end nor a start, so it
// does not matter which one it is or how it was told to restart riftd.
func goOnAs(path string) error {
	// Only returns when it fails; the service manager then starts the new program.
	return fmt.Errorf("start the new version: %w", syscall.Exec(path, os.Args, os.Environ()))
}

// serveRemote starts discovery and the mutual-TLS-1.3 listener (tailnet + relay) for a session; every remote request goes through auth.Remote.
// Once ctx is done it takes no more of them, while the session still reaches other devices.
func serveRemote(ctx context.Context, s *account.Session, sess *sessionHolder, trust func() (auth.Trust, bool), info api.InfoFunc, svc api.Services, heartbeat time.Duration) error {
	multi := peerlink.NewMultiListener()
	if nw := s.Network(); nw != nil {
		ln, err := nw.Listen(protocol.Port)
		if err != nil {
			_ = multi.Close()
			return fmt.Errorf("listen on tailnet: %w", err)
		}
		multi.Add(ln)
	}
	if s.Relay != nil {
		multi.Add(s.Relay)
	}
	tlsLn := peerlink.NewTLSListener(multi, peerlink.ServerTLS(s.Key, nil))

	saved := s.Client.Saved()
	var rt http.RoundTripper
	closeIdle := func() {
		if c, ok := rt.(interface{ CloseIdleConnections() }); ok {
			c.CloseIdleConnections()
		}
	}
	dialer := peerlink.NewDialer(peerlink.DialerOptions{
		Key:  s.Key,
		Pins: s.Pins,
		DialTailnet: func(ctx context.Context, nodeID string, port int) (net.Conn, error) {
			nw := s.Network()
			if nw == nil {
				return nil, errors.New("tailnet 未连接")
			}
			return nw.Dial(ctx, nodeID, port)
		},
		DialRelay: func(ctx context.Context, deviceID string) (net.Conn, error) {
			if !s.ServerInfo().Relay {
				return nil, errors.New("服务端未开启中转")
			}
			return relay.Dial(ctx, s.Client.HTTP(), saved.ServerURL, saved.DeviceCredential, deviceID)
		},
		OnSwitchToDirect: func(string) { closeIdle() },
	})
	rt = dialer.Transport(s.Client.Token)

	rm := &remote{dir: devices.NewDirectory(nil), multi: multi, dialer: dialer, closeIdle: closeIdle, agents: &http.Client{Transport: rt}, client: s.Client,
		stream: dialer.StreamTransport(s.Client.Token)}
	rm.proxy = devices.Proxy(rm.dir, rt, s.Client.CreateDelegation)

	cfg := auth.RemoteConfig{
		WhoIs: func(ctx context.Context, addr string) (tailnet.Peer, error) {
			nw := s.Network()
			if nw == nil {
				return tailnet.Peer{}, errors.New("tailnet 未连接")
			}
			return nw.WhoIs(ctx, addr)
		},
		Trust: trust,
	}
	srv := &http.Server{Handler: auth.Remote(cfg, api.Handler(info, svc)), ConnContext: peerlink.ConnContext, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		select {
		case <-ctx.Done():
		case <-s.Ctx.Done():
		}
		_ = srv.Close()
		_ = multi.Close()
	}()
	go func() {
		if err := srv.Serve(tlsLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Print(err)
		}
	}()

	d := &discovery.Discoverer{
		SelfDeviceID: saved.DeviceID,
		Net:          s.Network,
		ServerCapabilities: func() (bool, bool) {
			return s.ServerInfo().Tailnet, s.TryDirect()
		},
		Changes:   s.Changes(),
		Server:    s.Client,
		Dialer:    dialer,
		Dir:       rm.dir,
		Heartbeat: heartbeat,
		Client:    &http.Client{Transport: rt, Timeout: 30 * time.Second},
		// Each refresh is when a device that came back can take a key, or one that could not be tried again.
		Refreshed: func(ctx context.Context) {
			go svc.Providers.SyncKeys(ctx)
			go svc.EnvVars.Sync(ctx)
			go svc.Memories.Sync(ctx)
			go func() {
				// Whose a project is means little to a device that has not heard of that boss and its limits yet.
				svc.Categories.Sync(ctx)
				svc.ProjectMarks.Sync(ctx)
			}()
			go svc.Tasks.Seen(ctx)
		},
	}
	rm.listed = d.Listed
	go d.Run(s.Ctx)
	sess.cur.Store(rm)
	return nil
}

// svc registers `riftd up` as a per-user background service that starts at login.
func svc(v variant.Variant, args []string) error {
	if len(args) == 0 || args[0] != "install" && args[0] != "uninstall" {
		usage()
	}
	fs := flag.NewFlagSet("service", flag.ExitOnError)
	name := fs.String("name", "", "device name passed to riftd up")
	dryRun := fs.Bool("dry-run", false, "print the files and commands instead of changing anything")
	_ = fs.Parse(args[1:])
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	o := service.Options{Variant: v, GOOS: runtime.GOOS, UID: os.Getuid(), Run: func(ctx context.Context, name string, args ...string) error {
		if out, err := exec.CommandContext(ctx, name, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("%w: %s", err, bytes.TrimSpace(out))
		}
		return nil
	}}
	var steps []service.Step
	if args[0] == "install" {
		bin, err := os.Executable()
		if err == nil {
			bin, err = filepath.EvalSymlinks(bin)
		}
		if err != nil {
			return fmt.Errorf("find riftd binary: %w", err)
		}
		spec := service.Spec{Binary: bin, Args: []string{"up"}, Path: os.Getenv("PATH"), Home: home}
		if *name != "" {
			spec.Args = append(spec.Args, "--name", *name)
		}
		steps, err = o.InstallSteps(spec)
	} else {
		steps, err = o.UninstallSteps(home)
	}
	if err != nil {
		return err
	}
	if *dryRun {
		for _, s := range steps {
			fmt.Println(s)
		}
		return nil
	}
	if err := o.Apply(context.Background(), steps); err != nil {
		return err
	}
	switch {
	case args[0] == "uninstall":
		fmt.Println("已移除 riftd 后台服务")
	case runtime.GOOS == "darwin":
		fmt.Println("riftd 已在后台运行，登录后自动启动；日志在 ~/" + v.DataDir + "/riftd.log")
	default:
		fmt.Println("riftd 已在后台运行，登录后自动启动；查看日志：journalctl --user -u " + strings.TrimSuffix(v.Unit, ".service"))
		fmt.Println("如果要在没有登录时也运行（例如服务器），再执行：loginctl enable-linger " + os.Getenv("USER"))
	}
	return nil
}

// newUpdates follows the releases of the package this riftd came in; it stays off when no release has one to replace it.
// Only a riftd from the install script replaces itself: the desktop app replaces its own.
func newUpdates(managedBy, dir string, install update.InstallOptions) (*update.Installer, error) {
	every, err := time.ParseDuration(updateEvery)
	if err != nil {
		return nil, fmt.Errorf("updateEvery: %w", err)
	}
	opt := update.Options{URL: updateURL, Version: version, Dir: dir, Asset: func(v string) string {
		return update.Asset(managedBy, runtime.GOOS, runtime.GOARCH, v)
	}}
	if opt.Asset(version) == "" {
		opt.URL = ""
	}
	if opt.URL != "" {
		key, err := update.PublicKey(updateKey)
		if err != nil {
			log.Printf("不检查更新：%v", err)
			opt.URL = ""
		}
		opt.Key = key
	}
	install.Checker, install.Every = update.New(opt), every
	if managedBy != protocol.ManagedByScript {
		install.Program = ""
	}
	return update.NewInstaller(install), nil
}

func load(ctx context.Context, tm *tasks.Manager, s *sysload.Sampler) protocol.Load {
	sys := s.Load(ctx)
	l := protocol.Load{CPU: sys.CPU, MemUsedGB: sys.MemUsedGB, MemTotalGB: sys.MemTotalGB, Disk: sys.Disk}
	list, err := tm.Tasks(ctx)
	if err != nil {
		return l
	}
	for _, t := range list {
		if t.Status == protocol.TaskRunning || t.Status == protocol.TaskWaiting {
			l.RunningTasks++
		}
	}
	return l
}

func serve(ctx context.Context, ln net.Listener, h http.Handler) {
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, ConnContext: auth.ConnContext}
	go func() { <-ctx.Done(); _ = srv.Close() }()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
	}
}

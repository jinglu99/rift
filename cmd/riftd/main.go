package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"rift/internal/agent"
	"rift/internal/agent/agy"
	"rift/internal/agent/claude"
	"rift/internal/api"
	"rift/internal/auth"
	"rift/internal/devices"
	"rift/internal/discovery"
	"rift/internal/protocol"
	"rift/internal/serverclient"
	"rift/internal/service"
	"rift/internal/store"
	"rift/internal/sysload"
	"rift/internal/tailnet"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

// version is set by `make build` from the VERSION file.
var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "up":
		if err := up(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
	case "join":
		if err := joinCmd(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
	case "workdir":
		if err := workdirCmd(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
	case "service":
		if err := svc(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
	case "version":
		fmt.Println(version)
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: riftd up [--join <服务端地址>#<加入码>] [--name 设备名] [--socket path] [--data-dir dir] [--dev-listen addr] | riftd join <服务端地址>#<加入码> [--name 设备名] [--data-dir dir] | riftd workdir list|add <目录>|remove <目录> | riftd service install|uninstall [--name 设备名] [--dry-run] | riftd version")
	os.Exit(2)
}

// joinCmd joins and exits, so an installer can join first and then register the background service.
func joinCmd(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		usage()
	}
	fs := flag.NewFlagSet("join", flag.ExitOnError)
	home, _ := os.UserHomeDir()
	dataDir := fs.String("data-dir", filepath.Join(home, ".rift"), "where the task database and config live")
	host, _ := os.Hostname()
	name := fs.String("name", host, "device name shown to you on other devices")
	newNetwork := networkFlag(fs)
	_ = fs.Parse(args[1:])

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	rm, err := connect(ctx, *dataDir, args[0], *name, newNetwork(filepath.Join(*dataDir, "tailnet")))
	if err != nil {
		return err
	}
	if err := rm.net.Close(); err != nil {
		return fmt.Errorf("leave tailnet: %w", err)
	}
	fmt.Printf("已加入 Rift，设备名 %s\n", *name)
	return nil
}

// remote is everything that exists only after the device has joined.
type remote struct {
	net    tailnet.Network
	client *serverclient.Client
	id     serverclient.Identity
	dir    *devices.Directory
	dialer devices.Dialer
	proxy  http.Handler
}

// joinState holds the remote half, which may appear while riftd runs (POST /v1/join).
type joinState struct {
	// joining serialises joins so two concurrent requests cannot both join.
	joining sync.Mutex
	cur     atomic.Pointer[remote]
}

func (s *joinState) get() *remote { return s.cur.Load() }

func (s *joinState) services() api.Joined {
	rm := s.get()
	if rm == nil {
		return api.Joined{}
	}
	return api.Joined{Devices: rm.dir, Proxy: rm.proxy, JoinCommand: rm.client.JoinCommand}
}

func (s *joinState) join(connect func() (*remote, error)) error {
	s.joining.Lock()
	defer s.joining.Unlock()
	if rm := s.get(); rm != nil {
		return &api.AlreadyJoinedError{ServerURL: rm.id.ServerURL}
	}
	rm, err := connect()
	if err != nil {
		return err
	}
	s.cur.Store(rm)
	return nil
}

func (s *joinState) close() {
	if rm := s.get(); rm != nil {
		rm.net.Close()
	}
}

func up(args []string) error {
	fs := flag.NewFlagSet("up", flag.ExitOnError)
	home, _ := os.UserHomeDir()
	socket := fs.String("socket", filepath.Join(home, ".rift", "riftd.sock"), "local socket for the desktop app")
	devListen := fs.String("dev-listen", "", "also serve the API on this TCP address as the local owner (development only)")
	dataDir := fs.String("data-dir", filepath.Join(home, ".rift"), "where the task database and config live")
	join := fs.String("join", "", "join command from rift-server or another device: <server url>#<code>")
	host, _ := os.Hostname()
	name := fs.String("name", host, "device name shown to you on other devices")
	newNetwork := networkFlag(fs)
	_ = fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	st, err := store.Open(ctx, filepath.Join(*dataDir, "riftd.db"))
	if err != nil {
		return err
	}
	defer st.Close()
	wd, err := workdirs.Open(filepath.Join(*dataDir, "config.json"))
	if err != nil {
		return err
	}
	adapters := []agent.Adapter{claude.New(), agy.New()}
	tm, err := tasks.New(ctx, tasks.Options{Store: st, Workdirs: wd, Adapters: adapters})
	if err != nil {
		return err
	}
	defer tm.Close()

	tailnetDir := filepath.Join(*dataDir, "tailnet")
	rm, err := connect(ctx, *dataDir, *join, *name, newNetwork(tailnetDir))
	if err != nil {
		return err
	}
	owner := os.Getenv("USER")
	if rm != nil {
		owner = rm.id.UserName
	}
	var js joinState
	defer js.close()
	sampler := sysload.New(*dataDir)
	info := func(r *http.Request) protocol.Info {
		in := protocol.Info{
			Name:         *name,
			Owner:        owner,
			Platform:     runtime.GOOS + "/" + runtime.GOARCH,
			RiftdVersion: version,
			Protocol:     protocol.Version,
			Workdirs:     wd.All(),
			Load:         load(r.Context(), tm, sampler),
		}
		if rm := js.get(); rm != nil {
			in.DeviceID = rm.net.Self().NodeID
			in.ServerURL = rm.id.ServerURL
			in.Owner = rm.id.UserName
		}
		for _, a := range adapters {
			in.Agents = append(in.Agents, a.Detect(r.Context()))
		}
		return in
	}
	remoteSvc := api.Services{Tasks: tm, Workdirs: wd, Remote: true}
	if rm != nil {
		if err := rm.serve(ctx, info, remoteSvc); err != nil {
			rm.net.Close()
			return err
		}
		js.cur.Store(rm)
	}

	svc := api.Services{Tasks: tm, Workdirs: wd, Joined: js.services,
		Join: func(rctx context.Context, link string) error {
			// The join code is spent once the server answers, so a client that hangs up must not abort the rest.
			jctx, cancel := context.WithTimeout(context.WithoutCancel(rctx), 2*time.Minute)
			defer cancel()
			return js.join(func() (*remote, error) {
				rm, err := connect(jctx, *dataDir, link, *name, newNetwork(tailnetDir))
				if err != nil {
					return nil, err
				}
				if err := rm.serve(ctx, info, remoteSvc); err != nil {
					rm.net.Close()
					// Without the identity a retry with a new code starts clean.
					_ = os.Remove(filepath.Join(*dataDir, "identity.json"))
					return nil, err
				}
				return rm, nil
			})
		}}
	local := auth.Local(owner, api.Handler(info, svc))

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

	if *devListen != "" {
		dl, err := net.Listen("tcp", *devListen)
		if err != nil {
			return fmt.Errorf("listen %s: %w", *devListen, err)
		}
		go serve(ctx, dl, local)
		log.Printf("dev API on http://%s", *devListen)
	}
	<-ctx.Done()
	return nil
}

// connect joins with a join command, or comes back online with the saved identity; nil means not joined.
func connect(ctx context.Context, dataDir, join, name string, nw tailnet.Network) (*remote, error) {
	idPath := filepath.Join(dataDir, "identity.json")
	id, err := serverclient.LoadIdentity(idPath)
	joined := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if join != "" && joined {
		return nil, fmt.Errorf("%w；如需重新加入，先删除 %s 和 %s", &api.AlreadyJoinedError{ServerURL: id.ServerURL}, idPath, filepath.Join(dataDir, "tailnet"))
	}
	if join == "" && !joined {
		return nil, nil
	}
	if nw == nil {
		return nil, errors.New("这个版本的 riftd 还不能接入 tailnet")
	}
	authKey := ""
	if join != "" {
		serverURL, code, err := serverclient.ParseJoin(join)
		if err != nil {
			return nil, err
		}
		if id, authKey, err = serverclient.Join(ctx, nil, serverURL, code); err != nil {
			return nil, fmt.Errorf("加入失败：%w", err)
		}
	}
	if err := nw.Up(ctx, authKey, name); err != nil {
		nw.Close()
		return nil, fmt.Errorf("接入 tailnet 失败：%w", err)
	}
	client := serverclient.New(id, nil)
	reg := protocol.RegisterDeviceRequest{NodeID: nw.Self().NodeID, Name: name, Platform: runtime.GOOS + "/" + runtime.GOARCH}
	if err := client.Register(ctx, reg); err != nil {
		if join != "" {
			nw.Close()
			return nil, fmt.Errorf("向服务端登记设备失败：%w", err)
		}
		log.Printf("向服务端登记设备失败，稍后重试：%v", err)
	}
	if join != "" {
		if err := serverclient.SaveIdentity(idPath, id); err != nil {
			nw.Close()
			return nil, err
		}
		log.Printf("已加入，设备 ID %s", reg.NodeID)
	}
	rm := &remote{
		net: nw, client: client, id: id,
		dir:    devices.NewDirectory(nil),
		dialer: devices.Dialer{Dial: nw.Dial, Token: client.Token},
	}
	rm.proxy = devices.Proxy(rm.dir, rm.dialer.Transport())
	return rm, nil
}

// serve starts discovery and the tailnet listener; every tailnet request goes through auth.Remote.
func (rm *remote) serve(ctx context.Context, info api.InfoFunc, svc api.Services) error {
	pub, err := rm.id.Pubkey()
	if err != nil {
		return err
	}
	ln, err := rm.net.Listen(protocol.Port)
	if err != nil {
		return fmt.Errorf("listen on tailnet: %w", err)
	}
	cfg := auth.RemoteConfig{
		WhoIs: rm.net.WhoIs,
		Trust: func() (auth.Trust, bool) { return auth.Trust{Pubkey: pub, Owner: rm.id.UserID}, true },
	}
	go serve(ctx, ln, auth.Remote(cfg, api.Handler(info, svc)))
	d := &discovery.Discoverer{Net: rm.net, Server: rm.client, Dir: rm.dir,
		Client: &http.Client{Transport: rm.dialer.Transport(), Timeout: 30 * time.Second}}
	go d.Run(ctx)
	return nil
}

// svc registers `riftd up` as a per-user background service that starts at login.
func svc(args []string) error {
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
	o := service.Options{GOOS: runtime.GOOS, UID: os.Getuid(), Run: func(ctx context.Context, name string, args ...string) error {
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
		fmt.Println("riftd 已在后台运行，登录后自动启动；日志在 ~/.rift/riftd.log")
	default:
		fmt.Println("riftd 已在后台运行，登录后自动启动；查看日志：journalctl --user -u riftd")
		fmt.Println("如果要在没有登录时也运行（例如服务器），再执行：loginctl enable-linger " + os.Getenv("USER"))
	}
	return nil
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
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() { <-ctx.Done(); _ = srv.Close() }()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
	}
}

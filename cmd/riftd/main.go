package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

	"rift/internal/agent"
	"rift/internal/agent/agy"
	"rift/internal/agent/claude"
	"rift/internal/api"
	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/store"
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
		up(os.Args[2:])
	case "version":
		fmt.Println(version)
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: riftd up [--socket path] [--dev-listen addr] | riftd version")
	os.Exit(2)
}

func up(args []string) {
	fs := flag.NewFlagSet("up", flag.ExitOnError)
	home, _ := os.UserHomeDir()
	socket := fs.String("socket", filepath.Join(home, ".rift", "riftd.sock"), "local socket for the desktop app")
	devListen := fs.String("dev-listen", "", "also serve the API on this TCP address as the local owner (development only)")
	dataDir := fs.String("data-dir", filepath.Join(home, ".rift"), "where the task database and config live")
	_ = fs.Parse(args)

	adapters := []agent.Adapter{claude.New(), agy.New()}
	host, _ := os.Hostname()
	owner := os.Getenv("USER")
	info := func(r *http.Request) protocol.Info {
		in := protocol.Info{
			Name:         host,
			Owner:        owner,
			Platform:     runtime.GOOS + "/" + runtime.GOARCH,
			RiftdVersion: version,
			Protocol:     protocol.Version,
		}
		for _, a := range adapters {
			in.Agents = append(in.Agents, a.Detect(r.Context()))
		}
		return in
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(ctx, filepath.Join(*dataDir, "riftd.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	wd, err := workdirs.Open(filepath.Join(*dataDir, "config.json"))
	if err != nil {
		log.Fatal(err)
	}
	tm, err := tasks.New(ctx, tasks.Options{Store: st, Workdirs: wd, Adapters: adapters})
	if err != nil {
		log.Fatal(err)
	}
	defer tm.Close()
	local := auth.Local(owner, api.Handler(info, api.Services{Tasks: tm, Workdirs: wd}))

	if err := os.MkdirAll(filepath.Dir(*socket), 0o700); err != nil {
		log.Fatal(err)
	}
	_ = os.Remove(*socket)
	ln, err := net.Listen("unix", *socket)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.Chmod(*socket, 0o600); err != nil {
		log.Fatal(err)
	}
	go serve(ctx, ln, local)
	log.Printf("riftd %s listening on %s", version, *socket)

	if *devListen != "" {
		dl, err := net.Listen("tcp", *devListen)
		if err != nil {
			log.Fatal(err)
		}
		go serve(ctx, dl, local)
		log.Printf("dev API on http://%s", *devListen)
	}
	<-ctx.Done()
}

func serve(ctx context.Context, ln net.Listener, h http.Handler) {
	srv := &http.Server{Handler: h}
	go func() { <-ctx.Done(); _ = srv.Close() }()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
	}
}

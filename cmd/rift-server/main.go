package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"rift/internal/server"
	"rift/internal/server/tsapi"
)

// version is set by `make build` from the VERSION file.
var version = "dev"

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  rift-server init --admin <名字> [--data-dir dir] [--public-url url] [--download-url url]
  rift-server serve [--addr :8080] [--data-dir dir] [--public-url url] [--download-url url]
  rift-server version

Tailscale OAuth client 从环境变量 TS_OAUTH_CLIENT_ID、TS_OAUTH_CLIENT_SECRET 读取；TS_API_URL 可改 API 地址。`)
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "version":
		fmt.Println(version)
	case "init", "serve":
		if err := run(os.Args[1], os.Args[2:]); err != nil {
			log.Fatal(err)
		}
	default:
		usage()
	}
}

func run(cmd string, args []string) error {
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	dataDir := fs.String("data-dir", "/var/lib/rift-server", "where the database and signing key live")
	publicURL := fs.String("public-url", "http://localhost:8080", "address devices use to reach this server")
	addr := fs.String("addr", ":8080", "listen address (serve)")
	admin := fs.String("admin", "", "admin name (init, first run only)")
	downloadURL := fs.String("download-url", server.DefaultDownloadURL(version), "release directory new devices download install.sh and riftd from")
	_ = fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	opts := server.Options{DataDir: *dataDir, PublicURL: *publicURL, DownloadURL: *downloadURL}
	var ts *tsapi.Client
	if id, secret := os.Getenv("TS_OAUTH_CLIENT_ID"), os.Getenv("TS_OAUTH_CLIENT_SECRET"); id != "" && secret != "" {
		base := os.Getenv("TS_API_URL")
		if base == "" {
			base = tsapi.DefaultBase
		}
		ts = tsapi.New(base, id, secret, nil)
		opts.Keys = ts
	} else if cmd == "serve" {
		log.Printf("没有设置 TS_OAUTH_CLIENT_ID / TS_OAUTH_CLIENT_SECRET，设备暂时无法加入")
	}
	s, err := server.Open(ctx, opts)
	if err != nil {
		return err
	}
	defer s.Close()

	if cmd == "init" {
		jc, err := s.Init(ctx, *admin)
		if err != nil {
			return err
		}
		fmt.Printf("在第一台设备上运行（%s 前有效，只能用一次）：\n%s\n", jc.ExpiresAt, jc.Command)
		return nil
	}

	if ts != nil {
		// Keys for Rift tags can only be issued once the policy says tag:rift-server owns them.
		if _, err := server.EnsurePolicy(ctx, ts); err != nil {
			log.Printf("tailnet 访问规则检查失败：%v", err)
		}
		go server.MaintainPolicy(ctx, ts, 10*time.Minute)
	}
	srv := &http.Server{Addr: *addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut)
	}()
	log.Printf("rift-server %s listening on %s", version, *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

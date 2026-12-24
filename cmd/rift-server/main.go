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
	"strconv"
	"syscall"
	"time"

	"rift/internal/prompt"
	"rift/internal/server"
)

// version is set by `make build` from the VERSION file.
var version = "dev"

// releaseTag is the GitHub Release this build belongs to, set by make from RELEASE_TAG (decision 0094).
var releaseTag = ""

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  rift-server init --admin <登录名> [--data-dir dir]       创建管理员账号，在终端里设置密码
  rift-server serve [--addr :8080] [--data-dir dir] [--public-url url] [--download-url url] [--relay on|off] [--web on|off] [--preview on|off]
  rift-server version`)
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
	admin := fs.String("admin", "", "admin login name (init)")
	downloadURL := fs.String("download-url", server.DefaultDownloadURL(releaseTag), "release directory new devices download install.sh and riftd from")
	relayMode := fs.String("relay", "on", "enable server relay (on or off)")
	webMode := fs.String("web", "on", "serve the web app and its gateway (on or off)")
	previewMode := fs.String("preview", "on", "show pages served on devices under /preview/ (on or off)")
	_ = fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	relayOff := *relayMode == "off"
	if *relayMode != "on" && *relayMode != "off" {
		return fmt.Errorf("--relay 只能是 on 或 off，收到 %q", *relayMode)
	}
	if *webMode != "on" && *webMode != "off" {
		return fmt.Errorf("--web 只能是 on 或 off，收到 %q", *webMode)
	}
	if *previewMode != "on" && *previewMode != "off" {
		return fmt.Errorf("--preview 只能是 on 或 off，收到 %q", *previewMode)
	}
	opts := server.Options{DataDir: *dataDir, PublicURL: *publicURL, DownloadURL: *downloadURL, RelayDisabled: relayOff, WebDisabled: *webMode == "off", PreviewDisabled: *previewMode == "off"}
	if v := os.Getenv("RIFT_TEST_PASSWORD_ITERATIONS"); v != "" {
		// Integration tests only: 600k iterations per login would make them slow.
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("RIFT_TEST_PASSWORD_ITERATIONS: %w", err)
		}
		opts.PasswordIterations = n
	}
	ts := tailscale()
	if ts != nil {
		opts.Tailnet = ts
	} else if relayOff && cmd == "serve" {
		log.Printf("已关闭中转，设备之间没有连接方式，设备暂时无法登录")
	}
	s, err := server.Open(ctx, opts)
	if err != nil {
		return err
	}
	defer s.Close()

	if cmd == "init" {
		if *admin == "" {
			return errors.New("用 --admin 指定管理员的登录名")
		}
		pass, err := prompt.Terminal().NewPassword()
		if err != nil {
			return err
		}
		if err := s.Init(ctx, *admin, pass); err != nil {
			return err
		}
		fmt.Printf("已创建管理员 %s。在任意设备上用服务端地址 %s、登录名和密码登录。\n", *admin, *publicURL)
		return nil
	}

	if ts != nil {
		// Keys for Rift tags can only be issued once the policy says tag:rift-server owns them.
		if _, err := server.EnsurePolicy(ctx, ts); err != nil {
			log.Printf("tailnet 访问规则检查失败：%v", err)
		}
		go server.MaintainPolicy(ctx, ts, 10*time.Minute)
		go func() {
			t := time.NewTicker(time.Minute)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					s.DeleteNodes(ctx)
				}
			}
		}()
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

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"rift/internal/protocol"
	"rift/internal/variant"
)

// workdirCmd edits the allowlist through the local socket, which is how a headless server's owner does it.
func workdirCmd(v variant.Variant, args []string) error {
	if len(args) == 0 {
		usage()
	}
	verb, rest := args[0], args[1:]
	var path string
	switch verb {
	case "list":
	case "add", "remove":
		if len(rest) == 0 || len(rest[0]) > 0 && rest[0][0] == '-' {
			usage()
		}
		abs, err := filepath.Abs(rest[0])
		if err != nil {
			return err
		}
		path, rest = abs, rest[1:]
	default:
		usage()
	}
	fs := flag.NewFlagSet("workdir", flag.ExitOnError)
	home, _ := os.UserHomeDir()
	socket := fs.String("socket", filepath.Join(home, v.DataDir, "riftd.sock"), "riftd's local socket")
	_ = fs.Parse(rest)

	method := map[string]string{"list": "GET", "add": "POST", "remove": "DELETE"}[verb]
	var body []byte
	if path != "" {
		body, _ = json.Marshal(protocol.WorkdirRequest{Path: path})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://riftd/v1/workdirs", bytes.NewReader(body))
	if err != nil {
		return err
	}
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", *socket)
	}}}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("riftd 没有运行（连不上 %s）：%w", *socket, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e protocol.ErrorResponse
		if json.NewDecoder(resp.Body).Decode(&e) != nil || e.Error == "" {
			return fmt.Errorf("riftd 返回 %s", resp.Status)
		}
		return errors.New(e.Error)
	}
	var list []string
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return fmt.Errorf("read riftd reply: %w", err)
	}
	if len(list) == 0 {
		fmt.Println("（还没有工作目录）")
	}
	for _, d := range list {
		fmt.Println(d)
	}
	return nil
}

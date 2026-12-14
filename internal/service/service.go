// Package service registers riftd as a per-user background service: launchd on macOS, systemd --user on Linux.
package service

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	Label = "dev.rift.riftd"
	unit  = "riftd.service"
)

// Spec is what the service runs. Only PATH is carried over from the installing shell so Agent CLIs can be found;
// nothing else from the environment is copied (credentials and ANTHROPIC_* must not end up in a service file).
type Spec struct {
	Binary string
	Args   []string
	Path   string
	Home   string
}

// Runner executes a system command; tests replace it.
type Runner func(ctx context.Context, name string, args ...string) error

type Options struct {
	GOOS string
	UID  int
	Run  Runner
	// Sleep waits between bootstrap retries; nil means time.Sleep.
	Sleep func(time.Duration)
}

// Step is one thing Install or Uninstall does, in order; dry runs print them.
type Step struct {
	File    string
	Content []byte
	Remove  string
	Command []string
}

func (s Step) String() string {
	switch {
	case s.File != "":
		return "写入 " + s.File + "\n" + string(s.Content)
	case s.Remove != "":
		return "删除 " + s.Remove
	default:
		return "运行 " + strings.Join(s.Command, " ")
	}
}

var ErrUnsupported = errors.New("这个系统暂不支持注册后台服务，目前支持 macOS 和 Linux")

func (o Options) InstallSteps(spec Spec) ([]Step, error) {
	switch o.GOOS {
	case "darwin":
		path := plistPath(spec.Home)
		return []Step{
			{File: path, Content: LaunchdPlist(spec)},
			// bootout fails when nothing is loaded yet; Run tolerates it (see Apply).
			{Command: []string{"launchctl", "bootout", o.domain() + "/" + Label}},
			{Command: []string{"launchctl", "bootstrap", o.domain(), path}},
		}, nil
	case "linux":
		return []Step{
			{File: unitPath(spec.Home), Content: SystemdUnit(spec)},
			{Command: []string{"systemctl", "--user", "daemon-reload"}},
			{Command: []string{"systemctl", "--user", "enable", unit}},
			// restart rather than enable --now, so reinstalling after an upgrade runs the new binary.
			{Command: []string{"systemctl", "--user", "restart", unit}},
		}, nil
	}
	return nil, ErrUnsupported
}

func (o Options) UninstallSteps(home string) ([]Step, error) {
	switch o.GOOS {
	case "darwin":
		return []Step{
			{Command: []string{"launchctl", "bootout", o.domain() + "/" + Label}},
			{Remove: plistPath(home)},
		}, nil
	case "linux":
		return []Step{
			{Command: []string{"systemctl", "--user", "disable", "--now", unit}},
			{Remove: unitPath(home)},
			{Command: []string{"systemctl", "--user", "daemon-reload"}},
		}, nil
	}
	return nil, ErrUnsupported
}

// Apply runs steps in order. Stopping a service that is not running is not an error.
func (o Options) Apply(ctx context.Context, steps []Step) error {
	for _, s := range steps {
		switch {
		case s.File != "":
			if err := os.MkdirAll(filepath.Dir(s.File), 0o700); err != nil {
				return fmt.Errorf("create %s: %w", filepath.Dir(s.File), err)
			}
			if err := os.WriteFile(s.File, s.Content, 0o600); err != nil {
				return fmt.Errorf("write %s: %w", s.File, err)
			}
		case s.Remove != "":
			if err := os.Remove(s.Remove); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("remove %s: %w", s.Remove, err)
			}
		default:
			err := o.Run(ctx, s.Command[0], s.Command[1:]...)
			// bootout returns before the old job is gone; bootstrap fails with EIO until it is.
			for i := 0; err != nil && bootstrapping(s.Command) && i < 10; i++ {
				o.sleep(500 * time.Millisecond)
				err = o.Run(ctx, s.Command[0], s.Command[1:]...)
			}
			if err != nil && !stopping(s.Command) {
				return fmt.Errorf("%s: %w", strings.Join(s.Command, " "), err)
			}
		}
	}
	return nil
}

func bootstrapping(cmd []string) bool {
	return cmd[0] == "launchctl" && cmd[1] == "bootstrap"
}

func (o Options) sleep(d time.Duration) {
	if o.Sleep == nil {
		time.Sleep(d)
		return
	}
	o.Sleep(d)
}

func stopping(cmd []string) bool {
	return cmd[0] == "launchctl" && cmd[1] == "bootout" || cmd[0] == "systemctl" && cmd[2] == "disable"
}

func (o Options) domain() string { return fmt.Sprintf("gui/%d", o.UID) }

func plistPath(home string) string {
	return filepath.Join(home, "Library", "LaunchAgents", Label+".plist")
}

func unitPath(home string) string {
	return filepath.Join(home, ".config", "systemd", "user", unit)
}

func LaunchdPlist(s Spec) []byte {
	var b bytes.Buffer
	str := func(indent, v string) {
		b.WriteString(indent + "<string>")
		_ = xml.EscapeText(&b, []byte(v))
		b.WriteString("</string>\n")
	}
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + Label + `</string>
	<key>ProgramArguments</key>
	<array>
`)
	str("\t\t", s.Binary)
	for _, a := range s.Args {
		str("\t\t", a)
	}
	log := filepath.Join(s.Home, ".rift", "riftd.log")
	b.WriteString("\t</array>\n\t<key>EnvironmentVariables</key>\n\t<dict>\n\t\t<key>PATH</key>\n")
	str("\t\t", s.Path)
	b.WriteString("\t</dict>\n\t<key>RunAtLoad</key>\n\t<true/>\n\t<key>KeepAlive</key>\n\t<true/>\n\t<key>StandardOutPath</key>\n")
	str("\t", log)
	b.WriteString("\t<key>StandardErrorPath</key>\n")
	str("\t", log)
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes()
}

func SystemdUnit(s Spec) []byte {
	args := []string{systemdQuote(s.Binary, true)}
	for _, a := range s.Args {
		args = append(args, systemdQuote(a, true))
	}
	return []byte(`[Unit]
Description=Rift 设备服务
After=network-online.target

[Service]
ExecStart=` + strings.Join(args, " ") + `
Environment=` + systemdQuote("PATH="+s.Path, false) + `
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`)
}

// systemdQuote quotes one word for a unit file: % starts a specifier everywhere, $ expands variables only in ExecStart.
func systemdQuote(s string, exec bool) string {
	s = strings.ReplaceAll(s, "%", "%%")
	if exec {
		s = strings.ReplaceAll(s, "$", "$$")
	}
	if !strings.ContainsAny(s, " \t\"\\';") {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

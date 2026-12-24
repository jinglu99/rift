package service

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/variant"
)

var rel, testEdition = named(""), named("test")

func named(name string) variant.Variant {
	v, err := variant.Named(name)
	if err != nil {
		panic(err)
	}
	return v
}

func plistStrings(t *testing.T, b []byte) []string {
	t.Helper()
	var out []string
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = true
	in := false
	for {
		tok, err := d.Token()
		if err != nil {
			if err.Error() == "EOF" {
				return out
			}
			t.Fatalf("plist is not well-formed XML: %v\n%s", err, b)
		}
		switch v := tok.(type) {
		case xml.StartElement:
			in = v.Name.Local == "string"
		case xml.EndElement:
			in = false
		case xml.CharData:
			if in {
				out = append(out, string(v))
			}
		}
	}
}

func TestLaunchdPlist(t *testing.T) {
	s := Spec{Binary: "/Users/a b/<rift>&d", Args: []string{"up", "--name", "Tom's Mac"}, Path: "/opt/homebrew/bin:/usr/bin", Home: "/Users/a b"}
	b := LaunchdPlist(rel, s)
	got := plistStrings(t, b)
	want := []string{"dev.rift.riftd", s.Binary, "up", "--name", "Tom's Mac", s.Path, "/Users/a b/.rift/riftd.log", "/Users/a b/.rift/riftd.log"}
	if !slices.Equal(got, want) {
		t.Fatalf("plist strings = %q\nwant %q", got, want)
	}
	for _, k := range []string{"<key>RunAtLoad</key>\n\t<true/>", "<key>KeepAlive</key>\n\t<true/>"} {
		if !strings.Contains(string(b), k) {
			t.Fatalf("plist missing %q:\n%s", k, b)
		}
	}
	if strings.Count(string(b), "<key>") != 8 {
		t.Fatalf("unexpected keys (only PATH may be passed through):\n%s", b)
	}
}

func TestSystemdUnit(t *testing.T) {
	u := string(SystemdUnit(rel, Spec{Binary: "/home/u/my bin/riftd", Args: []string{"up", "--name", `50% "box" $HOME`}, Path: "/home/u/.local/bin:/usr/bin"}))
	for _, line := range []string{
		`ExecStart="/home/u/my bin/riftd" up --name "50%% \"box\" $$HOME"`,
		`Environment=PATH=/home/u/.local/bin:/usr/bin`,
		`WantedBy=default.target`,
		`Restart=on-failure`,
	} {
		if !strings.Contains(u, line+"\n") {
			t.Errorf("unit missing %q:\n%s", line, u)
		}
	}
}

type recorder struct {
	calls [][]string
	fail  map[string]error
}

func (r *recorder) run(_ context.Context, name string, args ...string) error {
	cmd := append([]string{name}, args...)
	r.calls = append(r.calls, cmd)
	for prefix, err := range r.fail {
		if strings.HasPrefix(strings.Join(cmd, " "), prefix) {
			return err
		}
	}
	return nil
}

func TestInstallAndUninstall(t *testing.T) {
	spec := Spec{Binary: "/bin/riftd", Args: []string{"up"}, Path: "/usr/bin"}
	for _, c := range []struct {
		goos, file, stop   string
		install, uninstall [][]string
	}{
		{"darwin", "Library/LaunchAgents/dev.rift.riftd.plist", "launchctl bootout",
			[][]string{{"launchctl", "bootout", "gui/501/dev.rift.riftd"}, {"launchctl", "bootstrap", "gui/501", "FILE"}},
			[][]string{{"launchctl", "bootout", "gui/501/dev.rift.riftd"}}},
		{"linux", ".config/systemd/user/riftd.service", "systemctl --user disable",
			// Restart, not enable --now: reinstalling after an upgrade must pick up the new binary.
			[][]string{{"systemctl", "--user", "daemon-reload"}, {"systemctl", "--user", "enable", "riftd.service"}, {"systemctl", "--user", "restart", "riftd.service"}},
			[][]string{{"systemctl", "--user", "disable", "--now", "riftd.service"}, {"systemctl", "--user", "daemon-reload"}}},
	} {
		t.Run(c.goos, func(t *testing.T) {
			home := t.TempDir()
			spec.Home = home
			file := filepath.Join(home, c.file)
			rec := &recorder{}
			o := Options{Variant: rel, GOOS: c.goos, UID: 501, Run: rec.run}
			steps, err := o.InstallSteps(spec)
			if err != nil {
				t.Fatal(err)
			}
			// Nothing loaded yet: stopping fails and install still goes on.
			rec.fail = map[string]error{c.stop: errors.New("no such service")}
			if err := o.Apply(context.Background(), steps); err != nil {
				t.Fatal(err)
			}
			for i := range c.install {
				for j, a := range c.install[i] {
					if a == "FILE" {
						c.install[i][j] = file
					}
				}
			}
			if !slices.EqualFunc(rec.calls, c.install, slices.Equal) {
				t.Fatalf("install calls = %q, want %q", rec.calls, c.install)
			}
			st, err := os.Stat(file)
			if err != nil || st.Mode().Perm() != 0o600 {
				t.Fatalf("service file: %v %v", st, err)
			}

			rec.calls = nil
			steps, _ = o.UninstallSteps(home)
			if err := o.Apply(context.Background(), steps); err != nil {
				t.Fatal(err)
			}
			if !slices.EqualFunc(rec.calls, c.uninstall, slices.Equal) {
				t.Fatalf("uninstall calls = %q", rec.calls)
			}
			if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("service file still there: %v", err)
			}
			// A second uninstall finds nothing to remove and is fine.
			if err := o.Apply(context.Background(), steps); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Installing, stopping or removing the test edition must not touch the release one's service (decision 0156).
func TestTestEditionHasItsOwnService(t *testing.T) {
	for goos, c := range map[string]struct{ file, stop, start string }{
		"darwin": {"Library/LaunchAgents/dev.rift.riftd.test.plist", "launchctl bootout gui/501/dev.rift.riftd.test", "launchctl bootstrap gui/501 "},
		"linux":  {".config/systemd/user/riftd-test.service", "systemctl --user disable --now riftd-test.service", "systemctl --user restart riftd-test.service"},
	} {
		t.Run(goos, func(t *testing.T) {
			home := t.TempDir()
			self := plain(home)
			write(self, "#!/bin/sh\n")
			register := launchd
			if goos == "linux" {
				register = systemd
			}
			register(home, self)
			if got := Info(testEdition, goos, home, self); got.Installed {
				t.Fatalf("the release service counts as the test edition's: %+v", got)
			}

			rec := &recorder{}
			o := Options{Variant: testEdition, GOOS: goos, UID: 501, Run: rec.run}
			steps, err := o.InstallSteps(Spec{Binary: self, Args: []string{"up"}, Home: home})
			if err != nil {
				t.Fatal(err)
			}
			if err := o.Apply(context.Background(), steps); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(filepath.Join(home, c.file))
			if err != nil {
				t.Fatal(err)
			}
			if goos == "darwin" && (!strings.Contains(string(b), "<string>dev.rift.riftd.test</string>") || !strings.Contains(string(b), "/.rift-test/riftd.log")) {
				t.Fatalf("plist:\n%s", b)
			}
			if got := Info(testEdition, goos, home, self); !got.Installed {
				t.Fatalf("not registered: %+v", got)
			}
			steps, _ = o.UninstallSteps(home)
			if err := o.Apply(context.Background(), steps); err != nil {
				t.Fatal(err)
			}
			var ran []string
			for _, call := range rec.calls {
				ran = append(ran, strings.Join(call, " "))
			}
			all := strings.Join(ran, "\n") + "\n"
			if !strings.Contains(all, c.start) || !strings.Contains(all, c.stop+"\n") || strings.Contains(all, "dev.rift.riftd\n") || strings.Contains(all, " riftd.service") {
				t.Fatalf("ran:\n%s", all)
			}
			if got := Info(rel, goos, home, self); !got.Installed {
				t.Fatal("the release service is gone")
			}
		})
	}
}

func TestStartFailureIsReported(t *testing.T) {
	for goos, verb := range map[string]string{"darwin": "launchctl bootstrap", "linux": "systemctl --user enable"} {
		rec := &recorder{fail: map[string]error{verb: errors.New("boom")}}
		o := Options{Variant: rel, GOOS: goos, UID: 1, Run: rec.run, Sleep: func(time.Duration) {}}
		steps, _ := o.InstallSteps(Spec{Binary: "/bin/riftd", Home: t.TempDir()})
		if err := o.Apply(context.Background(), steps); err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("%s: %v", goos, err)
		}
	}
}

func TestUnsupported(t *testing.T) {
	o := Options{Variant: rel, GOOS: "windows"}
	if _, err := o.InstallSteps(Spec{}); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := o.UninstallSteps(""); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
}

// launchd stops the old job asynchronously, so bootstrapping right after bootout fails until it is gone.
func TestBootstrapWaitsForOldJob(t *testing.T) {
	failures := 2
	var calls int
	var slept time.Duration
	o := Options{Variant: rel, GOOS: "darwin", UID: 501,
		Sleep: func(d time.Duration) { slept += d },
		Run: func(_ context.Context, name string, args ...string) error {
			if name == "launchctl" && args[0] == "bootstrap" {
				calls++
				if calls <= failures {
					return errors.New("Bootstrap failed: 5: Input/output error")
				}
			}
			return nil
		}}
	steps, _ := o.InstallSteps(Spec{Binary: "/bin/riftd", Home: t.TempDir()})
	if err := o.Apply(context.Background(), steps); err != nil || calls != 3 || slept == 0 {
		t.Fatalf("Apply = %v after %d bootstraps, slept %v", err, calls, slept)
	}

	// One that does not stop is killed by launchd, 20 seconds after it was told to. Giving up before leaves no service.
	calls, failures, slept = 0, int(21*time.Second/(500*time.Millisecond)), 0
	if err := o.Apply(context.Background(), steps); err != nil {
		t.Fatalf("Apply while launchd still has to kill the old job = %v after %v", err, slept)
	}

	calls, failures, slept = 0, 1000, 0
	if err := o.Apply(context.Background(), steps); err == nil || slept > 40*time.Second {
		t.Fatalf("Apply with a stuck job = %v after %d bootstraps, slept %v", err, calls, slept)
	}
}

// A dry run shows each step; a step that fails names the file it was about.
func TestStepTextAndFailures(t *testing.T) {
	steps := []Step{
		{File: "/h/Library/LaunchAgents/dev.rift.riftd.plist", Content: []byte("<plist/>")},
		{Command: []string{"launchctl", "bootstrap", "gui/501", "/h/x.plist"}},
		{Remove: "/h/Library/LaunchAgents/dev.rift.riftd.plist"},
	}
	want := []string{
		"写入 /h/Library/LaunchAgents/dev.rift.riftd.plist\n<plist/>",
		"运行 launchctl bootstrap gui/501 /h/x.plist",
		"删除 /h/Library/LaunchAgents/dev.rift.riftd.plist",
	}
	for i, s := range steps {
		if got := s.String(); got != want[i] {
			t.Errorf("step %d = %q, want %q", i, got, want[i])
		}
	}

	ctx := context.Background()
	o := Options{Run: func(context.Context, string, ...string) error { return nil }}
	err := o.Apply(ctx, []Step{{File: "/dev/null/x.plist"}})
	if err == nil || !strings.HasPrefix(err.Error(), "create /dev/null: ") {
		t.Fatalf("folder that cannot be made = %v", err)
	}
	// A folder that is not empty cannot be removed, and a file cannot be written where a folder is.
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, "busy"), 0o700); err != nil {
		t.Fatal(err)
	}
	err = o.Apply(ctx, []Step{{Remove: home}})
	if err == nil || !strings.HasPrefix(err.Error(), "remove "+home+": ") {
		t.Fatalf("file that cannot be removed = %v", err)
	}
	// A file whose place is taken by a folder cannot be written, and the error says which step failed.
	busy := filepath.Join(home, "busy")
	err = o.Apply(ctx, []Step{{File: busy, Content: []byte("x")}})
	if err == nil || !strings.HasPrefix(err.Error(), "write "+busy+": ") {
		t.Fatalf("file that cannot be written = %v", err)
	}
	// Nothing after the failed step is run.
	if err := o.Apply(ctx, []Step{{File: "/dev/null/x.plist"}, {Remove: filepath.Join(home, "busy")}}); err == nil {
		t.Fatal("first step did not fail")
	}
	if st, err := os.Stat(filepath.Join(home, "busy")); err != nil || !st.IsDir() {
		t.Fatalf("a later step ran after a failure: %v", err)
	}
}

func TestInfo(t *testing.T) {
	manual := protocol.ServiceInfo{ManagedBy: protocol.ManagedByManual}
	// Each case gets its own home directory; files an earlier case wrote must not leak into a later one.
	for _, c := range []struct {
		name     string
		goos     string
		self     func(home string) string
		register func(home, self string)
		want     protocol.ServiceInfo
	}{
		{name: "nothing registered", goos: "darwin", self: plain, want: manual},
		{name: "launchd points here", goos: "darwin", self: plain, register: launchd, want: protocol.ServiceInfo{Installed: true, ManagedBy: protocol.ManagedByScript}},
		{name: "launchd points elsewhere", goos: "darwin", self: plain, register: func(home, self string) { launchd(home, filepath.Join(home, "elsewhere", "riftd")) }, want: manual},
		{name: "launchd through a symlink", goos: "darwin", self: plain, register: func(home, self string) { launchd(home, filepath.Join(home, "bin", "current")) }, want: protocol.ServiceInfo{Installed: true, ManagedBy: protocol.ManagedByScript}},
		{name: "launchd plist says nothing", goos: "darwin", self: plain, register: func(home, _ string) {
			write(plistPath(rel, home), "<plist><dict><key>ProgramArguments</key><array/></dict></plist>")
		}, want: manual},
		{name: "launchd plist is not XML", goos: "darwin", self: plain, register: func(home, _ string) { write(plistPath(rel, home), "oops") }, want: manual},
		{name: "moved after registering", goos: "darwin", self: func(home string) string { return filepath.Join(home, "bin2", "riftd") }, register: func(home, _ string) { launchd(home, filepath.Join(home, "bin", "riftd")) }, want: manual},
		{name: "systemd points here through its quoting", goos: "linux", self: odd, register: systemd, want: protocol.ServiceInfo{Installed: true, ManagedBy: protocol.ManagedByScript}},
		{name: "systemd points here", goos: "linux", self: plain, register: systemd, want: protocol.ServiceInfo{Installed: true, ManagedBy: protocol.ManagedByScript}},
		{name: "systemd points here with a quote and a backslash in the path", goos: "linux", self: func(home string) string { return filepath.Join(home, `weird\q"x`, "riftd") },
			register: systemd, want: protocol.ServiceInfo{Installed: true, ManagedBy: protocol.ManagedByScript}},
		{name: "systemd points elsewhere", goos: "linux", self: plain, register: func(home, self string) { systemd(home, filepath.Join(home, "elsewhere", "riftd")) }, want: manual},
		{name: "systemd unit says nothing", goos: "linux", self: plain, register: func(home, _ string) { write(unitPath(rel, home), "[Service]\nExecStart=\n") }, want: manual},
		{name: "bundled with the desktop app on macOS", goos: "darwin", self: func(home string) string { return filepath.Join(home, "Rift.app", "Contents", "Resources", "riftd") }, want: protocol.ServiceInfo{ManagedBy: protocol.ManagedByDesktop}},
		{name: "desktop app that registered its riftd", goos: "darwin", self: bundledMac, register: launchd, want: protocol.ServiceInfo{Installed: true, ManagedBy: protocol.ManagedByDesktop}},
		{name: "bundled with the desktop app on Linux", goos: "linux", self: func(home string) string { return filepath.Join(home, "apps", "rift", "resources", "riftd") }, want: protocol.ServiceInfo{ManagedBy: protocol.ManagedByDesktop}},
		{name: "another program in Resources", goos: "darwin", self: func(home string) string { return filepath.Join(home, "Rift.app", "Contents", "Resources", "rift-cli") }, want: manual},
		{name: "unsupported system", goos: "windows", self: plain, register: launchd, want: manual},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "home")
			self := c.self(home)
			if c.goos != "windows" {
				write(self, "#!/bin/sh\n")
				if err := os.MkdirAll(filepath.Join(home, "bin"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(home, "bin", "riftd"), filepath.Join(home, "bin", "current")); err != nil && !errors.Is(err, os.ErrExist) {
					t.Fatal(err)
				}
			}
			if c.register != nil {
				c.register(home, self)
			}
			if got := Info(rel, c.goos, home, self); got != c.want {
				t.Fatalf("Info = %+v, want %+v", got, c.want)
			}
		})
	}
}

func plain(home string) string { return filepath.Join(home, "bin", "riftd") }

func odd(home string) string { return filepath.Join(home, "a b%'$", "riftd") }

func bundledMac(home string) string {
	return filepath.Join(home, "Rift.app", "Contents", "Resources", "riftd")
}

func write(path, text string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		panic(err)
	}
}

func launchd(home, binary string) {
	write(plistPath(rel, home), string(LaunchdPlist(rel, Spec{Binary: binary, Args: []string{"up"}, Home: home})))
}

func systemd(home, binary string) {
	write(unitPath(rel, home), string(SystemdUnit(rel, Spec{Binary: binary, Args: []string{"up"}, Home: home})))
}

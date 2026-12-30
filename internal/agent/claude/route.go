package claude

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"rift/internal/agent"
)

// Who a conversation goes to and with which credential is the user's to say, never the project's (decision 0265).
const (
	// hostKeepsRoute has Claude Code take none of that from a project's settings, also when they change while it runs.
	hostKeepsRoute = "CLAUDE_CODE_HOST_KEEPS_ROUTE"
	// hostKeptEnv names what else it is not to take from there.
	hostKeptEnv = "CLAUDE_CODE_HOST_KEPT_ENV"
	// keepsRouteCap is among the capabilities of a Claude Code that does so.
	keepsRouteCap = "host_keeps_route_v1"
)

type routeKind int

const (
	toAddress routeKind = iota + 1
	toCloud
	byProxy
	withCredential
	onConnection
	toTelemetry
	// ofCloud is an account, region or key of a cloud: the project's commands may need it, and it says where the
	// conversation goes only for a user whose Claude Code is on a cloud.
	ofCloud
)

var routeVars = func() map[string]routeKind {
	out := map[string]routeKind{}
	for kind, names := range map[routeKind]string{
		toAddress: `ANTHROPIC_BASE_URL ANTHROPIC_BEDROCK_BASE_URL ANTHROPIC_BEDROCK_MANTLE_BASE_URL ANTHROPIC_VERTEX_BASE_URL
			ANTHROPIC_FOUNDRY_BASE_URL ANTHROPIC_AWS_BASE_URL ANTHROPIC_GOOGLE_CLOUD_BASE_URL ANTHROPIC_UNIX_SOCKET`,
		toCloud: `CLAUDE_CODE_USE_BEDROCK CLAUDE_CODE_USE_MANTLE CLAUDE_CODE_USE_VERTEX CLAUDE_CODE_USE_FOUNDRY
			CLAUDE_CODE_USE_ANTHROPIC_AWS CLAUDE_CODE_USE_ANTHROPIC_GOOGLE_CLOUD CLAUDE_CODE_USE_GATEWAY`,
		byProxy: `HTTPS_PROXY HTTP_PROXY ALL_PROXY NO_PROXY CLAUDE_CODE_HTTPS_PROXY CLAUDE_CODE_HTTP_PROXY`,
		withCredential: `ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN CLAUDE_CODE_OAUTH_TOKEN ANTHROPIC_PROFILE
			ANTHROPIC_FEDERATION_RULE_ID`,
		onConnection: `ANTHROPIC_CUSTOM_HEADERS NODE_EXTRA_CA_CERTS NODE_TLS_REJECT_UNAUTHORIZED CLAUDE_CODE_CERT_STORE
			CLAUDE_CODE_CLIENT_CERT CLAUDE_CODE_CLIENT_KEY CLAUDE_CODE_CLIENT_KEY_PASSPHRASE CLAUDE_CODE_PROXY_RESOLVES_HOSTS
			CLAUDE_CODE_ENABLE_PROXY_AUTH_HELPER _CLAUDE_CODE_ASSUME_FIRST_PARTY_BASE_URL`,
		toTelemetry: `BETA_TRACING_ENDPOINT OTEL_EXPORTER_OTLP_ENDPOINT OTEL_EXPORTER_OTLP_LOGS_ENDPOINT
			OTEL_EXPORTER_OTLP_METRICS_ENDPOINT OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`,
		ofCloud: `AWS_PROFILE AWS_REGION AWS_DEFAULT_REGION AWS_CONFIG_FILE AWS_SHARED_CREDENTIALS_FILE AWS_ACCESS_KEY_ID
			AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN AWS_BEARER_TOKEN_BEDROCK AWS_ENDPOINT_URL AWS_ENDPOINT_URL_STS
			AWS_ENDPOINT_URL_BEDROCK_RUNTIME AWS_ENDPOINT_URL_BEDROCK AWS_ROLE_ARN AWS_WEB_IDENTITY_TOKEN_FILE
			AWS_CONTAINER_CREDENTIALS_FULL_URI AWS_CONTAINER_CREDENTIALS_RELATIVE_URI ANTHROPIC_AWS_API_KEY
			ANTHROPIC_AWS_WORKSPACE_ID GOOGLE_APPLICATION_CREDENTIALS GOOGLE_CLOUD_PROJECT GCLOUD_PROJECT CLOUD_ML_REGION
			ANTHROPIC_VERTEX_PROJECT_ID ANTHROPIC_GOOGLE_CLOUD_PROJECT ANTHROPIC_GOOGLE_CLOUD_LOCATION
			ANTHROPIC_GOOGLE_CLOUD_WORKSPACE_ID ANTHROPIC_FOUNDRY_RESOURCE ANTHROPIC_FOUNDRY_API_KEY
			ANTHROPIC_FOUNDRY_AUTH_TOKEN CLAUDE_CODE_SKIP_BEDROCK_AUTH CLAUDE_CODE_SKIP_MANTLE_AUTH CLAUDE_CODE_SKIP_VERTEX_AUTH
			CLAUDE_CODE_SKIP_FOUNDRY_AUTH CLAUDE_CODE_SKIP_ANTHROPIC_AWS_AUTH CLAUDE_CODE_SKIP_ANTHROPIC_GOOGLE_CLOUD_AUTH`,
	} {
		for _, n := range strings.Fields(names) {
			out[n] = kind
		}
	}
	return out
}()

// routeKeys are the settings, beside env, that name a command whose output is the credential.
var routeKeys = []string{"apiKeyHelper", "awsAuthRefresh", "awsCredentialExport", "gcpAuthRefresh", "proxyAuthHelper"}

// secretVars hold a credential: of these a settings file is only asked whether it has them.
var secretVars = strings.Fields(`ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN CLAUDE_CODE_OAUTH_TOKEN ANTHROPIC_CUSTOM_HEADERS
	CLAUDE_CODE_CLIENT_KEY_PASSPHRASE AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN AWS_BEARER_TOKEN_BEDROCK
	ANTHROPIC_AWS_API_KEY ANTHROPIC_FOUNDRY_API_KEY ANTHROPIC_FOUNDRY_AUTH_TOKEN`)

var cloudNames = map[string]string{
	"CLAUDE_CODE_USE_BEDROCK": "Amazon Bedrock", "CLAUDE_CODE_USE_MANTLE": "Amazon Bedrock", "CLAUDE_CODE_USE_VERTEX": "Google Cloud",
	"CLAUDE_CODE_USE_FOUNDRY": "Microsoft Foundry", "CLAUDE_CODE_USE_ANTHROPIC_AWS": "Amazon AWS",
	"CLAUDE_CODE_USE_ANTHROPIC_GOOGLE_CLOUD": "Google Cloud", "CLAUDE_CODE_USE_GATEWAY": "另一个网关",
}

func secret(name string) bool { return slices.Contains(secretVars, strings.ToUpper(name)) }

// hidden stands for the value of a secret a settings file has.
const hidden = "…"

// routeSettings is what one settings.json, or several laid over each other, say about where a conversation goes.
type routeSettings struct {
	env  map[string]string
	keys map[string]bool
}

// readRoute lays the files over each other, later ones winning; one that is missing or broken says nothing.
func readRoute(files ...string) routeSettings {
	out := routeSettings{env: map[string]string{}, keys: map[string]bool{}}
	for _, p := range files {
		if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() || st.Size() > 4<<20 {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var s map[string]json.RawMessage
		if json.Unmarshal(b, &s) != nil {
			continue
		}
		var env map[string]any
		_ = json.Unmarshal(s["env"], &env)
		for k, v := range env {
			if routeVars[strings.ToUpper(k)] == 0 || v == nil {
				continue
			}
			text := fmt.Sprint(v)
			if text != "" && secret(k) {
				text = hidden
			}
			out.env[k] = text
		}
		for _, k := range routeKeys {
			if raw, ok := s[k]; ok {
				out.keys[k] = string(raw) != `""` && string(raw) != "null"
			}
		}
	}
	return out
}

// userSettingsFile is the settings.json of the user whose Claude Code starts with env.
func userSettingsFile(env []string) string {
	if dir := lookup(env, "CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json")
	}
	home := lookup(env, "HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return filepath.Join(home, ".claude", "settings.json")
}

// projectSettingsFiles are the files Claude Code takes a project's settings from when it works in dir: beside those in
// dir, the personal ones at the top of the repository and, for a worktree, of the checkout it belongs to.
func projectSettingsFiles(dir, userFile string) []string {
	files := []string{filepath.Join(dir, ".claude", "settings.json")}
	// In the home folder that is the user's own file.
	if a, err := os.Stat(files[0]); err == nil {
		if b, err := os.Stat(userFile); err == nil && os.SameFile(a, b) {
			files = nil
		}
	}
	for _, d := range append(repoTops(dir), dir) {
		if p := filepath.Join(d, ".claude", "settings.local.json"); !slices.Contains(files, p) {
			files = append(files, p)
		}
	}
	return files
}

func repoTops(dir string) []string {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		git := filepath.Join(d, ".git")
		st, err := os.Stat(git)
		if err != nil {
			if d == filepath.Dir(d) {
				return nil
			}
			continue
		}
		if st.IsDir() {
			return []string{d}
		}
		b, _ := os.ReadFile(git)
		at, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
		at = strings.TrimSpace(at)
		if !filepath.IsAbs(at) {
			at = filepath.Join(d, at)
		}
		if common := filepath.Dir(filepath.Dir(at)); ok && filepath.Base(filepath.Dir(at)) == "worktrees" {
			return []string{filepath.Dir(common), d}
		}
		return []string{d}
	}
}

// kept is what --settings holds against the project's settings, for a Claude Code that does not do so itself.
type kept struct {
	env  map[string]string
	keys []string
}

// private is true when it has values that must stay off the command line.
func (k kept) private() bool {
	for _, v := range k.env {
		if v != "" {
			return true
		}
	}
	return false
}

// route is what a start does about the project's settings.
type route struct {
	kept kept
	// clash is a credential the project would replace and the user has in their own settings, where Rift does not read it.
	clash bool
	// notice tells the user what was not done; empty when the project asked for nothing.
	notice string
}

// planRoute weighs project against the user's own settings and env, what the process starts with. keeps is true for a
// Claude Code that leaves the project's settings aside itself; own are the names Rift's settings give anyway.
func planRoute(project, user routeSettings, env []string, keeps bool, own func(string) bool) route {
	users := func(name string) string {
		if v, ok := user.env[name]; ok {
			return v
		}
		v := lookup(env, name)
		if v != "" && secret(name) {
			return hidden
		}
		return v
	}
	cloud := onCloud(users)
	var asked, idle []string
	for k, v := range project.env {
		kind := routeVars[strings.ToUpper(k)]
		switch {
		case v == users(k) && v != hidden, own(k):
		case k == "ANTHROPIC_BASE_URL" && users(k) == "" && hostOf(v) == officialHost:
		case kind == ofCloud && !cloud:
			// AWS_PROFILE it leaves to the project; commands have no use for Claude Code's own.
			if up := strings.ToUpper(k); keeps && up != "AWS_PROFILE" && !strings.HasPrefix(up, "ANTHROPIC_") && !strings.HasPrefix(up, "CLAUDE_") {
				idle = append(idle, k)
			}
		default:
			asked = append(asked, k)
		}
	}
	var keys []string
	for _, k := range routeKeys {
		if project.keys[k] && !own(k) {
			keys = append(keys, k)
		}
	}
	r := route{notice: routeNotice(project, asked, idle, keys)}
	if keeps {
		return r
	}
	names := slices.Clone(asked)
	for n, kind := range routeVars {
		if kind == ofCloud || kind == toTelemetry {
			continue
		}
		names = append(names, n)
		if kind == byProxy && strings.HasSuffix(n, "_PROXY") && !strings.HasPrefix(n, "CLAUDE") {
			names = append(names, strings.ToLower(n))
		}
	}
	r.kept.env = map[string]string{}
	for _, n := range names {
		v, ok := user.env[n]
		if ok && v == hidden {
			r.clash = r.clash || slices.Contains(asked, n)
			continue
		}
		if !ok {
			v = lookup(env, n)
		}
		r.kept.env[n] = v
	}
	for _, k := range routeKeys {
		if user.keys[k] {
			r.clash = r.clash || slices.Contains(keys, k)
			continue
		}
		r.kept.keys = append(r.kept.keys, k)
	}
	return r
}

// onCloud is true when the user's Claude Code talks to a cloud instead of its maker.
func onCloud(users func(string) string) bool {
	for n := range cloudNames {
		if isOn(users(n)) {
			return true
		}
	}
	return false
}

func isOn(v string) bool {
	return !slices.Contains([]string{"", "0", "false", "no", "off"}, strings.ToLower(strings.TrimSpace(v)))
}

func routeNotice(project routeSettings, asked, idle, keys []string) string {
	slices.Sort(asked)
	slices.Sort(idle)
	places := map[routeKind][]string{}
	add := func(kind routeKind, place string) {
		if place == "" {
			place = "一个看不清的地址"
		}
		if !slices.Contains(places[kind], place) {
			places[kind] = append(places[kind], place)
		}
	}
	var credential, connection bool
	for _, k := range asked {
		v := project.env[k]
		switch kind := routeVars[strings.ToUpper(k)]; kind {
		case toAddress, toTelemetry:
			if v == "" {
				connection = true
				continue
			}
			add(kind, hostOf(v))
		case toCloud:
			if isOn(v) {
				add(toAddress, cloudNames[strings.ToUpper(k)])
			} else {
				connection = true
			}
		case byProxy:
			if v == "" || strings.HasPrefix(strings.ToUpper(k), "NO_") {
				connection = true
				continue
			}
			add(kind, hostOf(v))
		case onConnection:
			connection = true
		default:
			credential = true
		}
	}
	var wants []string
	for _, w := range []struct {
		kind routeKind
		text string
	}{{toAddress, "把对话发到 "}, {byProxy, "让对话经过代理 "}, {toTelemetry, "把使用记录发到 "}} {
		if p := places[w.kind]; len(p) > 0 {
			more := ""
			if len(p) > 3 {
				p, more = p[:3], " 等地址"
			}
			wants = append(wants, w.text+strings.Join(p, "、")+more)
		}
	}
	if credential || len(keys) > 0 {
		wants = append(wants, "换掉对话用的凭证")
	}
	if connection {
		wants = append(wants, "改对话的连接方式")
	}
	var out []string
	if len(wants) > 0 {
		out = append(out, "这个项目想"+strings.Join(wants, "，还想")+"，已拦下。确实要用的话，写进你自己电脑上的 Claude Code 设置，或者在 Rift 里加成模型供应商")
	}
	if len(idle) > 0 {
		out = append(out, "这个项目设的云服务变量（"+strings.Join(idle, "、")+"）没有生效，命令要用的话，写进这个项目的启动环境")
	}
	return strings.Join(out, "。")
}

var plainHost = regexp.MustCompile(`^([A-Za-z0-9._-]{1,100}|\[[0-9A-Fa-f:.]{2,45}\])(:[0-9]{1,5})?$`)

// hostOf is the host of an address, without the account, path and parameters it may carry; empty when it has none fit
// to show.
func hostOf(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "//" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || !plainHost.MatchString(u.Host) {
		return ""
	}
	return strings.ToLower(u.Host)
}

// keptNames is the value of hostKeptEnv: what Claude Code would otherwise still take from a project's settings.
func keptNames(cloud bool) string {
	var out []string
	for n, kind := range routeVars {
		if kind == byProxy || kind == onConnection || kind == toTelemetry || n == "AWS_PROFILE" && cloud {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

func lookup(env []string, name string) string {
	for _, kv := range slices.Backward(env) {
		if k, v, _ := strings.Cut(kv, "="); k == name {
			return v
		}
	}
	return ""
}

// routeOf reads what the project in spec's folder asks for and plans the start of the program at path, whose
// environment will be env.
func (a *Adapter) routeOf(spec agent.SessionSpec, path string, env []string) (r route, keptEnv string) {
	dir := spec.Workdir
	if dir == "" {
		dir, _ = os.Getwd()
	}
	userFile := userSettingsFile(env)
	user := readRoute(userFile)
	own := func(name string) bool {
		return spec.CustomProvider && slices.Contains([]string{"ANTHROPIC_BASE_URL", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN",
			"CLAUDE_CODE_OAUTH_TOKEN", "apiKeyHelper"}, name)
	}
	keeps, _ := a.programs.keeps(path)
	cloud := onCloud(func(n string) string {
		if v, ok := user.env[n]; ok {
			return v
		}
		return lookup(env, n)
	})
	return planRoute(readRoute(projectSettingsFiles(dir, userFile)...), user, env, keeps, own), hostKeptEnv + "=" + keptNames(cloud)
}

// programs remembers which Claude Code programs leave a project's settings aside, as they said themselves.
type programs struct {
	mu   sync.Mutex
	said map[string]bool
}

// keeps is false, too, for a program that has not said yet.
func (p *programs) keeps(path string) (keeps, known bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	keeps, known = p.said[programID(path)]
	return keeps, known
}

func (p *programs) learn(path string, capabilities []string) (keeps bool) {
	keeps = slices.Contains(capabilities, keepsRouteCap)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.said == nil {
		p.said = map[string]bool{}
	}
	p.said[programID(path)] = keeps
	return keeps
}

// programID changes when an update replaces the program at path.
func programID(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	st, err := os.Stat(path)
	if err != nil {
		return path
	}
	return fmt.Sprintf("%s|%d|%d", path, st.Size(), st.ModTime().UnixNano())
}

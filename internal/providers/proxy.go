package providers

import (
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/http/httpproxy"
)

const loopbackHost = "127.0.0.1"

// proxied makes base send through the proxies env names, as Claude Code itself would. bypass is what the agent's
// environment needs besides, so that its requests to the entry do not go to the proxy; nil when env names none.
func proxied(base *http.Client, env []string) (client *http.Client, bypass []string) {
	vars := map[string]string{}
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); v != "" {
			vars[strings.ToUpper(k)] = v
		}
	}
	cfg := httpproxy.Config{HTTPProxy: vars["HTTP_PROXY"], HTTPSProxy: vars["HTTPS_PROXY"], NoProxy: vars["NO_PROXY"]}
	if cfg.HTTPProxy == "" && cfg.HTTPSProxy == "" {
		return base, nil
	}
	tr, ok := base.Transport.(*http.Transport)
	if !ok {
		tr = http.DefaultTransport.(*http.Transport)
	}
	tr = tr.Clone()
	pick := cfg.ProxyFunc()
	tr.Proxy = func(r *http.Request) (*url.URL, error) { return pick(r.URL) }
	c := *base
	c.Transport = tr
	no := loopbackHost
	if cfg.NoProxy != "" {
		no = cfg.NoProxy + "," + no
	}
	return &c, []string{"NO_PROXY=" + no, "no_proxy=" + no}
}

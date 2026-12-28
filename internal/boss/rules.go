package boss

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"rift/internal/protocol"
)

const (
	maxRepos      = 50
	maxDevices    = 100
	maxExtensions = 200
	maxRuleLine   = 200
	// maxSynced is more categories than devices could have made on their own at the same time.
	maxSynced = 200
	maxN      = 1 << 40
)

var (
	categoryIDs = regexp.MustCompile(`^(work|personal|c_[0-9a-f]{12})$`)
	hostName    = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)
)

// rule is what other devices are told of k.
func rule(k kept) protocol.CategoryRule {
	return protocol.CategoryRule{ID: k.ID, N: k.N, Name: k.Name, Repos: append([]string{}, k.Repos...),
		Devices: append([]string{}, k.Devices...), Extensions: append([]string{}, k.Extensions...)}
}

func written(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// same is whether a and b say the same, however often they were changed.
func same(a, b protocol.CategoryRule) bool {
	a.N, b.N = 0, 0
	return written(a) == written(b)
}

// ahead orders two rules of one category: the later change first, then the stricter, then any order that is the same
// everywhere, so that all devices end up with one.
func ahead(a, b protocol.CategoryRule) int {
	many := func(r protocol.CategoryRule) int {
		if len(r.Devices) == 0 {
			return maxDevices + 1
		}
		return len(r.Devices)
	}
	return cmp.Or(cmp.Compare(b.N, a.N), cmp.Compare(many(a), many(b)), cmp.Compare(len(b.Repos), len(a.Repos)), cmp.Compare(written(a), written(b)))
}

// list cleans what the user picked: sorted, each once, so that equal picks are written the same.
func list(in []string, limit int, what string, clean func(string) (string, error)) ([]string, error) {
	out := []string{}
	for _, x := range in {
		v, err := clean(strings.TrimSpace(x))
		if err != nil {
			return nil, err
		}
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	if len(out) > limit {
		return nil, &ValidationError{fmt.Sprintf("%s最多 %d 个", what, limit)}
	}
	slices.Sort(out)
	return out, nil
}

// repoPrefix turns what the user wrote or pasted, a whole git address too, into how a project's address begins.
func repoPrefix(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	s := strings.ToLower(raw)
	bad := &ValidationError{"看不懂这个仓库地址，请写成 code.example.com/team 这样"}
	if _, rest, ok := strings.Cut(s, "://"); ok {
		s = rest
	} else if user, rest, ok := strings.Cut(s, "@"); ok && !strings.Contains(user, "/") {
		s = strings.Replace(user+"@"+rest, ":", "/", 1)
	}
	host, p, _ := strings.Cut(s, "/")
	if i := strings.LastIndex(host, "@"); i >= 0 {
		if strings.Contains(host[:i], ":") {
			return "", &ValidationError{"仓库地址里不要带用户名、密码或令牌"}
		}
		host = host[i+1:]
	}
	host, _, _ = strings.Cut(host, ":")
	s = strings.TrimSuffix(strings.Trim(path.Clean("/"+p), "/"), ".git")
	if !hostName.MatchString(host) || strings.ContainsAny(s, "?#@ \t\\*") || len(raw) > maxRuleLine {
		return "", bad
	}
	return strings.TrimSuffix(host+"/"+s, "/"), nil
}

func applyRule(c *protocol.Category, ch protocol.CategoryChange) (err error) {
	if ch.Repos != nil {
		if c.Repos, err = list(*ch.Repos, maxRepos, "仓库地址", repoPrefix); err != nil {
			return err
		}
	}
	if ch.Devices != nil {
		if c.Devices, err = list(*ch.Devices, maxDevices, "设备", func(id string) (string, error) {
			if len(id) > maxRuleLine {
				return "", &ValidationError{"不认识的设备"}
			}
			return id, nil
		}); err != nil {
			return err
		}
	}
	if ch.Extensions != nil {
		if c.Extensions, err = list(*ch.Extensions, maxExtensions, "技能和 MCP", func(key string) (string, error) {
			kind, name, _ := strings.Cut(key, ":")
			if kind != "skill" && kind != "mcp" || name == "" || len(key) > maxRuleLine {
				return "", &ValidationError{"技能和 MCP 要写成 skill:名字 或 mcp:名字"}
			}
			return key, nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// OfRepo is the category the longest beginning of a repository's address belongs to; empty when none fits.
func (s *Store) OfRepo(repo string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ofRepo(repo)
}

func (s *Store) ofRepo(repo string) string {
	id, long := "", 0
	if repo == "" {
		return ""
	}
	for _, k := range s.list {
		for _, p := range k.Repos {
			if len(p) > long && (repo == p || strings.HasPrefix(repo, p+"/")) {
				id, long = k.ID, len(p)
			}
		}
	}
	return id
}

// Sorts is whether any category goes by the addresses of repositories.
func (s *Store) Sorts() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.list, func(k kept) bool { return len(k.Repos) > 0 })
}

// Forget starts over with nothing of the account that was.
func (s *Store) Forget() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.told = nil
	return s.save(usual())
}

func (s *Store) rules() []protocol.CategoryRule {
	out := []protocol.CategoryRule{}
	for _, k := range s.list {
		if k.N > 0 {
			out = append(out, rule(k))
		}
	}
	slices.SortFunc(out, func(a, b protocol.CategoryRule) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// sound is r as this device would have written it, or not at all.
func sound(r protocol.CategoryRule) (protocol.CategoryRule, bool) {
	c := protocol.Category{ID: r.ID, Name: strings.TrimSpace(r.Name)}
	if !categoryIDs.MatchString(r.ID) || r.N < 1 || r.N > maxN || named(c.Name, "") != nil {
		return r, false
	}
	if applyRule(&c, protocol.CategoryChange{Repos: &r.Repos, Devices: &r.Devices, Extensions: &r.Extensions}) != nil {
		return r, false
	}
	return rule(kept{Category: c, N: r.N}), true
}

// Merge takes in what another device knows and returns what this one knew before.
func (s *Store) Merge(in protocol.CategorySync) (protocol.CategorySync, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.said()
	if len(in.Rules) > maxSynced {
		return before, &ValidationError{"总管太多"}
	}
	next, changed, bosses := slices.Clone(s.list), false, false
	for _, raw := range in.Rules {
		r, ok := sound(raw)
		if !ok {
			continue
		}
		i := slices.IndexFunc(next, func(k kept) bool { return k.ID == r.ID })
		if i < 0 {
			next = append(next, kept{Category: protocol.Category{ID: r.ID, Ways: steady(r.Name + "总管")}})
			i = len(next) - 1
		}
		mine := rule(next[i])
		if written(mine) == written(r) {
			continue
		}
		clash := mine.N == r.N
		if ahead(r, mine) < 0 {
			next[i].Name, next[i].Repos, next[i].Devices, next[i].Extensions, next[i].N = r.Name, r.Repos, r.Devices, r.Extensions, r.N
			next[i].Clash, changed = clash, true
			// What it was here is not what it was before the change that counts now.
			next[i].Before = nil
		} else if clash && !next[i].Clash {
			next[i].Clash, changed = true, true
		}
	}
	for _, raw := range in.Bosses {
		r, ok := soundBoss(raw)
		i := slices.IndexFunc(next, func(k kept) bool { return k.ID == r.ID })
		if ok && i >= 0 && s.meetBoss(&next[i], r) {
			changed, bosses = true, true
		}
	}
	if !changed {
		return before, nil
	}
	if err := s.save(next); err != nil {
		return before, err
	}
	// Whoever told this may not reach the others.
	s.nudge()
	if bosses {
		s.changed()
	}
	return before, nil
}

func (s *Store) nudge() {
	if s.Nudge != nil {
		go s.Nudge()
	}
}

// lookAgain is how often devices compare when neither has told the other of a change.
const lookAgain = 10 * time.Minute

type agreed struct {
	said string
	at   time.Time
}

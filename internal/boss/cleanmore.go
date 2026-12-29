package boss

import (
	"fmt"
	"time"

	"rift/internal/protocol"
)

// What the user may have cleaned beyond the usual (decision 0241).

const (
	minIdle = 24
	maxIdle = 90 * 24
)

func (k *kept) moreRule() *protocol.CleanMoreRule {
	if k.MoreN == 0 || k.CleanMore == nil {
		return nil
	}
	return &protocol.CleanMoreRule{N: k.MoreN, How: *k.CleanMore}
}

func moreOf(k kept) *protocol.CleanMore {
	c := protocol.CleanMore{}
	if k.CleanMore != nil {
		c = *k.CleanMore
	}
	return &c
}

// setMore says whether that is a change. Whatever has more be cleaned begins now: what was over before is for the user to
// look at.
func (k *kept) setMore(ch protocol.CleanMoreChange) (bool, error) {
	was := moreOf(*k)
	c := *was
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if h := ch.IdleHours; h != nil && *h != c.IdleHours {
		switch {
		case *h == 0:
			c.IdleSince = ""
		case *h < minIdle || *h > maxIdle:
			return false, &ValidationError{fmt.Sprintf("没点“没问题”的多久后清，要在 1 到 %d 天之间", maxIdle/24)}
		case c.IdleHours == 0 || *h < c.IdleHours:
			c.IdleSince = now
		}
		c.IdleHours = *h
	}
	if ch.Match != nil && *ch.Match != c.Match {
		c.Match, c.MatchSince = *ch.Match, ""
		if c.Match {
			c.MatchSince = now
		}
	}
	if c == *was {
		return false, nil
	}
	k.CleanMore, k.MoreN = &c, k.MoreN+1
	return true, nil
}

// meetMore takes the later of two; of two changes made at once, of each rule what cleans less.
func (k *kept) meetMore(r *protocol.CleanMoreRule) {
	if r == nil || r.N < k.MoreN {
		return
	}
	c := r.How
	if r.N == k.MoreN {
		c = lessOf(c, *moreOf(*k))
	}
	k.CleanMore, k.MoreN = &c, r.N
}

func lessOf(a, b protocol.CleanMore) protocol.CleanMore {
	var c protocol.CleanMore
	if a.IdleHours > 0 && b.IdleHours > 0 {
		c.IdleHours, c.IdleSince = max(a.IdleHours, b.IdleHours), later(a.IdleSince, b.IdleSince)
	}
	if a.Match && b.Match {
		c.Match, c.MatchSince = true, later(a.MatchSince, b.MatchSince)
	}
	return c
}

// later goes by the time, not by how it is written; of the same time written in two ways it always takes the same one.
func later(a, b string) string {
	x, _ := time.Parse(time.RFC3339, a)
	y, _ := time.Parse(time.RFC3339, b)
	if x.Equal(y) {
		return max(a, b)
	}
	if x.After(y) {
		return a
	}
	return b
}

func soundMore(r *protocol.CleanMoreRule) bool {
	if r == nil {
		return true
	}
	since := func(on bool, s string) bool {
		_, err := time.Parse(time.RFC3339, s)
		return on && err == nil || !on && s == ""
	}
	c := r.How
	return r.N >= 1 && r.N <= maxN && (c.IdleHours == 0 || c.IdleHours >= minIdle && c.IdleHours <= maxIdle) &&
		since(c.IdleHours > 0, c.IdleSince) && since(c.Match, c.MatchSince)
}

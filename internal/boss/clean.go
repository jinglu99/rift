package boss

import (
	"cmp"
	"fmt"
	"time"

	"rift/internal/protocol"
)

const (
	usualAfter = 24
	maxAfter   = 30 * 24
)

func (k *kept) cleanRule() *protocol.CleanRule {
	if k.CleanN == 0 || k.Clean == nil {
		return nil
	}
	return &protocol.CleanRule{N: k.CleanN, How: *k.Clean}
}

func cleanOf(k kept) *protocol.AutoClean {
	c := protocol.AutoClean{AfterHours: usualAfter}
	if k.Clean != nil {
		c = *k.Clean
	}
	return &c
}

// setClean says whether that is a change. Turning it on begins now: what was done before is for the user to look at.
func (k *kept) setClean(ch protocol.CleanChange) (bool, error) {
	was := cleanOf(*k)
	c := *was
	if ch.AfterHours != nil {
		if *ch.AfterHours < 1 || *ch.AfterHours > maxAfter {
			return false, &ValidationError{fmt.Sprintf("做完多久再清要在 1 小时到 %d 天之间", maxAfter/24)}
		}
		c.AfterHours = *ch.AfterHours
	}
	if ch.On != nil && *ch.On != c.On {
		c.On, c.Since = *ch.On, ""
		if c.On {
			c.Since = time.Now().UTC().Format(time.RFC3339Nano)
		}
	}
	if c == *was {
		return false, nil
	}
	k.Clean, k.CleanN = &c, k.CleanN+1
	return true, nil
}

// meetClean takes the later of two; of two changes made at once, the one that cleans less.
func (k *kept) meetClean(r *protocol.CleanRule) {
	if r == nil || r.N < k.CleanN || r.N == k.CleanN && !cleansLess(r.How, *cleanOf(*k)) {
		return
	}
	c := r.How
	k.Clean, k.CleanN = &c, r.N
}

func cleansLess(a, b protocol.AutoClean) bool {
	if a.On != b.On {
		return !a.On
	}
	return cmp.Or(cmp.Compare(b.AfterHours, a.AfterHours), cmp.Compare(b.Since, a.Since)) < 0
}

func soundClean(r *protocol.CleanRule) bool {
	if r == nil {
		return true
	}
	c := r.How
	_, err := time.Parse(time.RFC3339, c.Since)
	return r.N >= 1 && r.N <= maxN && c.AfterHours >= 1 && c.AfterHours <= maxAfter && (err == nil || !c.On && c.Since == "")
}

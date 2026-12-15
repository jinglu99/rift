package terminal

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// sessionGroups lists the process groups in session sid.
func sessionGroups(sid int) ([]int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	var groups []int
	seen := map[int]bool{}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		// The command name may hold spaces and parentheses; the fields after it are state ppid pgrp session.
		f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
		if len(f) < 4 {
			continue
		}
		pgrp, _ := strconv.Atoi(f[2])
		session, _ := strconv.Atoi(f[3])
		if session == sid && pgrp > 0 && !seen[pgrp] {
			seen[pgrp] = true
			groups = append(groups, pgrp)
		}
	}
	return groups, nil
}

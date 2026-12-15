package terminal

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// sessionGroups lists the process groups in session sid.
func sessionGroups(sid int) ([]int, error) {
	// macOS ps has no session id column; ask the kernel per process instead.
	out, err := exec.Command("/bin/ps", "-A", "-o", "pid=,pgid=").Output()
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	var groups []int
	seen := map[int]bool{}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		pgrp, _ := strconv.Atoi(f[1])
		if s, err := syscall.Getsid(pid); err != nil || s != sid || pgrp <= 0 || seen[pgrp] {
			continue
		}
		seen[pgrp] = true
		groups = append(groups, pgrp)
	}
	return groups, nil
}

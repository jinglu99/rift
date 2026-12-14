// Package sysload reads this machine's CPU, memory and disk load for /v1/info (decision 0016).
package sysload

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const gib = 1 << 30

// Load is a snapshot; percentages are 0–100, memory is in GiB.
type Load struct {
	CPU        float64
	MemUsedGB  float64
	MemTotalGB float64
	Disk       float64
}

// Sampler caches readings because every /v1/info call would otherwise spawn processes.
type Sampler struct {
	DiskPath string
	TTL      time.Duration
	Read     func(ctx context.Context, diskPath string) Load

	mu   sync.Mutex
	at   time.Time
	last Load
}

func New(diskPath string) *Sampler {
	return &Sampler{DiskPath: diskPath, TTL: 5 * time.Second, Read: Read}
}

func (s *Sampler) Load(ctx context.Context) Load {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.at.IsZero() && time.Since(s.at) < s.TTL {
		return s.last
	}
	s.last, s.at = s.Read(ctx, s.DiskPath), time.Now()
	return s.last
}

// Read takes a fresh reading; a part that cannot be read stays zero.
func Read(ctx context.Context, diskPath string) Load {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var l Load
	if avg, err := loadAvg(ctx); err == nil {
		l.CPU = cpuPercent(avg, runtime.NumCPU())
	}
	if used, total, err := memory(ctx); err == nil {
		l.MemUsedGB, l.MemTotalGB = round1(float64(used)/gib), round1(float64(total)/gib)
	}
	if d, err := disk(diskPath); err == nil {
		l.Disk = d
	}
	return l
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// cpuPercent approximates usage from the 1-minute load average: the standard library has no portable CPU counters.
func cpuPercent(avg float64, cpus int) float64 {
	if cpus < 1 {
		cpus = 1
	}
	return math.Round(math.Min(100, math.Max(0, avg/float64(cpus)*100)))
}

func loadAvg(ctx context.Context) (float64, error) {
	if runtime.GOOS == "darwin" {
		out, err := exec.CommandContext(ctx, "/usr/sbin/sysctl", "-n", "vm.loadavg").Output()
		if err != nil {
			return 0, fmt.Errorf("sysctl vm.loadavg: %w", err)
		}
		return parseLoadAvg(strings.Trim(strings.TrimSpace(string(out)), "{} "))
	}
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, err
	}
	return parseLoadAvg(string(b))
}

func parseLoadAvg(s string) (float64, error) {
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0, fmt.Errorf("load average %q", s)
	}
	return strconv.ParseFloat(f[0], 64)
}

func memory(ctx context.Context) (used, total uint64, err error) {
	if runtime.GOOS == "darwin" {
		out, err := exec.CommandContext(ctx, "/usr/sbin/sysctl", "-n", "hw.memsize").Output()
		if err != nil {
			return 0, 0, fmt.Errorf("sysctl hw.memsize: %w", err)
		}
		total, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("hw.memsize: %w", err)
		}
		vm, err := exec.CommandContext(ctx, "/usr/bin/vm_stat").Output()
		if err != nil {
			return 0, 0, fmt.Errorf("vm_stat: %w", err)
		}
		return parseVMStat(string(vm), total)
	}
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, err
	}
	return parseMeminfo(string(b))
}

// parseMeminfo counts MemAvailable as free, which includes reclaimable page cache.
func parseMeminfo(s string) (used, total uint64, err error) {
	kb := map[string]uint64{}
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		if f := strings.Fields(rest); len(f) > 0 {
			if v, err := strconv.ParseUint(f[0], 10, 64); err == nil {
				kb[name] = v
			}
		}
	}
	total, avail := kb["MemTotal"], kb["MemAvailable"]
	if total == 0 || avail > total {
		return 0, 0, fmt.Errorf("meminfo without MemTotal/MemAvailable")
	}
	return (total - avail) * 1024, total * 1024, nil
}

// parseVMStat counts free, inactive and speculative pages as available, like Linux MemAvailable.
func parseVMStat(s string, total uint64) (used, tot uint64, err error) {
	var page uint64
	pages := map[string]uint64{}
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		line := sc.Text()
		if _, rest, ok := strings.Cut(line, "page size of "); ok {
			page, _ = strconv.ParseUint(strings.Fields(rest)[0], 10, 64)
			continue
		}
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if v, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(rest), "."), 10, 64); err == nil {
			pages[name] = v
		}
	}
	free := (pages["Pages free"] + pages["Pages inactive"] + pages["Pages speculative"]) * page
	if page == 0 || total == 0 || free > total {
		return 0, 0, fmt.Errorf("unexpected vm_stat output")
	}
	return total - free, total, nil
}

// disk reports used space like df: blocks reserved for root count as neither used nor available.
func disk(path string) (float64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, fmt.Errorf("statfs %s: %w", path, err)
	}
	return diskPercent(uint64(st.Blocks), uint64(st.Bfree), uint64(st.Bavail)), nil
}

func diskPercent(blocks, bfree, bavail uint64) float64 {
	used := blocks - bfree
	if used+bavail == 0 {
		return 0
	}
	return math.Round(float64(used) / float64(used+bavail) * 100)
}

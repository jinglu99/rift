package sysload

import (
	"context"
	"testing"
	"time"
)

const meminfo = `MemTotal:       16303428 kB
MemFree:          912340 kB
MemAvailable:    8151714 kB
Buffers:          123456 kB
`

const vmstat = `Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                                    22925.
Pages active:                                 966450.
Pages inactive:                               963587.
Pages speculative:                              6448.
Pages wired down:                             297585.
`

func TestParsers(t *testing.T) {
	used, total, err := parseMeminfo(meminfo)
	if err != nil || total != 16303428*1024 || used != (16303428-8151714)*1024 {
		t.Fatalf("meminfo = %d %d %v", used, total, err)
	}
	if _, _, err := parseMeminfo("MemFree: 1 kB\n"); err == nil {
		t.Fatal("meminfo without totals accepted")
	}

	const mem = 48 << 30
	used, total, err = parseVMStat(vmstat, mem)
	free := uint64(22925+963587+6448) * 16384
	if err != nil || total != mem || used != mem-free {
		t.Fatalf("vm_stat = %d %d %v", used, total, err)
	}
	if _, _, err := parseVMStat("Pages free: 1.\n", mem); err == nil {
		t.Fatal("vm_stat without page size accepted")
	}

	for _, c := range []struct {
		in   string
		want float64
	}{{"2.80 2.86 2.71", 2.8}, {"0.52 0.58 0.59 1/389 12345\n", 0.52}} {
		if got, err := parseLoadAvg(c.in); err != nil || got != c.want {
			t.Errorf("loadavg %q = %v %v", c.in, got, err)
		}
	}
	if _, err := parseLoadAvg(""); err == nil {
		t.Fatal("empty load average accepted")
	}
}

func TestPercentages(t *testing.T) {
	for _, c := range []struct {
		avg  float64
		cpus int
		want float64
	}{{2.8, 8, 35}, {20, 8, 100}, {0, 4, 0}, {1, 0, 100}} {
		if got := cpuPercent(c.avg, c.cpus); got != c.want {
			t.Errorf("cpuPercent(%v, %d) = %v, want %v", c.avg, c.cpus, got, c.want)
		}
	}
	// 1000 blocks, 400 free of which 50 are reserved for root: used 600 of 950 usable.
	if got := diskPercent(1000, 400, 350); got != 63 {
		t.Fatalf("disk = %v", got)
	}
	if got := diskPercent(0, 0, 0); got != 0 {
		t.Fatalf("empty disk = %v", got)
	}
}

func TestReadThisMachine(t *testing.T) {
	l := Read(context.Background(), t.TempDir())
	if l.MemTotalGB <= 0 || l.MemUsedGB <= 0 || l.MemUsedGB > l.MemTotalGB || l.Disk <= 0 || l.Disk > 100 || l.CPU < 0 || l.CPU > 100 {
		t.Fatalf("load = %+v", l)
	}
	if l := Read(context.Background(), "/does/not/exist"); l.Disk != 0 || l.MemTotalGB <= 0 {
		t.Fatalf("missing disk path = %+v", l)
	}
}

func TestSamplerCaches(t *testing.T) {
	n := 0
	s := &Sampler{TTL: time.Hour, Read: func(context.Context, string) Load { n++; return Load{CPU: float64(n)} }}
	if a, b := s.Load(context.Background()), s.Load(context.Background()); a.CPU != 1 || b.CPU != 1 {
		t.Fatalf("cached = %v %v", a, b)
	}
	s.TTL = 0
	if c := s.Load(context.Background()); c.CPU != 2 {
		t.Fatalf("expired = %v", c)
	}
}

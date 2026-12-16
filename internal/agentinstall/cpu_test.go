package agentinstall

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// qemu is /proc/cpuinfo of a VM on the default "QEMU Virtual CPU" model, which has no PCLMUL.
const qemu = `processor	: 0
model name	: QEMU Virtual CPU version 2.5+
flags		: fpu de pse tsc msr pae mce cx8 apic sep mtrr pge mca cmov pat pse36 clflush mmx fxsr sse sse2 ht syscall nx lm rep_good nopl cpuid extd_apicid tsc_known_freq pni ssse3 cx16 sse4_1 sse4_2 x2apic popcnt aes hypervisor lahf_lm

processor	: 1
model name	: QEMU Virtual CPU version 2.5+
flags		: fpu de pse tsc msr pae mce cx8 apic sep mtrr pge mca cmov pat pse36 clflush mmx fxsr sse sse2 ht syscall nx lm rep_good nopl cpuid extd_apicid tsc_known_freq pni ssse3 cx16 sse4_1 sse4_2 x2apic popcnt aes hypervisor lahf_lm
`

const host = `processor	: 0
flags		: fpu sse sse2 pclmulqdq ssse3 sse4_1 sse4_2 aes avx avx2
`

func TestMissingCPU(t *testing.T) {
	for _, c := range []struct {
		name, info string
		want       []string
	}{
		{"qemu default model", qemu, []string{"pclmulqdq"}},
		{"host passthrough", host, nil},
		// No flags line (not x86, or an unreadable format): nothing is claimed missing.
		{"no flags", "processor : 0\nmodel name : ARM\n", nil},
		{"pclmul only as part of another word", "flags : vpclmulqdq_x\n", []string{"pclmulqdq"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := MissingCPU(c.info, []string{"pclmulqdq"}); !slices.Equal(got, c.want) {
				t.Fatalf("missing = %v, want %v", got, c.want)
			}
		})
	}
}

func TestInstallRefusesAnAgentTheProcessorCannotRun(t *testing.T) {
	r := setup(t, map[string]string{"/agy.sh": installer}, func(o *Options) {
		o.Unsupported = func(k protocol.AgentKind) string {
			if k == protocol.AgentAntigravity {
				return "处理器不支持"
			}
			return ""
		}
	})
	_, err := r.m.Start(context.Background(), protocol.AgentAntigravity)
	var un *UnsupportedError
	if !errors.As(err, &un) || !strings.Contains(err.Error(), "处理器不支持") {
		t.Fatalf("start = %v", err)
	}
	if st := r.m.State(protocol.AgentAntigravity); st.Status != protocol.InstallIdle {
		t.Fatalf("state after refusal = %+v", st)
	}
	if got := r.m.Unsupported(protocol.AgentAntigravity); got != "处理器不支持" {
		t.Fatalf("unsupported = %q", got)
	}
	if got := r.m.Unsupported(claude); got != "" {
		t.Fatalf("claude unsupported = %q", got)
	}
}

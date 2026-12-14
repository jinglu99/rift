package agy

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"rift/internal/protocol"
)

func TestDetect(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "agy")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 1.5.30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := (&Adapter{Bin: bin}).Detect(context.Background())
	if got != (protocol.AgentInfo{Kind: protocol.AgentAntigravity, Installed: true, Version: "1.5.30"}) {
		t.Fatalf("installed: %+v", got)
	}
	got = (&Adapter{Bin: filepath.Join(dir, "missing")}).Detect(context.Background())
	if got.Installed || got.Kind != protocol.AgentAntigravity {
		t.Fatalf("missing: %+v", got)
	}
}

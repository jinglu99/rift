package riftbind

import (
	"strings"
	"testing"
)

func TestStartRejectsBadLinkWithoutJoining(t *testing.T) {
	b := NewNode(t.TempDir(), "phone")
	if _, err := b.Start("https://example.com/#code"); err == nil || !strings.Contains(err.Error(), "二维码") {
		t.Fatalf("err = %v", err)
	}
	if _, err := b.Start(""); err == nil || !strings.Contains(err.Error(), "还没有加入") {
		t.Fatalf("err = %v", err)
	}
	if b.Joined() {
		t.Fatal("joined after failures")
	}
	b.Resume()
	if err := b.Stop(); err != nil {
		t.Fatal(err)
	}
}

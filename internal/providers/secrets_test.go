package providers

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provider-secrets.json")
	s := NewSecrets(path)
	if _, ok, err := s.Get("p_1"); err != nil || ok {
		t.Fatalf("empty store: ok=%v err=%v", ok, err)
	}
	if err := s.Set("p_1", "sk-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("p_2", "sk-2"); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("secrets file mode %v, want 0600", fi.Mode().Perm())
		}
	}
	if k, ok, err := NewSecrets(path).Get("p_1"); err != nil || !ok || k != "sk-1" {
		t.Fatalf("reload: %q %v %v", k, ok, err)
	}
	if err := s.Delete("p_1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Get("p_1"); ok {
		t.Fatal("deleted key still there")
	}
	if k, ok, _ := s.Get("p_2"); !ok || k != "sk-2" {
		t.Fatal("deleting one key dropped another")
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Clear left the file: %v", err)
	}
}

func TestSecretsRefuseLoosePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix permissions")
	}
	path := filepath.Join(t.TempDir(), "provider-secrets.json")
	if err := os.WriteFile(path, []byte(`{"keys":{"p_1":"sk-1"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NewSecrets(path).Get("p_1"); err == nil {
		t.Fatal("a world-readable secrets file must be refused")
	}
	if err := NewSecrets(path).Set("p_2", "sk-2"); err == nil {
		t.Fatal("writing must not silently adopt a world-readable file")
	}
}

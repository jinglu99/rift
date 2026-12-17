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
	if err := s.Set("p_1", Key{Value: "sk-1", Revision: 2, BaseURL: "https://api.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("p_2", Key{Value: "sk-2"}); err != nil {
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
	want := Key{Value: "sk-1", Revision: 2, BaseURL: "https://api.example.com"}
	if k, ok, err := NewSecrets(path).Get("p_1"); err != nil || !ok || k != want {
		t.Fatalf("reload: %+v %v %v", k, ok, err)
	}
	all, err := s.All()
	if err != nil || len(all) != 2 || all["p_1"] != want {
		t.Fatalf("all = %+v %v", all, err)
	}
	if err := s.Delete("p_1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Get("p_1"); ok {
		t.Fatal("deleted key still there")
	}
	if k, ok, _ := s.Get("p_2"); !ok || k.Value != "sk-2" {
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
	if err := os.WriteFile(path, []byte(`{"keys":{"p_1":{"key":"sk-1"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NewSecrets(path).Get("p_1"); err == nil {
		t.Fatal("a world-readable secrets file must be refused")
	}
	if err := NewSecrets(path).Set("p_2", Key{Value: "sk-2"}); err == nil {
		t.Fatal("writing must not silently adopt a world-readable file")
	}
}

// A key file from before keys carried revisions still reads: such a key is revision 0, and Bind gives it the address
// in use so it is bound to one from then on (decision 0108).
func TestSecretsReadTheOldFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provider-secrets.json")
	if err := os.WriteFile(path, []byte(`{"keys":{"p_old":"sk-old"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewSecrets(path)
	k, ok, err := s.Get("p_old")
	if err != nil || !ok || k != (Key{Value: "sk-old"}) {
		t.Fatalf("old format: %+v ok=%v err=%v", k, ok, err)
	}
	if err := s.Bind("p_old", "https://api.example.com"); err != nil {
		t.Fatal(err)
	}
	if k, _, _ := NewSecrets(path).Get("p_old"); k != (Key{Value: "sk-old", BaseURL: "https://api.example.com"}) {
		t.Fatalf("after bind: %+v", k)
	}
	// A recorded address is never replaced: the key was saved for it.
	if err := s.Bind("p_old", "https://elsewhere.example.com"); err != nil {
		t.Fatal(err)
	}
	if k, _, _ := s.Get("p_old"); k.BaseURL != "https://api.example.com" {
		t.Fatalf("bind replaced a recorded address: %+v", k)
	}
}

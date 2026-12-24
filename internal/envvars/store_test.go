package envvars

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func record(id, name, value string, rev int64) Record {
	return Record{ID: id, Name: name, Note: "查数用", Value: value, Devices: []protocol.EnvVarDevice{{DeviceID: "d_self", KeyHash: "k_self"}},
		Revision: rev, WriteID: "w_1"}
}

func TestStoreKeepsRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "env-vars.json")
	s := NewStore(path)
	if all, err := s.All(); err != nil || len(all) != 0 {
		t.Fatalf("a missing file = %v, %v", all, err)
	}
	prev := record("ev_1", "TOKEN", "old-value", 1)
	want := record("ev_1", "TOKEN", "new-value", 2)
	want.Prev, want.Leaving = &prev, true
	if err := s.Put(want); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(record("ev_2", "OTHER", "other-value", 1)); err != nil {
		t.Fatal(err)
	}
	all, err := NewStore(path).All()
	if err != nil || len(all) != 2 || !reflect.DeepEqual(all["ev_1"], want) {
		t.Fatalf("read back %+v, %v", all, err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
	if err := s.Delete("ev_1"); err != nil {
		t.Fatal(err)
	}
	if all, _ = s.All(); len(all) != 1 {
		t.Fatalf("after delete = %+v", all)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file stayed after Clear: %v", err)
	}
	if err := s.Clear(); err != nil {
		t.Errorf("clearing twice: %v", err)
	}
}

func TestStoreRefusesAFileItCannotTrust(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		mode os.FileMode
	}{
		"others can read it": {`{"vars":{}}`, 0o644},
		"damaged":            {`{"vars":{"ev_1":{"value":"half-a-val`, 0o600},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "env-vars.json")
			if err := os.WriteFile(path, []byte(tc.body), tc.mode); err != nil {
				t.Fatal(err)
			}
			s := NewStore(path)
			if _, err := s.All(); err == nil {
				t.Fatal("it was read")
			} else if strings.Contains(err.Error(), "half-a-val") {
				t.Errorf("the error repeats the file: %v", err)
			}
			if err := s.Put(record("ev_2", "TOKEN", "v-long-enough", 1)); err == nil {
				t.Error("a write went over it")
			}
			if b, _ := os.ReadFile(path); string(b) != tc.body {
				t.Errorf("the file changed to %q", b)
			}
		})
	}
}

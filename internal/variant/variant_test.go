package variant

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestEditionsShareNoName(t *testing.T) {
	r, err := Named("")
	if err != nil {
		t.Fatal(err)
	}
	// Installed computers depend on these; changing one loses their data or leaves a second service behind.
	want := Variant{DataDir: ".rift", FilesDir: "Rift", Label: "dev.rift.riftd", Unit: "riftd.service", Title: "Rift"}
	if r != want {
		t.Fatalf("release = %+v", r)
	}
	te, err := Named("test")
	if err != nil {
		t.Fatal(err)
	}
	a, b := reflect.ValueOf(r), reflect.ValueOf(te)
	for i := range a.NumField() {
		if a.Field(i).String() == b.Field(i).String() || b.Field(i).String() == "" {
			t.Errorf("%s = %q in both editions", a.Type().Field(i).Name, b.Field(i))
		}
	}
}

func TestUnknownVariantIsRefused(t *testing.T) {
	if v, err := Named("staging"); err == nil {
		t.Fatalf("staging accepted as %+v", v)
	}
}

// The desktop app looks for riftd under the names shared/variant.ts gives it.
func TestAppsUseTheSameNames(t *testing.T) {
	b, err := os.ReadFile("../../shared/variant.ts")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "test"} {
		v, err := Named(name)
		if err != nil {
			t.Fatal(err)
		}
		f := reflect.ValueOf(v)
		for i := range f.NumField() {
			if !strings.Contains(string(b), ": '"+f.Field(i).String()+"',") {
				t.Errorf("shared/variant.ts lacks %s %q", f.Type().Field(i).Name, f.Field(i))
			}
		}
	}
}

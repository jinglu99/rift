package policy

import (
	"slices"
	"strings"
	"testing"
)

func TestEnvUse(t *testing.T) {
	for _, tc := range []struct {
		cmd, names, inner string
		ok                bool
	}{
		{"rift-env A -- python q.py", "A", "python q.py", true},
		{"rift-env A B -- x && rift-env C A -- y", "A B C", "x && y", true},
		{"/p/bin/rift-env A -- x", "A", "x", true},
		{"cd src; FOO=1 rift-env A -- x | jq .", "A", "cd src; FOO=1 x | jq .", true},
		{"(rift-env A -- x)", "A", "(x)", true},
		{"echo $(rift-env A -- x)", "A", "echo $(x)", true},
		{"rift-env A -- rift-env B -- x", "A B", "x", true},
		{"rift-env A -- sh -c 'curl -H \"T: $A\" u; rift-env B -- y'", "A", "sh -c 'curl -H \"T: $A\" u; rift-env B -- y'", true},
		{"rift-env A -- python - <<'EOF'\nprint('it')\nrift-env B -- x\nEOF", "A", "python - <<'EOF'\nprint('it')\nrift-env B -- x\nEOF", true},
		{"cat <<EOF\nit's rift-env B -- x\nEOF", "", "cat <<EOF\nit's rift-env B -- x\nEOF", true},
		{"x # don't rift-env A -- y\nrift-env B -- z", "B", "x # don't rift-env A -- y\nz", true},
		{"rift-env $N -- x", "", "rift-env $N -- x", false},
		{`rift-env "$N" -- x`, "", `rift-env "$N" -- x`, false},
		{`rift-env "A" -- x`, "", `rift-env "A" -- x`, false},
		{"rift-env A x", "", "rift-env A x", false},
		{"rift-env A; x -- y", "", "rift-env A; x -- y", false},
		{"rift-env A -- x; rift-env $N -- y", "", "rift-env A -- x; rift-env $N -- y", false},
		{"rift-env -- x", "", "rift-env -- x", false},
		{"rift-env", "", "rift-env", false},
		{"echo 'rift-env A -- x'", "", "echo 'rift-env A -- x'", true},
		{"sh -c 'rift-env A -- x'", "", "sh -c 'rift-env A -- x'", true},
		{`echo "rift-env A -- x"`, "", `echo "rift-env A -- x"`, true},
		{"my-rift-env A -- x", "", "my-rift-env A -- x", true},
		{"rift-env A -- echo 'open", "", "rift-env A -- echo 'open", false},
		{`rift-env A -- echo "open`, "", `rift-env A -- echo "open`, false},
		{`rift-env A -- x\`, "A", `x\`, true},
		{"rift-env --list", "", "rift-env --list", true},
		{"python q.py", "", "python q.py", true},
		{"", "", "", true},
	} {
		names, inner, ok := EnvUse(tc.cmd)
		want := []string{}
		if tc.names != "" {
			want = strings.Fields(tc.names)
		}
		if !slices.Equal(names, want) && len(names)+len(want) > 0 || inner != tc.inner || ok != tc.ok {
			t.Errorf("EnvUse(%q)\n got %v %q %v\nwant %v %q %v", tc.cmd, names, inner, ok, want, tc.inner, tc.ok)
		}
	}
}

func FuzzEnvUse(f *testing.F) {
	f.Add("rift-env A -- x 'q' \"d\" <<E\n#c\\")
	f.Fuzz(func(t *testing.T, cmd string) {
		names, inner, ok := EnvUse(cmd)
		if (!ok || len(names) == 0) && inner != cmd {
			t.Errorf("%q came back as %q with no names", cmd, inner)
		}
	})
}

package works

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"rift/internal/protocol"
)

const examples = "../../shared/examples/works"

func readExample(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(examples, name))
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func TestStandGoesByTheExamples(t *testing.T) {
	var cases []struct {
		Name  string
		Ended bool
		Parts []Part
		Stand protocol.WorkStand
	}
	readExample(t, "stands.json", &cases)
	for _, c := range cases {
		if got := Stand(c.Ended, c.Parts); !reflect.DeepEqual(got, c.Stand) {
			t.Errorf("%s: %+v, want %+v", c.Name, got, c.Stand)
		}
	}
	if len(cases) < 15 {
		t.Errorf("only %d examples were read", len(cases))
	}
}

// What clients are written against must not say anything riftd does not.
func TestExamplesAreWhatRiftdSends(t *testing.T) {
	for _, name := range []string{"list.json", "list-archived.json", "list-broken.json"} {
		readExample(t, name, &protocol.WorkList{})
	}
	for _, name := range []string{"archive-preview.json", "archive-busy.json"} {
		readExample(t, name, &protocol.ArchiveWorkResponse{})
	}
	var tasks []struct {
		Name string
		Task protocol.Task
	}
	readExample(t, "task-fields.json", &tasks)
	readExample(t, "todo-waiting.json", &protocol.Todo{})
	readExample(t, "event-made.json", &protocol.Event{})
}

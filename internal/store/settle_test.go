package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"rift/internal/protocol"
)

// What was shown is kept beside the card of the task: neither takes the other away.
func TestShownStaysWithTheCard(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	ctx := context.Background()
	const id = "t_1"
	seed(t, s, id, "比一比", "/w")
	want := func(seqs ...int64) {
		t.Helper()
		if got, err := s.Shown(ctx, id); err != nil || !slices.Equal(got, seqs) {
			t.Errorf("%v, want %v (%v)", got, seqs, err)
		}
	}
	want()
	for _, seqs := range [][]int64{{9}, {4, 9}, {12, 4}} {
		if err := s.AddShown(ctx, id, seqs); err != nil {
			t.Fatal(err)
		}
	}
	want(4, 9, 12)
	if c, err := s.Card(ctx, id); err != nil || c.UpdatedAt != "" || c.Doing != "" {
		t.Errorf("it has a card now: %+v %v", c, err)
	}
	if _, err := s.SetCard(ctx, id, protocol.TaskCard{Doing: "正在比"}); err != nil {
		t.Fatal(err)
	}
	want(4, 9, 12)
	if err := s.AddShown(ctx, id, []int64{20}); err != nil {
		t.Fatal(err)
	}
	want(4, 9, 12, 20)
	if c, err := s.Card(ctx, id); err != nil || c.Doing != "正在比" {
		t.Errorf("%+v %v", c, err)
	}
	many := make([]int64, 0, 300)
	for i := range int64(300) {
		many = append(many, 100+i)
	}
	if err := s.AddShown(ctx, id, many); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Shown(ctx, id); len(got) != mostShown || got[len(got)-1] != 399 {
		t.Errorf("%d are kept, up to %v", len(got), got[len(got)-1])
	}
}

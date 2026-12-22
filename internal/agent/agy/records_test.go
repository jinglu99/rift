package agy

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	doomedID = "0b7f0c1e-1111-4a4a-8b8b-000000000001"
	childID  = "0b7f0c1e-1111-4a4a-8b8b-000000000002"
	grandID  = "0b7f0c1e-1111-4a4a-8b8b-000000000003"
	otherID  = "0b7f0c1e-1111-4a4a-8b8b-000000000009"
)

// mapEntry is one entry of agy's map<string, Summary>, key first as protobuf writes it.
func mapEntry(id, title string) []byte {
	value := lenField(1, []byte(title))
	return lenField(1, append(lenField(1, []byte(id)), lenField(2, value)...))
}

func lenField(num uint64, val []byte) []byte {
	b := binary.AppendUvarint(nil, num<<3|2)
	b = binary.AppendUvarint(b, uint64(len(val)))
	return append(b, val...)
}

// agyHome is a home of agy's with two conversations of its own, one of which started a sub-agent that started another.
func agyHome(t *testing.T) (home, cli string) {
	t.Helper()
	home = filepath.Join(t.TempDir(), "agents", "agy")
	cli = filepath.Join(home, "antigravity-cli")
	for _, id := range []string{doomedID, childID, grandID, otherID} {
		for _, name := range []string{"conversations/" + id + ".db", "conversations/" + id + ".db-wal", "conversations/" + id + ".db-shm",
			"brain/" + id + "/task.md", "brain/" + id + "/.system_generated/logs/overview.txt", "annotations/" + id + ".pbtxt"} {
			write(t, filepath.Join(cli, name), "秘密 "+id)
		}
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(cli, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE conversation_summaries (conversation_id text, title text NOT NULL DEFAULT "", parent_conversation_id text NOT NULL DEFAULT "", PRIMARY KEY (conversation_id))`); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][3]string{{doomedID, "要删的标题", ""}, {childID, "子任务标题", doomedID}, {grandID, "孙任务标题", childID}, {otherID, "别人的标题", ""}} {
		if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES (?,?,?)`, row[0], row[1], row[2]); err != nil {
			t.Fatal(err)
		}
	}
	titles := slices.Concat(mapEntry(otherID, "别人的标题"), mapEntry(doomedID, "要删的标题"), mapEntry(childID, "子任务标题"))
	write(t, filepath.Join(cli, "jetbox_summaries_proto.pb"), string(titles))
	write(t, filepath.Join(cli, "jetbox_summaries_proto.pb.5f0c.tmp"), string(titles))
	write(t, filepath.Join(cli, "implicit", "77777777-1111-4a4a-8b8b-000000000001.pb"), "x")
	return home, cli
}

// tree reads every file below dir.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func summaries(t *testing.T, cli string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(cli, "conversation_summaries.db")+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT conversation_id FROM conversation_summaries ORDER BY conversation_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

// The conversation goes with the ones its sub-agents had; every other conversation in the same home stays whole.
func TestDeleteRecord(t *testing.T) {
	home, cli := agyHome(t)
	before := tree(t, cli)
	if err := (&Adapter{}).DeleteRecord(context.Background(), home, doomedID); err != nil {
		t.Fatal(err)
	}
	after := tree(t, cli)
	for name, body := range after {
		for _, gone := range []string{doomedID, childID, grandID, "要删的标题", "子任务标题", "孙任务标题"} {
			if strings.Contains(name, gone) || strings.Contains(body, gone) {
				t.Errorf("%s still holds %q", name, gone)
			}
		}
	}
	for name, body := range before {
		if strings.Contains(name, otherID) || strings.HasPrefix(name, "implicit") {
			if after[name] != body {
				t.Errorf("%s of another conversation changed", name)
			}
		}
	}
	if got := summaries(t, cli); !slices.Equal(got, []string{otherID}) {
		t.Errorf("summaries left: %v", got)
	}
	want := string(mapEntry(otherID, "别人的标题"))
	for _, name := range []string{"jetbox_summaries_proto.pb", "jetbox_summaries_proto.pb.5f0c.tmp"} {
		if after[name] != want {
			t.Errorf("%s = %q, want only the other conversation's entry", name, after[name])
		}
		if fi, err := os.Stat(filepath.Join(cli, name)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", name, fi.Mode(), err)
		}
	}
	if _, err := os.Stat(filepath.Join(cli, "brain", doomedID)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("its brain folder: %v", err)
	}
	if ents, _ := os.ReadDir(cli); len(ents) != 7 {
		t.Errorf("files left in agy's folder: %v", ents)
	}
	// Deleting it again, or one agy never wrote anything about, is no error, and leaves the titles alone: agy may be writing them.
	titles, err := os.Stat(filepath.Join(cli, titlesFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := (&Adapter{}).DeleteRecord(context.Background(), home, doomedID); err != nil {
		t.Errorf("second time: %v", err)
	}
	if again, err := os.Stat(filepath.Join(cli, titlesFile)); err != nil || !os.SameFile(titles, again) {
		t.Errorf("the titles were rewritten for nothing: %v", err)
	}
}

func TestDeleteRecordLeavesWhatItDoesNotKnow(t *testing.T) {
	ctx := context.Background()
	a := &Adapter{}

	t.Run("no home yet", func(t *testing.T) {
		if err := a.DeleteRecord(ctx, filepath.Join(t.TempDir(), "agents", "agy"), doomedID); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("an id that is no conversation id", func(t *testing.T) {
		home, cli := agyHome(t)
		before := tree(t, cli)
		for _, id := range []string{"", ".", "..", "../conversations", "*", doomedID + "/..", strings.ToUpper(doomedID) + "x"} {
			if err := a.DeleteRecord(ctx, home, id); err == nil {
				t.Errorf("%q accepted", id)
			}
		}
		if after := tree(t, cli); len(after) != len(before) {
			t.Errorf("%d files left of %d", len(after), len(before))
		}
	})
	t.Run("a list of titles in another format", func(t *testing.T) {
		for name, body := range map[string]string{
			"cut short":     string(mapEntry(otherID, "标题"))[:20],
			"not protobuf":  "\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff",
			"a group field": "\x0b" + doomedID,
			"size past end": "\x0a\x7f" + doomedID,
			"fixed64 short": "\x09ab",
			"size too big":  "\x0a\xff\xff\xff\xff\xff\xff\xff\x7f" + doomedID,
		} {
			home, cli := agyHome(t)
			p := filepath.Join(cli, "jetbox_summaries_proto.pb")
			write(t, p, body)
			if err := a.DeleteRecord(ctx, home, doomedID); err == nil {
				t.Errorf("%s: no error to log", name)
			}
			if b, _ := os.ReadFile(p); string(b) != body {
				t.Errorf("%s: file rewritten to %q", name, b)
			}
			if _, err := os.Stat(filepath.Join(cli, "conversations", doomedID+".db")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s: the conversation itself stayed: %v", name, err)
			}
		}
	})
	t.Run("a summary table in another format", func(t *testing.T) {
		home, cli := agyHome(t)
		if err := os.Remove(filepath.Join(cli, "conversation_summaries.db")); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(cli, "conversation_summaries.db"), "not a database at all, just text")
		if err := a.DeleteRecord(ctx, home, doomedID); err == nil {
			t.Error("no error to log")
		}
		if _, err := os.Stat(filepath.Join(cli, "conversations", doomedID+".db")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the conversation itself stayed: %v", err)
		}
	})
	t.Run("no summary table", func(t *testing.T) {
		home, cli := agyHome(t)
		if err := os.Remove(filepath.Join(cli, "conversation_summaries.db")); err != nil {
			t.Fatal(err)
		}
		if err := a.DeleteRecord(ctx, home, doomedID); err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(filepath.Join(cli, "conversation_summaries.db")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("made a new one: %v", err)
		}
	})
	// The user's own ~/.gemini stays untouched even when something in Rift's folder links there.
	t.Run("links out of the home", func(t *testing.T) {
		own, ownCLI := agyHome(t)
		before := tree(t, ownCLI)
		linked := filepath.Join(t.TempDir(), "agents", "agy")
		if err := os.MkdirAll(filepath.Dir(linked), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(own, linked); err != nil {
			t.Fatal(err)
		}
		partly := filepath.Join(t.TempDir(), "agents", "agy")
		if err := os.MkdirAll(filepath.Join(partly, "antigravity-cli"), 0o700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"conversations", "brain", "annotations", summariesDB, titlesFile} {
			if err := os.Symlink(filepath.Join(ownCLI, name), filepath.Join(partly, "antigravity-cli", name)); err != nil {
				t.Fatal(err)
			}
		}
		for _, home := range []string{linked, partly} {
			if err := a.DeleteRecord(ctx, home, doomedID); err == nil {
				t.Errorf("%s: no error to log", home)
			}
		}
		after := tree(t, ownCLI)
		for name, body := range before {
			if after[name] != body {
				t.Errorf("%s in the user's own folder changed", name)
			}
		}
	})
}

// agy itself may be writing its summaries in WAL mode; a deleted title must not stay behind in the log file.
func TestDeleteRecordWhileAgyUsesItsSummaries(t *testing.T) {
	home, cli := agyHome(t)
	db, err := sql.Open("sqlite", "file:"+filepath.Join(cli, "conversation_summaries.db")+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE conversation_summaries SET title='改过的标题' WHERE conversation_id=?`, doomedID); err != nil {
		t.Fatal(err)
	}
	if err := (&Adapter{}).DeleteRecord(context.Background(), home, doomedID); err != nil {
		t.Fatal(err)
	}
	for name, body := range tree(t, cli) {
		if strings.Contains(body, "改过的标题") {
			t.Errorf("%s still holds the title", name)
		}
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM conversation_summaries`).Scan(&n); err != nil || n != 1 {
		t.Errorf("agy sees %d summaries, %v", n, err)
	}
}

// Deleting many tasks at once must not have one deletion put back a title another has just taken out.
func TestDeleteRecordsAtOnce(t *testing.T) {
	home, cli := agyHome(t)
	var ids []string
	var titles []byte
	for i := range 12 {
		id := fmt.Sprintf("0b7f0c1e-2222-4a4a-8b8b-%012d", i)
		ids = append(ids, id)
		titles = append(titles, mapEntry(id, "标题")...)
	}
	write(t, filepath.Join(cli, titlesFile), string(titles))
	a := &Adapter{}
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() {
			if err := a.DeleteRecord(context.Background(), home, id); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if b, err := os.ReadFile(filepath.Join(cli, titlesFile)); err != nil || len(b) != 0 {
		t.Errorf("%d bytes of titles left, %v", len(b), err)
	}
}

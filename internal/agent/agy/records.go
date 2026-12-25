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
	"regexp"
	"slices"
	"strings"

	_ "modernc.org/sqlite"

	"rift/internal/store"
)

const (
	// summariesDB lists agy's conversations with their titles and the start of the last answer.
	summariesDB = "conversation_summaries.db"
	// titlesFile is agy's other list of titles, a protobuf map from conversation id to summary.
	titlesFile = "jetbox_summaries_proto.pb"
)

var conversationID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// DeleteRecord deletes conversation id, and those its sub-agents had, from home, an agy home riftd made. The layout is
// agy's own and may change: what is missing is skipped, what is not understood stays as it is and is reported.
func (a *Adapter) DeleteRecord(ctx context.Context, home, id string) error {
	if !conversationID.MatchString(id) {
		return fmt.Errorf("agy conversation id %q is not a UUID", id)
	}
	// Every name is resolved below home's parent, so a link in there cannot lead to the user's own ~/.gemini.
	parent, err := os.OpenRoot(filepath.Dir(home))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open agy home: %w", err)
	}
	defer parent.Close()
	cli, err := parent.OpenRoot(filepath.Join(filepath.Base(home), "antigravity-cli"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open agy home: %w", err)
	}
	defer cli.Close()

	// Two deletions rewriting the titles at once would each put the other's back.
	a.records.Lock()
	defer a.records.Unlock()
	ids, err := deleteSummaries(ctx, cli, filepath.Join(home, "antigravity-cli", summariesDB), id)
	errs := []error{err}
	for _, id := range ids {
		for _, name := range []string{"conversations/" + id + ".db", "conversations/" + id + ".db-wal", "conversations/" + id + ".db-shm",
			"brain/" + id, "annotations/" + id + ".pbtxt"} {
			errs = append(errs, cli.RemoveAll(name))
		}
	}
	errs = append(errs, dropTitles(cli, ids))
	return errors.Join(errs...)
}

// deleteSummaries drops id and every conversation below it from the summary table at path and returns their ids; id
// itself is always among them.
func deleteSummaries(ctx context.Context, cli *os.Root, path, id string) ([]string, error) {
	ids := []string{id}
	fi, err := cli.Lstat(summariesDB)
	if errors.Is(err, fs.ErrNotExist) {
		return ids, nil
	}
	if err == nil && !fi.Mode().IsRegular() {
		err = errors.New("not a regular file")
	}
	if err != nil {
		return ids, fmt.Errorf("agy summaries: %w", err)
	}
	// agy may have it open. The journal mode is left as agy chose it.
	db, err := sql.Open("sqlite", store.FileURI(path)+"?mode=rw&_pragma=busy_timeout(2000)&_pragma=secure_delete(1)")
	if err != nil {
		return ids, fmt.Errorf("agy summaries: %w", err)
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `WITH RECURSIVE below(id) AS (
			VALUES(?) UNION SELECT s.conversation_id FROM conversation_summaries s JOIN below ON s.parent_conversation_id = below.id)
		DELETE FROM conversation_summaries WHERE conversation_id IN (SELECT id FROM below) RETURNING conversation_id`, id)
	if err != nil {
		return ids, fmt.Errorf("agy summaries: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var sub string
		if err := rows.Scan(&sub); err != nil {
			return ids, fmt.Errorf("agy summaries: %w", err)
		}
		if sub != id && conversationID.MatchString(sub) {
			ids = append(ids, sub)
		}
	}
	if err := rows.Err(); err != nil {
		return ids, fmt.Errorf("agy summaries: %w", err)
	}
	// In WAL mode the log still holds the rows; agy reading right now only puts this off until its own checkpoint.
	if _, err := db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return ids, fmt.Errorf("agy summaries: %w", err)
	}
	return ids, nil
}

// dropTitles takes ids out of agy's list of titles, and out of copies agy left behind when it stopped half way.
func dropTitles(cli *os.Root, ids []string) error {
	ents, err := fs.ReadDir(cli.FS(), ".")
	if err != nil {
		return fmt.Errorf("agy titles: %w", err)
	}
	var errs []error
	for _, e := range ents {
		if e.Name() != titlesFile && !(strings.HasPrefix(e.Name(), titlesFile+".") && strings.HasSuffix(e.Name(), ".tmp")) {
			continue
		}
		if err := rewriteTitles(cli, e.Name(), ids); err != nil {
			errs = append(errs, fmt.Errorf("agy titles in %s: %w", e.Name(), err))
		}
	}
	return errors.Join(errs...)
}

func rewriteTitles(cli *os.Root, name string, ids []string) error {
	b, err := cli.ReadFile(name)
	if err != nil {
		return err
	}
	kept, ok := withoutEntries(b, ids)
	if !ok {
		return errors.New("unknown format")
	}
	if len(kept) == len(b) {
		return nil
	}
	tmp := name + ".rift"
	if err := cli.WriteFile(tmp, kept, 0o600); err != nil {
		return err
	}
	if err := cli.Rename(tmp, name); err != nil {
		_ = cli.Remove(tmp)
		return err
	}
	return nil
}

// withoutEntries copies b, a protobuf message whose field 1 is a map with string keys, without the entries for ids;
// false when b is no protobuf message.
func withoutEntries(b []byte, ids []string) ([]byte, bool) {
	kept := make([]byte, 0, len(b))
	for len(b) > 0 {
		num, val, n := field(b)
		if n == 0 {
			return nil, false
		}
		// A map entry is a message of its own with the key as field 1, written first.
		if key, id, _ := field(val); num != 1 || key != 1 || !slices.Contains(ids, string(id)) {
			kept = append(kept, b[:n]...)
		}
		b = b[n:]
	}
	return kept, true
}

// field reads the protobuf field b starts with: its number, its content when it has a length, and its size in b, 0 when
// b does not start with a whole field.
func field(b []byte) (num uint64, val []byte, n int) {
	tag, n := binary.Uvarint(b)
	if n <= 0 {
		return 0, nil, 0
	}
	switch tag & 7 {
	case 0:
		_, k := binary.Uvarint(b[n:])
		if k <= 0 {
			return 0, nil, 0
		}
		n += k
	case 1:
		n += 8
	case 2:
		size, k := binary.Uvarint(b[n:])
		if k <= 0 || size > uint64(len(b)-n-k) {
			return 0, nil, 0
		}
		val = b[n+k : n+k+int(size)]
		n += k + int(size)
	case 5:
		n += 4
	default:
		return 0, nil, 0
	}
	if n > len(b) {
		return 0, nil, 0
	}
	return tag >> 3, val, n
}

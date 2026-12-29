package tasks

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A branch that was merged by squashing, rebasing or picking has no commit in the main branch, but its changes are there.
// Only the very same changes count, and whatever cannot be found out in time counts as not merged (decision 0241).

const (
	matchWait = 10 * time.Second
	// matchLooked bounds the commits of the main branch that one change is compared with, matchCommits those of a task.
	matchLooked  = 300
	matchCommits = 50
)

// sameInMain says which commits of mains have the same changes as those of tip that mains lack; empty when it is not
// certain that all of them are there.
func sameInMain(ctx context.Context, src, tip string, mains []string) string {
	ctx, cancel := context.WithTimeout(ctx, matchWait)
	defer cancel()
	s := sameness{src: src, seen: map[string]string{}}
	done := map[string]bool{}
	for _, ref := range mains {
		main, err := look(ctx, src, "rev-parse", "--verify", ref+"^{commit}")
		if err != nil || done[main] {
			continue
		}
		done[main] = true
		if said, err := s.whole(ctx, tip, main); err == nil && said != "" {
			return said
		}
		if said, err := s.each(ctx, tip, main); err == nil && said != "" {
			return said
		}
	}
	return ""
}

type sameness struct {
	src string
	// seen are the changes of the commits looked at so far.
	seen map[string]string
}

// whole finds one commit that has all that changed on the way to tip.
func (s sameness) whole(ctx context.Context, tip, main string) (string, error) {
	base, err := look(ctx, s.src, "merge-base", main, tip)
	if err != nil {
		return "", err
	}
	in, files, err := s.find(ctx, base, tip, base, main)
	if err != nil || in == "" {
		return "", err
	}
	named, err := s.named(ctx, in)
	return fmt.Sprintf("和主线里 %s一样，改了 %d 个文件", named, files), err
}

// each finds a commit for every one of tip's own.
func (s sameness) each(ctx context.Context, tip, main string) (string, error) {
	base, err := look(ctx, s.src, "merge-base", main, tip)
	if err != nil {
		return "", err
	}
	out, err := look(ctx, s.src, "rev-list", "--parents", tip, "--not", main)
	if err != nil {
		return "", err
	}
	own := strings.Split(out, "\n")
	if len(own) < 2 || len(own) > matchCommits {
		return "", nil
	}
	last := ""
	for _, line := range own {
		at := strings.Fields(line)
		if len(at) != 2 {
			return "", nil // a merge may hold changes of its own
		}
		in, _, err := s.find(ctx, at[1], at[0], base, main)
		if err != nil || in == "" {
			return "", err
		}
		if last == "" {
			last = in
		}
	}
	named, err := s.named(ctx, last)
	return fmt.Sprintf("%d 个提交都和主线里的一样，最后一个是 %s", len(own), named), err
}

// find looks among the commits from base to main for one that changes the same as going from one commit to the other.
func (s sameness) find(ctx context.Context, from, to, base, main string) (commit string, files int, err error) {
	out, err := look(ctx, s.src, "diff-tree", "-r", "-z", "--name-only", "--no-renames", from, to)
	if err != nil {
		return "", 0, err
	}
	paths := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if paths[0] == "" {
		return "", 0, nil // nothing changed: that is the same as anything
	}
	want, err := changesOf(ctx, s.src, from, to)
	if err != nil {
		return "", 0, err
	}
	out, err = git(ctx, s.src, []string{"GIT_OPTIONAL_LOCKS=0", "GIT_LITERAL_PATHSPECS=1"},
		"rev-list", "--no-merges", "--min-parents=1", "--full-history", "--max-count="+strconv.Itoa(matchLooked), main, "^"+base, "--", paths[0])
	if err != nil {
		return "", 0, err
	}
	for _, c := range strings.Fields(out) {
		got, ok := s.seen[c]
		if !ok {
			if got, err = changesOf(ctx, s.src, c+"^", c); err != nil {
				return "", 0, err
			}
			s.seen[c] = got
		}
		if got == want {
			return c, len(paths), nil
		}
	}
	return "", 0, nil
}

func (s sameness) named(ctx context.Context, commit string) (string, error) {
	out, err := look(ctx, s.src, "-c", "log.showSignature=false", "show", "-s", "--format=%cd%x00%s", "--date=format:%m-%d", commit)
	if err != nil {
		return "", err
	}
	day, title, _ := strings.Cut(out, "\x00")
	month, d, _ := strings.Cut(day, "-")
	return fmt.Sprintf("%s 月 %s 日的「%s」", strings.TrimLeft(month, "0"), strings.TrimLeft(d, "0"), title), nil
}

// changesOf stands for all that changes between two commits: every added and removed line with those around it, new and
// deleted files, modes and binary content. Only where in the files it is does not count, as that shifts when others
// change them as well. git patch-id would leave out spaces, which matter.
func changesOf(ctx context.Context, src, from, to string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "diff-tree", "-p", "-U3", "--no-renames", "--full-index", "--binary", "--no-color", "--no-ext-diff", "--no-textconv", from, to)
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("compare commits: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("compare commits: %w", err)
	}
	sum := sha256.New()
	read := hashChanges(sum, out)
	if read != nil {
		_, _ = io.Copy(io.Discard, out)
	}
	if err := errors.Join(read, cmd.Wait()); err != nil {
		return "", fmt.Errorf("compare commits: %w", err)
	}
	return string(sum.Sum(nil)), nil
}

func hashChanges(w io.Writer, r io.Reader) error {
	in := bufio.NewReader(r)
	// index names the content before and after. That of a text differs as soon as someone changed another line.
	var index []byte
	for {
		line, err := in.ReadBytes('\n')
		switch {
		case bytes.HasPrefix(line, []byte("index ")):
			index = slices.Clone(line)
			line = nil
		case bytes.HasPrefix(line, []byte("@@ ")):
			line = []byte("@@\n")
		case bytes.HasPrefix(line, []byte("GIT binary patch")):
			line = append(index, line...)
		}
		if _, werr := w.Write(line); werr != nil {
			return werr
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

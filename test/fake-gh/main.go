// Command fake-gh stands in for the GitHub CLI in the tests of scripts/ci-watch.sh, so which CI run that script
// waits for can be checked without GitHub.
//
// FAKE_GH_RUNS names a JSON file of the CI runs so far: [{"id": 501, "commit": "<sha>", "branch": "dev",
// "conclusion": "success"}]. A run without a conclusion is still running; one with a conclusion has ci.yml's five
// jobs, each ending the way the run did. "cancelling": true is a run GitHub is cancelling: its jobs have ended
// cancelled and the run has no conclusion yet. "mac_skipped": true is a run whose e2e-macos the workflow left out,
// as on every branch but dev and main (decision 0164). The file is read on every call, so a test can add or cancel runs
// while the script runs, and each call is appended to FAKE_GH_LOG when it is set.
//
// Only the calls ci-watch.sh makes are answered. Another call, or another jq expression, is an error: the script
// and this program are then changed together.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

const (
	repo = "example/rift"
	// What the script asks gh run list for: the first run, its conclusion, and the first run that was not
	// cancelled.
	firstRun        = ".[0].databaseId"
	firstConclusion = ".[0].conclusion"
	keptRun         = `[.[] | select(.conclusion != "cancelled")][0].databaseId`
	// What it asks gh run view for: one "name status conclusion steps" line per job.
	jobs = `.jobs[] | "\(.name) \(.status) \(if (.conclusion // "") == "" then "-" else .conclusion end) \(.steps | length)"`
)

var (
	ciJobs    = []string{"go", "desktop", "mobile", "e2e-linux", "e2e-macos"}
	takesName = []string{"--workflow", "--branch", "--commit", "--limit", "--json", "-q"}
	// selections says which listed runs an expression keeps and which field of the first it prints.
	selections = map[string]struct {
		kept  func(run) bool
		field string
	}{
		firstRun:        {field: "id"},
		firstConclusion: {field: "conclusion"},
		keptRun:         {kept: func(r run) bool { return r.Conclusion != "cancelled" }, field: "id"},
	}
)

type run struct {
	ID         int64  `json:"id"`
	Commit     string `json:"commit"`
	Branch     string `json:"branch"`
	Conclusion string `json:"conclusion"`
	Cancelling bool   `json:"cancelling"`
	MacSkipped bool   `json:"mac_skipped"`
}

func main() {
	if err := call(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "fake-gh:", err)
		os.Exit(1)
	}
}

func call(args []string) error {
	if path := os.Getenv("FAKE_GH_LOG"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(f, strings.Join(args, " "))
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	if len(args) < 2 {
		return errors.New("expected: gh run list …, gh run view …, gh repo view …")
	}
	words, flags, err := split(args[1:])
	if err != nil {
		return err
	}
	switch {
	case args[0] == "run" && words[0] == "list":
		return list(flags)
	case args[0] == "run" && words[0] == "view":
		return view(words[1:], flags)
	case args[0] == "repo" && words[0] == "view":
		if err := only(flags, "--json", "-q"); err != nil {
			return err
		}
		if flags["--json"] != "nameWithOwner" || flags["-q"] != ".nameWithOwner" {
			return fmt.Errorf("repo view: unsupported %v", flags)
		}
		fmt.Println(repo)
		return nil
	}
	return fmt.Errorf("not a call ci-watch.sh makes: gh %s", strings.Join(args, " "))
}

// split divides what follows the command into its words and its flags with their values; the command's words come
// first, and a flag that is not in takesName stands alone.
func split(args []string) (words []string, flags map[string]string, err error) {
	flags = map[string]string{}
	var i int
	for ; i < len(args) && !strings.HasPrefix(args[i], "-"); i++ {
		words = append(words, args[i])
	}
	for ; i < len(args); i++ {
		if !slices.Contains(takesName, args[i]) {
			flags[args[i]] = ""
			continue
		}
		if i+1 == len(args) {
			return nil, nil, fmt.Errorf("%s needs a value", args[i])
		}
		i++
		flags[args[i-1]] = args[i]
	}
	return words, flags, nil
}

// only fails for a flag ci-watch.sh does not pass to this call.
func only(flags map[string]string, names ...string) error {
	for name := range flags {
		if !slices.Contains(names, name) {
			return fmt.Errorf("unexpected flag %s", name)
		}
	}
	return nil
}

func list(flags map[string]string) error {
	sel, ok := selections[flags["-q"]]
	if !ok {
		return fmt.Errorf("run list: unsupported -q %s", flags["-q"])
	}
	if err := only(flags, "--workflow", "--branch", "--commit", "--limit", "--json", "-q"); err != nil {
		return err
	}
	limit, err := strconv.Atoi(flags["--limit"])
	if flags["--workflow"] != "ci" || flags["--commit"] == "" || err != nil || limit <= 0 {
		return fmt.Errorf("run list: unsupported %v", flags)
	}
	runs, err := load()
	if err != nil {
		return err
	}
	var found []run
	for _, r := range runs {
		if r.Commit == flags["--commit"] && (flags["--branch"] == "" || r.Branch == flags["--branch"]) {
			found = append(found, r)
		}
	}
	// GitHub lists the newest run first.
	slices.SortFunc(found, func(a, b run) int { return int(b.ID - a.ID) })
	for _, r := range found[:min(len(found), limit)] {
		if sel.kept != nil && !sel.kept(r) {
			continue
		}
		if sel.field == "id" {
			fmt.Println(r.ID)
		} else {
			fmt.Println(r.Conclusion)
		}
		break
	}
	return nil
}

func view(words []string, flags map[string]string) error {
	if err := only(flags, "--json", "-q", "--log-failed"); err != nil {
		return err
	}
	id, err := strconv.ParseInt(words[0], 10, 64)
	if err != nil || len(words) > 2 || (len(words) == 2 && words[1] != "--log-failed") {
		return fmt.Errorf("run view: unsupported %v %v", words, flags)
	}
	runs, err := load()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(runs, func(r run) bool { return r.ID == id })
	if i < 0 {
		return fmt.Errorf("no run %d", id)
	}
	r := runs[i]
	switch {
	case flags["--json"] == "jobs" && flags["-q"] == jobs && len(flags) == 2:
		end := r.Conclusion
		if r.Cancelling {
			end = "cancelled"
		}
		status, steps := "completed", 5
		if end == "" {
			status, end, steps = "in_progress", "-", 1
		}
		for _, name := range ciJobs {
			if name == "e2e-macos" && r.MacSkipped {
				fmt.Println(name, "completed skipped 0")
				continue
			}
			fmt.Printf("%s %s %s %d\n", name, status, end, steps)
		}
	case len(words) == 2 && len(flags) == 1:
	default:
		return fmt.Errorf("run view: unsupported %v %v", words, flags)
	}
	return nil
}

func load() ([]run, error) {
	path := os.Getenv("FAKE_GH_RUNS")
	if path == "" {
		return nil, errors.New("FAKE_GH_RUNS is not set")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var runs []run
	if err := json.Unmarshal(b, &runs); err != nil {
		return nil, err
	}
	return runs, nil
}

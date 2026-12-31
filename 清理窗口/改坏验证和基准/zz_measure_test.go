package tasks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/workdirs"
)

func TestZZMeasure(t *testing.T) {
	glob := os.Getenv("ZZ_GLOB")
	if glob == "" {
		t.Skip()
	}
	ctx := context.Background()
	dirs, _ := filepath.Glob(glob)
	var list []protocol.Task
	for _, d := range dirs {
		common, err := look(ctx, d, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			continue
		}
		branch, _ := look(ctx, d, "symbolic-ref", "--quiet", "--short", "HEAD")
		list = append(list, protocol.Task{WorktreeOf: filepath.Dir(common), Workdir: d, Branch: branch})
	}
	m := &Manager{tasks: map[string]*task{}}
	m.opt.Workdirs = &workdirs.List{}
	m.cloneCtx, m.stopClone = context.WithCancel(ctx)
	defer m.stopClone()
	marks := map[string]string{}
	for k := range 4 {
		n := &gitNotes{}
		if k == 3 {
			n = nil
		}
		b := time.Now()
		out := make([]held, len(list))
		eachOf(len(list), lookWorkers, func(i int) {
			_, _ = m.blockedBy(ctx, n, list[i])
			out[i] = m.lookInto(ctx, list[i], false, n)
		})
		took := time.Since(b)
		diff := 0
		for i, h := range out {
			if was, ok := marks[list[i].Workdir]; ok && was != h.mark {
				diff++
			}
			marks[list[i].Workdir] = h.mark
		}
		if k == 0 || k == 2 {
			f, _ := os.Create(fmt.Sprintf("%s.%d", os.Getenv("ZZ_OUT"), k))
			for i, h := range out {
				fmt.Fprintf(f, "%s\n  %q\n  %q\n  %q\n  %v %v %q %+v\n  %s\n", list[i].Workdir, h.loses, h.unmerged, h.apart, h.onBranch, h.moved, h.matched, h.tips, h.mark)
			}
			f.Close()
		}
		fmt.Printf("round %d notes=%v: %d folders %v, remembered %d, marks changed %d\n", k, n != nil, len(list), took, len(m.looked.seen), diff)
	}
}

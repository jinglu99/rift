package tasks

import (
	"context"
	"log"
	"slices"
	"time"
)

// keepFor is how long the commits of a branch stay that was deleted although the main branch may not have them.
const keepFor = 30 * 24 * time.Hour

// keptRef holds on to them without being a branch, which users would see in their lists.
func keptRef(record string) string { return "refs/rift/cleaned/" + record }

func keepTip(ctx context.Context, p tip, record string) error {
	_, err := git(ctx, p.Repo, nil, "update-ref", keptRef(record), p.Commit)
	return err
}

func keptUntil(c cleaning) string {
	at, err := time.Parse(time.RFC3339, c.At)
	if err != nil {
		return ""
	}
	return at.Add(keepFor).Format(time.RFC3339)
}

// keeping means that something is still held on to for c.
func (c cleaning) keeping() bool {
	return c.RestoredAt == "" && c.KeptUntil != "" && slices.ContainsFunc(c.Tips, func(p tip) bool { return p.Keep })
}

// keptOver means that the time to bring back all of c is over.
func (m *Manager) keptOver(c cleaning) bool {
	at, err := time.Parse(time.RFC3339, c.KeptUntil)
	return err == nil && !m.now().Before(at)
}

// there is whether p's branch is where it was.
func (p tip) there(ctx context.Context) bool {
	at, err := git(ctx, p.Repo, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+p.Branch+"^{commit}")
	return err == nil && at == p.Commit
}

func errTaken(p tip) error {
	return &UserError{"已经有一个同名的分支「" + p.Branch + "」了，先给它改个名字，再来找回"}
}

// branchesFree refuses when a branch of c that is to come back has its name taken by another one.
func branchesFree(ctx context.Context, c cleaning) error {
	for _, p := range c.Tips {
		if p.Keep && !p.there(ctx) && hasLocalBranch(ctx, p.Repo, p.Branch) {
			return errTaken(p)
		}
	}
	return nil
}

// branchesBack makes the branches of c that were held on to anew, where that has not come with their folder.
func branchesBack(ctx context.Context, c cleaning) error {
	for _, p := range c.Tips {
		if !p.Keep || p.there(ctx) {
			continue
		}
		if _, err := git(ctx, p.Repo, nil, "branch", "--no-track", "--", p.Branch, p.Commit); err != nil {
			return err
		}
	}
	return nil
}

// letGo deletes what was held on to for c.
func letGo(ctx context.Context, c cleaning) {
	for _, p := range c.Tips {
		if p.Keep && !missing(p.Repo) {
			letGoTip(ctx, p, c.ID)
		}
	}
}

func letGoTip(ctx context.Context, p tip, record string) {
	if _, err := git(ctx, p.Repo, nil, "update-ref", "-d", keptRef(record), p.Commit); err != nil {
		log.Printf("cleaning %s: let go of what was kept of its branch: %v", record, err)
	}
}

// endKeeping lets go of what was kept long enough.
func (m *Manager) endKeeping(ctx context.Context) {
	for _, c := range m.cleans.read().Done {
		if !c.keeping() || !m.keptOver(c) {
			continue
		}
		letGo(ctx, c)
		if err := m.cleans.change(func(f *cleanFile) {
			for i := range f.Done {
				if f.Done[i].ID == c.ID {
					f.Done[i].Tips = slices.Clone(f.Done[i].Tips)
					for k := range f.Done[i].Tips {
						f.Done[i].Tips[k].Keep = false
					}
				}
			}
		}); err != nil {
			log.Printf("task %s: note that its branch is no longer kept: %v", c.TaskID, err)
		}
	}
}

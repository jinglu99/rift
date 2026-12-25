package auth

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"syscall"
)

// maxAncestors bounds the walk up from a caller; no shell nests this deep.
const maxAncestors = 64

// Processes knows which processes run commands for an agent, so that a request to the local socket from below one of
// them is the agent's and not the user's.
type Processes struct {
	mu    sync.Mutex
	tasks map[int]string
}

// Track says pid works for task's agent until gone is called.
func (p *Processes) Track(pid int, task string) (gone func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tasks == nil {
		p.tasks = map[int]string{}
	}
	p.tasks[pid] = task
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.tasks[pid] == task {
			delete(p.tasks, pid)
		}
	}
}

// taskOf is the task of the closest tracked process in chain; any says whether some agent is running at all.
func (p *Processes) taskOf(chain []int) (task string, any bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pid := range chain {
		if t, ok := p.tasks[pid]; ok {
			return t, true
		}
	}
	return "", len(p.tasks) > 0
}

type callerKey struct{}

// callerProcess is the process at the other end of a local connection, followed by its ancestors.
type callerProcess struct {
	chain []int
	err   error
}

// ConnContext notes who opened a local connection. It is looked up at once: by the time a request is served the caller
// may have ended and its pid be another's.
func ConnContext(ctx context.Context, c net.Conn) context.Context {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return ctx
	}
	chain, err := ancestry(uc)
	return context.WithValue(ctx, callerKey{}, callerProcess{chain, err})
}

func ancestry(c syscall.Conn) ([]int, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return nil, err
	}
	var pid int
	var perr error
	if err := raw.Control(func(fd uintptr) { pid, perr = peerPID(int(fd)) }); err != nil {
		return nil, err
	}
	if perr != nil {
		return nil, perr
	}
	if pid <= 0 {
		return nil, errors.New("the caller has no pid here")
	}
	chain := []int{pid}
	for len(chain) < maxAncestors && pid > 1 {
		// An ancestor that has just ended leaves its children to pid 1, so there is nobody further up to find.
		if pid, err = parentPID(pid); err != nil || pid <= 0 {
			break
		}
		chain = append(chain, pid)
	}
	return chain, nil
}

// LocalFrom is Local for a server using ConnContext: a request an agent's command makes carries that agent's task.
func LocalFrom(ps *Processes, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := Principal{Local: true, Owner: true}
		if from, ok := r.Context().Value(callerKey{}).(callerProcess); ok {
			task, any := ps.taskOf(from.chain)
			if from.err != nil && any {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			p.AgentTask = task
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
	})
}

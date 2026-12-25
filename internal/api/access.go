package api

import (
	"fmt"
	"net/http"

	"rift/internal/auth"
	"rift/internal/devices"
	"rift/internal/protocol"
	"rift/internal/tasks"
)

// caller is who sent r. Requests without a principal are the owner only off the tailnet; auth.Remote always sets one.
func (s Services) caller(r *http.Request) (auth.Principal, bool) {
	if p, ok := auth.From(r.Context()); ok {
		return p, p.Owner || p.UserID != ""
	}
	if s.Remote {
		return auth.Principal{}, false
	}
	return auth.Principal{Local: true, Owner: true}, true
}

func creator(p auth.Principal) tasks.Creator {
	if p.Owner {
		return tasks.Creator{}
	}
	return tasks.Creator{UserID: p.UserID, Name: p.Name}
}

// canSee: shared users see only their own tasks; the owner sees every task on the device.
func canSee(p auth.Principal, t protocol.Task) bool {
	return p.Owner || t.CreatedBy == p.UserID
}

// canRead: nobody reads the conversation of a task someone else created, not even the device owner.
func canRead(p auth.Principal, t protocol.Task) bool {
	if p.Owner {
		return t.CreatedBy == ""
	}
	return t.CreatedBy == p.UserID
}

func (s Services) requireCaller(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.caller(r); !ok {
			writeError(w, http.StatusForbidden, "无权访问这台设备")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ownComputer guards the routes the account's own computers and servers call on each other: relaying model requests
// (decision 0107) and pushing keys. The web gateway acts as the owner but holds no key, and a phone never carries one.
func (s Services) ownComputer(why string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.fromOwnComputer(r) {
			next(w, r)
			return
		}
		writeError(w, http.StatusForbidden, why)
	}
}

func (s Services) fromOwnComputer(r *http.Request) bool {
	p, _ := s.caller(r)
	return p.Owner && !p.Delegated && isOwnComputer(p.Device, s.joined().Devices)
}

// isOwnComputer says whether deviceID is one of the account's own computers or servers as the directory knows it.
func isOwnComputer(deviceID string, dir *devices.Directory) bool {
	if deviceID == "" || deviceID == protocol.WebGatewayDeviceID || dir == nil {
		return false
	}
	dev, ok := dir.Get(deviceID)
	return ok && dev.Mine && (dev.Kind == protocol.KindComputer || dev.Kind == protocol.KindServer)
}

// task guards a /v1/tasks/{id} route: a task the caller may not see does not exist for them; one they may see but
// not read (another user's task, to the owner) only allows viewing its status and interrupting it.
func (s Services) task(read bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, _ := s.caller(r)
		t, err := s.Tasks.Task(r.Context(), r.PathValue("id"))
		if err != nil {
			reply(w, 0, nil, err)
			return
		}
		if !canSee(p, t) {
			reply(w, 0, nil, tasks.ErrNotFound)
			return
		}
		if read && !canRead(p, t) {
			writeError(w, http.StatusForbidden, fmt.Sprintf("这是 %s 在这台设备上建的任务，你只能看到状态或中断它", t.CreatedByName))
			return
		}
		next(w, r)
	}
}

// Package api serves the riftd HTTP API (port 7443 on the tailnet, plus the local socket).
package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"rift/internal/agent"
	"rift/internal/auth"
	"rift/internal/deviceaddr"
	"rift/internal/devices"
	"rift/internal/portmap"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/terminal"
	"rift/internal/workdirs"
)

type InfoFunc func(r *http.Request) protocol.Info

// Services backs the task endpoints; a nil Tasks leaves them unmounted.
type Services struct {
	Tasks    *tasks.Manager
	Workdirs *workdirs.List
	// Heartbeat is the SSE keep-alive interval.
	Heartbeat time.Duration

	// Joined is read on every request because the device can log in while running; nil means never logged in.
	Joined func() Joined
	// Account serves login, logout and the forwarded account routes; nil leaves them unmounted.
	Account Account
	// LocalSettings stands in for the account while logged out; mounted with Account, nil leaves it out.
	LocalSettings LocalSettings
	// Terminals backs the owner's task terminals; nil leaves them unmounted.
	Terminals *terminal.Manager
	// TerminalPing is the terminal WebSocket keep-alive interval.
	TerminalPing time.Duration
	// Remote serves the tailnet listener: no device management, no forwarding, no whitelist edits, no account.
	Remote bool
	// RemoteAgent serves POST /v1/remote-agent for other devices' tasks; mounted only when Remote.
	RemoteAgent http.Handler
	// Providers serves /v1/providers; nil leaves it unmounted. Remotely it is read-only.
	Providers Providers
	// EnvVars serves /v1/env-vars; nil leaves it unmounted. Remotely the list is read-only and devices push to each other.
	EnvVars EnvVars
	// Memories serves /v1/memories and /v1/memory-scopes to the owner, and remotely the devices that share with this one;
	// nil leaves them unmounted.
	Memories Memories
	// Categories has the account's devices agree on what is done where; nil leaves each with its own.
	Categories CategorySync
	// ProjectMarks has them agree on what the user set for projects.
	ProjectMarks ProjectSync
	// Installer serves /v1/agents/{kind}/install for the owner, locally and from the account's other devices.
	Installer Installer
	// Extensions serves the skill and MCP library and device settings to the owner; nil leaves them unmounted.
	Extensions Extensions
	// LoginDone runs when an agent's login terminal ends, so cached agent detection can be dropped.
	LoginDone func(protocol.AgentKind)
	// DeviceSettings is this device's own settings; nil leaves /v1/device-settings unmounted.
	DeviceSettings DeviceSettings
	// Ports connects other devices to services here; mounted only when Remote.
	Ports *portmap.Host
	// PortGrants are the ports opened to people the device is shared with, who SharedWith names by user ID.
	PortGrants *portmap.Grants
	SharedWith func() map[string]string
	// PortMaps holds the ports of other devices opened here, reached through PortReach; never mounted when Remote.
	PortMaps  *portmap.Mapper
	PortReach func() PortReach
	// LoginProxy gives an agent's login command the way out set for its account: vars for its environment, args to go
	// before its own. nil leaves it to the environment.
	LoginProxy func(kind protocol.AgentKind, env []string) (vars, args []string, release func(), err error)
	// AgentEnv is the environment an agent starts with here outside any project; nil is riftd's own.
	AgentEnv func(ctx context.Context, kind protocol.AgentKind) ([]string, error)
	// Updates tells the owner of newer releases; nil leaves /v1/update unmounted.
	Updates Updates
}

// DeviceSettings is this device's own settings that the owner may change from the device itself, from another of their
// devices or from the web (decisions 0111, 0116).
type DeviceSettings interface {
	Get() protocol.DeviceSettings
	// Update changes only the fields change has; RelayProviders only the providers it names.
	Update(change protocol.DeviceSettings) (protocol.DeviceSettings, error)
	// RemoteTerminal says whether the account's other devices and the web may open terminals here.
	RemoteTerminal() bool
	// RemotePorts says whether other devices and the web may open pages served on this device.
	RemotePorts() bool
	// DraftProxy is p as Update would save it for source, the password kept here included.
	DraftProxy(source string, p protocol.ProxySetting) (protocol.ProxySetting, error)
}

// Joined is what exists only after this device has logged in; the zero value means logged out.
type Joined struct {
	Devices *devices.Directory
	// Proxy forwards /v1/devices/{id}/... to other devices.
	Proxy http.Handler
}

func (s Services) joined() Joined {
	if s.Joined == nil {
		return Joined{}
	}
	return s.Joined()
}

func Handler(info InfoFunc, svc Services) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", func(w http.ResponseWriter, r *http.Request) {
		in := info(r)
		if p, _ := svc.caller(r); !p.Owner {
			in.Workdirs = p.Workdirs
			// Where the device sits on its own network is its owner's to hand out (decision 0121).
			in.Addresses = deviceaddr.Tailnet(in.Addresses)
		}
		writeJSON(w, http.StatusOK, in)
	})
	if svc.Remote && svc.RemoteAgent != nil {
		mux.Handle("POST /v1/remote-agent", svc.RemoteAgent)
	}
	if svc.Remote && svc.Ports != nil {
		svc.mountPorts(mux)
	}
	if svc.PortGrants != nil {
		svc.mountPortGrants(mux)
	}
	if !svc.Remote {
		if svc.PortMaps != nil {
			MountPortMaps(mux, svc.PortMaps, svc.PortReach)
		}
		svc.mountDevices(mux, info)
		if svc.Account != nil {
			MountAccount(mux, svc.Account)
			if svc.LocalSettings != nil {
				svc.mountLocalSettings(mux)
			}
		}
	}
	if svc.Providers != nil {
		svc.mountProviders(mux)
	}
	if svc.EnvVars != nil {
		svc.mountEnvVars(mux)
	}
	if svc.Remote && svc.Categories != nil {
		svc.mountCategorySync(mux)
	}
	if svc.Remote && svc.ProjectMarks != nil {
		svc.mountProjectSync(mux)
	}
	if svc.Memories != nil {
		svc.mountMemories(mux)
	}
	if svc.Tasks != nil {
		svc.mountCategories(mux)
		svc.mountProjectMarks(mux)
		svc.mountCleanup(mux)
		svc.mountHub(mux)
		svc.mountTodos(mux)
		svc.mountWorks(mux)
	}
	if svc.Extensions != nil {
		svc.mountExtensions(mux)
	}
	if svc.Workdirs != nil {
		svc.mountReadDirs(mux)
	}
	if svc.Installer != nil {
		svc.mountInstall(mux)
		if svc.Terminals != nil {
			mux.Handle("GET /v1/agents/{kind}/login", ownerGuard(loginOwnerOnly, svc.agentLogin))
		}
	}
	if svc.Updates != nil {
		svc.mountUpdate(mux)
	}
	if svc.DeviceSettings != nil {
		d := svc.DeviceSettings
		mux.Handle("GET /v1/device-settings", settingsOwner(func(w http.ResponseWriter, r *http.Request) {
			reply(w, http.StatusOK, d.Get(), nil)
		}))
		mux.Handle("PUT /v1/device-settings", settingsOwner(func(w http.ResponseWriter, r *http.Request) {
			var req protocol.DeviceSettings
			if !decode(w, r, &req) {
				return
			}
			if svc.Remote && req.MemoryDevices != nil {
				writeError(w, http.StatusForbidden, "新项目的记忆默认共享到哪些设备，请到那台设备上设置")
				return
			}
			for _, p := range req.Proxies {
				if svc.typedOnWeb(w, r, p) {
					return
				}
			}
			cur, err := d.Update(req)
			settingsReply(w, cur, err)
		}))
		mux.Handle("POST /v1/proxy-test", settingsOwner(svc.testProxy))
	}
	if svc.Tasks != nil {
		if svc.Heartbeat == 0 {
			svc.Heartbeat = 15 * time.Second
		}
		svc.mount(mux)
		if !svc.Remote {
			// Agents' MCP servers call back here; the tailnet never gets this route.
			mux.HandleFunc("POST /v1/agent/images", svc.publishImage)
			mux.HandleFunc("GET /v1/agent/images", svc.viewImage)
			mux.HandleFunc("POST /v1/agent/env", svc.agentEnv)
			mux.HandleFunc("PUT /v1/agent/env", svc.agentEnvSave)
			mux.HandleFunc("GET /v1/agent/env", svc.agentEnvList)
			mux.HandleFunc("POST /v1/agent/memories", svc.agentMemory)
			mux.HandleFunc("POST /v1/agent/hub", svc.agentHub)
		}
	}
	if svc.Remote {
		return svc.requireCaller(seenThrough(mux))
	}
	// Waiting for the user's yes to a command of an agent still ends with that command.
	return svc.requireCaller(svc.agentCalls(seenThrough(mux)))
}

func (s Services) mountDevices(mux *http.ServeMux, info InfoFunc) {
	mux.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, r *http.Request) {
		list := []protocol.Device{{Info: info(r), Online: true, Local: true, Mine: true}}
		if d := s.joined().Devices; d != nil {
			list = append(list, d.List()...)
		}
		writeJSON(w, http.StatusOK, list)
	})
	mux.HandleFunc("/v1/devices/{id}/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		proxy := s.joined().Proxy
		if proxy == nil {
			writeError(w, http.StatusNotFound, "这台设备还没有登录，不能访问其他设备")
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

func (s Services) mount(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/workdirs", func(w http.ResponseWriter, r *http.Request) {
		if p, _ := s.caller(r); !p.Owner {
			writeJSON(w, http.StatusOK, append([]string{}, p.Workdirs...))
			return
		}
		writeJSON(w, http.StatusOK, s.Workdirs.All())
	})
	// The owner's other devices and the web add projects here too, picking the folder with /v1/folders (decision 0105).
	mux.Handle("POST /v1/workdirs", ownerGuard(projectsOwnerOnly, s.workdir(s.addWorkdir)))
	mux.Handle("GET /v1/folders", ownerGuard(projectsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		home, err := os.UserHomeDir()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "找不到这台设备的主目录")
			return
		}
		list, err := workdirs.Folders(r.URL.Query().Get("path"), home)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, list)
	}))
	// The owner looks after this device from their other devices and the web as well (decision 0111).
	mux.Handle("DELETE /v1/workdirs", ownerGuard(projectsOwnerOnly, s.removeWorkdir))
	mux.Handle("GET /v1/chat-root", ownerGuard(projectsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.Tasks.ChatRoot())
	}))
	mux.Handle("PUT /v1/chat-root", ownerGuard(projectsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetChatRootRequest
		if !decode(w, r, &req) {
			return
		}
		if err := s.Workdirs.SetChatRoot(req.Path); err != nil {
			var ce *workdirs.ChatRootError
			if errors.As(err, &ce) {
				writeError(w, http.StatusBadRequest, ce.Error())
				return
			}
			reply(w, http.StatusOK, nil, err)
			return
		}
		writeJSON(w, http.StatusOK, s.Tasks.ChatRoot())
	}))

	mux.Handle("GET /v1/worktree-options", ownerGuard(tasks.ErrWorktreeOwnerOnly.Error(), func(w http.ResponseWriter, r *http.Request) {
		opts, err := s.Tasks.WorktreeOptions(r.Context(), tasks.Creator{}, r.URL.Query().Get("workdir"))
		reply(w, http.StatusOK, opts, err)
	}))
	mux.Handle("GET /v1/worktree-branches", ownerGuard(tasks.ErrWorktreeOwnerOnly.Error(), func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		found, err := s.Tasks.WorktreeBranches(r.Context(), q.Get("workdir"), q.Get("q"), protocol.BranchSort(q.Get("sort")))
		reply(w, http.StatusOK, found, err)
	}))
	mux.Handle("GET /v1/worktree-root", ownerGuard(projectsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.Tasks.WorktreeRoot())
	}))
	mux.Handle("PUT /v1/worktree-root", ownerGuard(projectsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetWorktreeRootRequest
		if !decode(w, r, &req) {
			return
		}
		if err := s.Tasks.SetWorktreeRoot(req.Path); err != nil {
			var we *workdirs.WorktreeRootError
			if errors.As(err, &we) {
				writeError(w, http.StatusBadRequest, we.Error())
				return
			}
			reply(w, http.StatusOK, nil, err)
			return
		}
		writeJSON(w, http.StatusOK, s.Tasks.WorktreeRoot())
	}))

	mux.Handle("GET /v1/projects", ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Tasks.Projects(r.Context())
		reply(w, http.StatusOK, list, err)
	}))
	mux.Handle("PUT /v1/projects", ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		var req protocol.UpdateProjectRequest
		if !decode(w, r, &req) {
			return
		}
		p, err := s.Tasks.UpdateProject(r.Context(), req)
		reply(w, http.StatusOK, p, err)
	}))
	mux.Handle("POST /v1/project-repos", ownerGuard(projectsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.AddReposRequest
		if !decode(w, r, &req) {
			return
		}
		p, err := s.Tasks.AddRepos(r.Context(), req)
		reply(w, http.StatusOK, p, err)
	}))
	mux.Handle("DELETE /v1/project-repos", ownerGuard(projectsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.RemoveRepoRequest
		if !decode(w, r, &req) {
			return
		}
		p, err := s.Tasks.RemoveRepo(r.Context(), req)
		reply(w, http.StatusOK, p, err)
	}))
	s.mountProjectRules(mux)
	mux.Handle("GET /v1/agent-env", ownerGuard(agentEnvOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.Tasks.DeviceAgentEnv())
	}))
	mux.Handle("PUT /v1/agent-env", ownerGuard(agentEnvOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.DeviceAgentEnv
		if !decode(w, r, &req) {
			return
		}
		got, err := s.Tasks.SetDeviceAgentEnv(r.Context(), req)
		reply(w, http.StatusOK, got, err)
	}))
	mux.Handle("POST /v1/agent-env/test", ownerGuard(agentEnvOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.TestAgentEnvRequest
		if !decode(w, r, &req) {
			return
		}
		res, err := s.Tasks.TestAgentEnv(r.Context(), req)
		reply(w, http.StatusOK, res, err)
	}))
	mux.Handle("POST /v1/tasks/{id}/init-script/retry", ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusAccepted, struct{}{}, s.Tasks.RetryInitScript(r.Context(), r.PathValue("id")))
	}))

	mux.HandleFunc("GET /v1/tasks", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Tasks.Tasks(r.Context())
		p, _ := s.caller(r)
		visible := []protocol.Task{}
		for _, t := range list {
			if canSee(p, t) {
				visible = append(visible, t)
			}
		}
		reply(w, http.StatusOK, visible, err)
	})
	mux.HandleFunc("POST /v1/tasks", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.CreateTaskRequest
		if !decode(w, r, &req) {
			return
		}
		p, _ := s.caller(r)
		t, err := s.Tasks.CreateAs(r.Context(), creator(p), req)
		reply(w, http.StatusOK, t, err)
	})
	mux.HandleFunc("GET /v1/tasks/search", s.search)
	mux.HandleFunc("GET /v1/tasks/{id}", s.task(false, func(w http.ResponseWriter, r *http.Request) {
		t, err := s.Tasks.Task(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, t, err)
	}))
	mux.HandleFunc("GET /v1/tasks/{id}/events", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, err2 := intParam(r, "limit")
		if q.Has("before") {
			if q.Has("since") {
				writeError(w, http.StatusBadRequest, "since 和 before 不能同时使用")
				return
			}
			before, err1 := strconv.ParseInt(q.Get("before"), 10, 64)
			if err1 != nil || before < 0 {
				writeError(w, http.StatusBadRequest, "before 必须是非负整数")
				return
			}
			if err2 != nil || limit <= 0 {
				writeError(w, http.StatusBadRequest, "使用 before 时 limit 必须是正整数")
				return
			}
			evs, err := s.Tasks.EventsBefore(r.Context(), r.PathValue("id"), before, int(limit), q.Get("carry") == "1")
			w, done := compressed(w, r)
			defer done()
			reply(w, http.StatusOK, evs, err)
			return
		}
		since, err1 := intParam(r, "since")
		if err := errors.Join(err1, err2); err != nil {
			writeError(w, http.StatusBadRequest, "since 和 limit 必须是非负整数")
			return
		}
		evs, err := s.Tasks.Events(r.Context(), r.PathValue("id"), since, int(limit))
		w, done := compressed(w, r)
		defer done()
		reply(w, http.StatusOK, evs, err)
	}))
	mux.HandleFunc("POST /v1/attachments", func(w http.ResponseWriter, r *http.Request) {
		s.uploadAttachment(w, r, "")
	})
	mux.HandleFunc("POST /v1/tasks/{id}/attachments", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		s.uploadAttachment(w, r, r.PathValue("id"))
	}))
	mux.HandleFunc("GET /v1/tasks/{id}/attachments/{aid}", s.task(true, s.readAttachment))
	mux.HandleFunc("POST /v1/tasks/{id}/messages", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SendMessageRequest
		if !decode(w, r, &req) {
			return
		}
		resp, err := s.Tasks.Send(r.Context(), r.PathValue("id"), req)
		reply(w, http.StatusAccepted, resp, err)
	}))
	mux.HandleFunc("PUT /v1/tasks/{id}/queue/{qid}", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.EditQueuedRequest
		if !decode(w, r, &req) {
			return
		}
		reply(w, http.StatusOK, struct{}{}, s.Tasks.EditQueued(r.Context(), r.PathValue("id"), r.PathValue("qid"), req.Text))
	}))
	mux.HandleFunc("DELETE /v1/tasks/{id}/queue/{qid}", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, struct{}{}, s.Tasks.WithdrawQueued(r.Context(), r.PathValue("id"), r.PathValue("qid")))
	}))
	mux.HandleFunc("POST /v1/tasks/{id}/queue/{qid}/steer", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusAccepted, struct{}{}, s.Tasks.SteerQueued(r.Context(), r.PathValue("id"), r.PathValue("qid")))
	}))
	mux.HandleFunc("POST /v1/tasks/{id}/queue/resume", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusAccepted, struct{}{}, s.Tasks.ResumeQueue(r.Context(), r.PathValue("id")))
	}))
	for path, do := range map[string]func(ctx context.Context, task, cut string) (protocol.Task, error){
		"POST /v1/tasks/{id}/continue": s.Tasks.Continue, "POST /v1/tasks/{id}/continue/later": s.Tasks.ContinueLater,
	} {
		mux.HandleFunc(path, s.task(true, func(w http.ResponseWriter, r *http.Request) {
			var req protocol.ContinueTaskRequest
			if !decode(w, r, &req) {
				return
			}
			t, err := do(r.Context(), r.PathValue("id"), req.CutOffID)
			reply(w, http.StatusOK, t, err)
		}))
	}
	mux.HandleFunc("POST /v1/tasks/{id}/permissions/{rid}", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.PermissionDecisionRequest
		if !decode(w, r, &req) {
			return
		}
		resp, err := s.Tasks.Respond(r.Context(), r.PathValue("id"), r.PathValue("rid"), req)
		reply(w, http.StatusOK, resp, err)
	}))
	mux.HandleFunc("POST /v1/tasks/{id}/interrupt", s.task(false, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusAccepted, struct{}{}, s.Tasks.Interrupt(r.Context(), r.PathValue("id")))
	}))
	mux.HandleFunc("POST /v1/tasks/{id}/steps/{step}/stop", s.task(false, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, struct{}{}, s.Tasks.StopStep(r.Context(), r.PathValue("id"), r.PathValue("step")))
	}))
	mux.HandleFunc("POST /v1/tasks/{id}/steps/{step}/background", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, struct{}{}, s.Tasks.BackgroundStep(r.Context(), r.PathValue("id"), r.PathValue("step")))
	}))
	mux.HandleFunc("GET /v1/tasks/{id}/steps/{step}/output", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		out, err := s.Tasks.StepOutput(r.Context(), r.PathValue("id"), r.PathValue("step"))
		reply(w, http.StatusOK, out, err)
	}))
	mux.HandleFunc("GET /v1/tasks/{id}/context", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		u, err := s.Tasks.Context(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, u, err)
	}))
	mux.HandleFunc("GET /v1/tasks/{id}/fork-options", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		p, _ := s.caller(r)
		opts, err := s.Tasks.ForkOptions(r.Context(), creator(p), r.PathValue("id"))
		reply(w, http.StatusOK, opts, err)
	}))
	mux.HandleFunc("POST /v1/tasks/{id}/fork", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.ForkTaskRequest
		if !decode(w, r, &req) {
			return
		}
		p, _ := s.caller(r)
		t, err := s.Tasks.Fork(r.Context(), creator(p), r.PathValue("id"), req)
		reply(w, http.StatusOK, t, err)
	}))
	mux.HandleFunc("GET /v1/tasks/{id}/rewind-options", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		seq, err := strconv.ParseInt(r.URL.Query().Get("at_seq"), 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "at_seq 必须是一条消息的序号")
			return
		}
		p, _ := s.caller(r)
		opts, err := s.Tasks.RewindOptions(r.Context(), creator(p), r.PathValue("id"), seq)
		reply(w, http.StatusOK, opts, err)
	}))
	mux.HandleFunc("POST /v1/tasks/{id}/rewind", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.RewindRequest
		if !decode(w, r, &req) {
			return
		}
		p, _ := s.caller(r)
		t, err := s.Tasks.Rewind(r.Context(), creator(p), r.PathValue("id"), req)
		reply(w, http.StatusOK, t, err)
	}))
	mux.HandleFunc("GET /v1/tasks/{id}/side-questions", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Tasks.SideQuestions(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, list, err)
	}))
	mux.HandleFunc("POST /v1/tasks/{id}/side-questions", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.AskSideQuestionRequest
		if !decode(w, r, &req) {
			return
		}
		q, err := s.Tasks.AskSide(r.Context(), r.PathValue("id"), req.Question)
		reply(w, http.StatusAccepted, q, err)
	}))
	mux.Handle("GET /v1/tasks/{id}/files", ownerGuard("只有设备主人能浏览项目文件", s.task(false, func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Tasks.ListFiles(r.Context(), r.PathValue("id"), r.URL.Query().Get("path"))
		reply(w, http.StatusOK, list, err)
	})))
	mux.Handle("GET /v1/tasks/{id}/files/content", ownerGuard("只有设备主人能浏览项目文件", s.task(false, func(w http.ResponseWriter, r *http.Request) {
		f, err := s.Tasks.ReadFile(r.Context(), r.PathValue("id"), r.URL.Query().Get("path"))
		reply(w, http.StatusOK, f, err)
	})))
	mux.HandleFunc("PUT /v1/tasks/{id}/permission_mode", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetPermissionModeRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.SetPermissionMode(r.Context(), r.PathValue("id"), req.PermissionMode)
		reply(w, http.StatusOK, t, err)
	}))
	mux.HandleFunc("POST /v1/tasks/{id}/plan", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetPlanModeRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.SetPlanMode(r.Context(), r.PathValue("id"), req.Plan)
		reply(w, http.StatusOK, t, err)
	}))
	mux.HandleFunc("PUT /v1/tasks/{id}/model", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetModelRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.SetModel(r.Context(), r.PathValue("id"), req.Model)
		reply(w, http.StatusOK, t, err)
	}))
	mux.Handle("PUT /v1/tasks/{id}/provider", ownerGuard("模型供应商只能设备主人自己使用", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetTaskProviderRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.SetProvider(r.Context(), r.PathValue("id"), req.ProviderID, req.Model)
		reply(w, http.StatusOK, t, err)
	})))
	mux.Handle("PUT /v1/tasks/{id}/agent", ownerGuard("只有设备主人能换 Agent", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetTaskAgentRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.SwitchAgent(r.Context(), r.PathValue("id"), req)
		reply(w, http.StatusOK, t, err)
	})))
	mux.HandleFunc("PUT /v1/tasks/{id}/effort", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetEffortRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.SetEffort(r.Context(), r.PathValue("id"), req.Effort)
		reply(w, http.StatusOK, t, err)
	}))
	mux.HandleFunc("PUT /v1/tasks/{id}/title", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetTitleRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.SetTitle(r.Context(), r.PathValue("id"), req.Title)
		reply(w, http.StatusOK, t, err)
	}))
	mux.HandleFunc("PUT /v1/tasks/{id}/pinned", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetPinnedRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.SetPinned(r.Context(), r.PathValue("id"), req.Pinned)
		reply(w, http.StatusOK, t, err)
	}))
	mux.HandleFunc("PUT /v1/tasks/{id}/seen", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetSeenRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.SetSeen(r.Context(), r.PathValue("id"), req)
		reply(w, http.StatusOK, t, err)
	}))
	mux.HandleFunc("DELETE /v1/tasks/{id}", s.task(false, func(w http.ResponseWriter, r *http.Request) {
		id, q := r.PathValue("id"), r.URL.Query()
		opt := tasks.DeleteOptions{Worktree: q.Get("delete_worktree") == "1", KeepDirty: q.Get("keep_dirty") == "1",
			StopBackground: q.Get("stop_background") == "1", StopTerminals: func() { s.closeTerminals(id) }}
		if p, _ := s.caller(r); opt.Worktree && (!p.Owner || p.Delegated) {
			writeError(w, http.StatusForbidden, "只有设备主人能删除 worktree")
			return
		}
		resp, err := s.Tasks.Delete(r.Context(), id, opt)
		if err == nil {
			// One that was just being opened when the deletion began.
			s.closeTerminals(id)
		}
		reply(w, http.StatusOK, resp, err)
	}))
	mux.HandleFunc("POST /v1/tasks/{id}/archive", s.task(false, func(w http.ResponseWriter, r *http.Request) {
		// Older clients send no body.
		var req protocol.ArchiveTaskRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "请求格式不对")
			return
		}
		var t protocol.Task
		var err error
		if req.DeleteWorktree {
			if p, _ := s.caller(r); !p.Owner || p.Delegated {
				writeError(w, http.StatusForbidden, "只有设备主人能删除 worktree")
				return
			}
			t, err = s.Tasks.ArchiveWithWorktree(r.Context(), r.PathValue("id"))
		} else {
			t, err = s.Tasks.SetArchived(r.Context(), r.PathValue("id"), true, req.DeleteChatFolder)
		}
		if err == nil {
			s.closeTerminals(t.ID)
		}
		reply(w, http.StatusOK, t, err)
	}))
	mux.Handle("GET /v1/tasks/{id}/git", ownerGuard("只有设备主人能查看分支", s.task(false, func(w http.ResponseWriter, r *http.Request) {
		g, err := s.Tasks.Git(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, g, err)
	})))
	mux.HandleFunc("GET /v1/tasks/{id}/worktree-status", s.task(true, func(w http.ResponseWriter, r *http.Request) {
		if p, _ := s.caller(r); !p.Owner || p.Delegated {
			writeError(w, http.StatusForbidden, "只有设备主人能删除 worktree")
			return
		}
		st, err := s.Tasks.WorktreeStatus(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, st, err)
	}))
	mux.HandleFunc("POST /v1/tasks/{id}/unarchive", s.task(false, func(w http.ResponseWriter, r *http.Request) {
		t, err := s.Tasks.Unarchive(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, t, err)
	}))
	mux.Handle("POST /v1/tasks/archive", ownerGuard("只有设备主人能一次归档整个项目的任务", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.ArchiveTasksRequest
		if !decode(w, r, &req) {
			return
		}
		ids, err := s.Tasks.ArchiveWorkdir(r.Context(), req.Workdir)
		s.closeTerminals(ids...)
		reply(w, http.StatusOK, protocol.ArchiveTasksResponse{TaskIDs: ids}, err)
	}))
	mux.HandleFunc("GET /v1/commands", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		p, _ := s.caller(r)
		list, err := s.Tasks.CommandsAs(r.Context(), creator(p), protocol.AgentKind(q.Get("agent")), q.Get("workdir"))
		reply(w, http.StatusOK, list, err)
	})
	mux.HandleFunc("GET /v1/events", s.stream)
	s.mountTerminal(mux)
}

// ownerOnly guards routes that read init scripts or change project settings: running a script is running a command.
const projectsOwnerOnly = "只有设备主人能查看和修改项目设置"
const agentEnvOwnerOnly = "只有设备主人能查看和修改 Agent 启动环境"

func ownerOnly(h http.HandlerFunc) http.Handler {
	return ownerGuard(projectsOwnerOnly, h)
}

func (s Services) mountReadDirs(mux *http.ServeMux) {
	mux.Handle("GET /v1/read-dirs", readDirsOwner(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, protocol.ReadDirs{Dirs: s.Workdirs.ReadDirs()})
	}))
	mux.Handle("DELETE /v1/read-dirs", readDirsOwner(func(w http.ResponseWriter, r *http.Request) {
		dirs, err := s.Workdirs.RemoveReadDir(r.URL.Query().Get("path"))
		reply(w, http.StatusOK, protocol.ReadDirs{Dirs: dirs}, err)
	}))
}

// readDirsOwner lets through the owner, but not a device acting for someone under a delegation.
func readDirsOwner(h http.HandlerFunc) http.Handler {
	return ownerGuard("只有设备主人能管理只读目录", func(w http.ResponseWriter, r *http.Request) {
		if p, _ := auth.From(r.Context()); p.Delegated {
			writeError(w, http.StatusForbidden, "只有设备主人能管理只读目录")
			return
		}
		h(w, r)
	})
}

// settingsOwner lets the owner through, but not a device acting for someone under a delegation.
func settingsOwner(h http.HandlerFunc) http.Handler {
	return ownerGuard(projectsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		if p, _ := auth.From(r.Context()); p.Delegated {
			writeError(w, http.StatusForbidden, projectsOwnerOnly)
			return
		}
		h(w, r)
	})
}

func ownerGuard(msg string, h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := auth.From(r.Context()); !ok || !p.Owner || p.Delegated {
			writeError(w, http.StatusForbidden, msg)
			return
		}
		h(w, r)
	})
}

// addWorkdir adds a project, which is at once as the user set it on their other devices.
func (s Services) addWorkdir(dir string) ([]string, error) {
	list, err := s.Workdirs.Add(dir)
	if err == nil && s.Tasks != nil {
		s.Tasks.FollowProjects()
	}
	return list, err
}

// removeWorkdir takes a project off the list, wherever the owner asks for it: one with a task still running or waiting
// stays, since the task could go on using a folder riftd no longer allows (decision 0111).
func (s Services) removeWorkdir(w http.ResponseWriter, r *http.Request) {
	var req protocol.WorkdirRequest
	if !decode(w, r, &req) {
		return
	}
	busy, err := s.Tasks.RunningIn(r.Context(), req.Path)
	if err != nil {
		reply(w, 0, nil, err)
		return
	}
	if busy {
		writeError(w, http.StatusConflict, "这个项目里还有任务在运行")
		return
	}
	list, err := s.Tasks.RemoveProject(req.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s Services) workdir(op func(string) ([]string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req protocol.WorkdirRequest
		if !decode(w, r, &req) {
			return
		}
		list, err := op(req.Path)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, list)
	}
}

// stream pushes every task snapshot, then replays only the tasks named in since; clients fetch other
// history per task when it is opened (decision 0095). It subscribes before reading the store, then
// drops live events it has already replayed, so a reconnect with the last seen seqs misses nothing.
// Raw agent output stays in the store but is not sent: no client shows it (decision 0093).
// A synced frame follows the last snapshot: a task the client had that was not among them was deleted
// while it was away; removed tells of a deletion as it happens (decision 0129).
func (s Services) stream(w http.ResponseWriter, r *http.Request) {
	since, err := parseSince(r.URL.Query().Get("since"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// only=tasks leaves out what is said in them, for a phone that only waits for one to end.
	onlyTasks := r.URL.Query().Get("only") == "tasks"
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "不支持事件流")
		return
	}
	p, _ := s.caller(r)
	notices, cancel := s.Tasks.Subscribe(1024)
	defer cancel()

	ctx := r.Context()
	// readable remembers, per task, whether this caller may see its events; snapshots always come before events.
	readable := map[string]bool{}
	canStream := func(id string) bool {
		ok, known := readable[id]
		if !known {
			t, err := s.Tasks.Task(ctx, id)
			ok = err == nil && canRead(p, t)
			readable[id] = ok
		}
		return ok
	}
	list, err := s.Tasks.Tasks(ctx)
	if err != nil {
		reply(w, 0, nil, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)

	for _, t := range list {
		if !canSee(p, t) {
			continue
		}
		if !sse(w, "task", t) {
			return
		}
		readable[t.ID] = canRead(p, t)
	}
	if !sse(w, "synced", struct{}{}) {
		return
	}
	flusher.Flush()
	sent := map[string]int64{}
	for _, t := range list {
		from, listed := since[t.ID]
		if !listed || !canSee(p, t) || !readable[t.ID] {
			continue
		}
		evs, err := s.Tasks.Events(ctx, t.ID, from, 0)
		if errors.Is(err, tasks.ErrNotFound) {
			continue // deleted since the snapshot; its removed notice is on the way
		}
		if err != nil {
			log.Printf("replay %s: %v", t.ID, err)
			return
		}
		sent[t.ID] = from
		for _, ev := range evs {
			if !sse(w, "event", ev) {
				return
			}
			sent[t.ID] = ev.Seq
		}
	}
	flusher.Flush()

	tick := time.NewTicker(s.Heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		case n, ok := <-notices:
			if !ok {
				return // fell behind; the client reconnects with its last seqs
			}
			switch {
			case n.Todos:
				if p.Owner && !onlyTasks && !sse(w, "todos", struct{}{}) {
					return
				}
			case n.Works:
				if p.Owner && !onlyTasks && !sse(w, "works", struct{}{}) {
					return
				}
			case n.Projects:
				if p.Owner && !sse(w, "projects", struct{}{}) {
					return
				}
			case n.Removed != nil:
				if canSee(p, *n.Removed) && !sse(w, "removed", protocol.TaskRemoved{ID: n.Removed.ID}) {
					return
				}
			case n.Task != nil:
				if !canSee(p, *n.Task) {
					break
				}
				readable[n.Task.ID] = canRead(p, *n.Task)
				if !sse(w, "task", n.Task) {
					return
				}
			case onlyTasks || n.Event.Type == protocol.EventRaw:
				continue
			case !canStream(n.Event.TaskID):
			case n.Event.Seq > sent[n.Event.TaskID]:
				if !sse(w, "event", n.Event) {
					return
				}
				sent[n.Event.TaskID] = n.Event.Seq
			}
		}
		flusher.Flush()
	}
}

func sse(w http.ResponseWriter, name string, v any) bool {
	b, err := json.Marshal(v)
	if err != nil {
		return false
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
	return err == nil
}

// parseSince reads "task_id:seq,task_id:seq"; tasks not listed are replayed from the start.
func parseSince(raw string) (map[string]int64, error) {
	out := map[string]int64{}
	if raw == "" {
		return out, nil
	}
	for part := range strings.SplitSeq(raw, ",") {
		id, seq, ok := strings.Cut(part, ":")
		n, err := strconv.ParseInt(seq, 10, 64)
		if !ok || id == "" || err != nil || n < 0 {
			return nil, fmt.Errorf("since 格式应为 任务ID:序号,任务ID:序号")
		}
		out[id] = n
	}
	return out, nil
}

func intParam(r *http.Request, key string) (int64, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("bad %s", key)
	}
	return n, nil
}

func (s Services) uploadAttachment(w http.ResponseWriter, r *http.Request, taskID string) {
	// Independent of decode()'s 1 MiB JSON ceiling; image vs file limits are enforced inside Tasks.
	r.Body = http.MaxBytesReader(w, r.Body, tasks.MaxFileBytes+(1<<20))
	p, _ := s.caller(r)
	by := creator(p)

	var (
		src        io.Reader
		filename   string
		hintedMIME string
	)
	ct := r.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(ct)
	if mediaType == "multipart/form-data" {
		mr, err := r.MultipartReader()
		if err != nil {
			writeError(w, http.StatusBadRequest, "上传格式不对")
			return
		}
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				var mbe *http.MaxBytesError
				if errors.As(err, &mbe) {
					writeError(w, http.StatusRequestEntityTooLarge, "文件不能超过 20 MB")
					return
				}
				writeError(w, http.StatusBadRequest, "上传内容无法读取")
				return
			}
			if part.FormName() == "file" {
				src = part
				filename = part.FileName()
				hintedMIME = part.Header.Get("Content-Type")
				defer part.Close()
				break
			}
			_ = part.Close()
		}
		if src == nil {
			writeError(w, http.StatusBadRequest, "缺少上传文件")
			return
		}
	} else {
		src = r.Body
		// Older apps name it in X-Filename alone.
		filename = r.Header.Get("X-Filename")
		if _, params, err := mime.ParseMediaType(r.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
			filename = params["filename"]
		}
		hintedMIME = ct
	}

	var (
		ref protocol.AttachmentRef
		err error
	)
	if taskID == "" {
		ref, err = s.Tasks.UploadStaging(r.Context(), by, filename, hintedMIME, src)
	} else {
		ref, err = s.Tasks.UploadTaskAttachment(r.Context(), taskID, by, filename, hintedMIME, src)
	}
	// A body that ended early is the sender's problem (a dropped connection, a cut-off form), not riftd's.
	if errors.Is(err, io.ErrUnexpectedEOF) {
		writeError(w, http.StatusBadRequest, "上传没有传完，请重新上传")
		return
	}
	reply(w, http.StatusOK, ref, err)
}

func (s Services) readAttachment(w http.ResponseWriter, r *http.Request) {
	open := s.Tasks.OpenShown
	if r.URL.Query().Get("own") != "" {
		open = s.Tasks.OpenAttachment
	}
	ref, rc, err := open(r.Context(), r.PathValue("id"), r.PathValue("aid"))
	if err != nil {
		reply(w, 0, nil, err)
		return
	}
	defer rc.Close()
	sendAttachment(w, ref, rc)
}

func sendAttachment(w http.ResponseWriter, ref protocol.AttachmentRef, r io.Reader) {
	w.Header().Set("Content-Type", ref.MIME)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("Content-Length", strconv.FormatInt(ref.Size, 10))
	if disp := mime.FormatMediaType("inline", map[string]string{"filename": ref.Name}); disp != "" {
		w.Header().Set("Content-Disposition", disp)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, r)
}

// viewImage gives an agent an image its conversation shows.
func (s Services) viewImage(w http.ResponseWriter, r *http.Request) {
	ref, data, err := s.Tasks.ViewImage(r.Context(), bearerToken(r), r.URL.Query().Get("image"))
	if errors.Is(err, tasks.ErrAgentToken) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		reply(w, 0, nil, err)
		return
	}
	sendAttachment(w, ref, bytes.NewReader(data))
}

func (s Services) publishImage(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		writeError(w, http.StatusNotFound, tasks.ErrAgentToken.Error())
		return
	}
	var req protocol.PublishImageRequest
	if !decode(w, r, &req) {
		return
	}
	out, err := s.Tasks.PublishImage(r.Context(), token, req.Path)
	if errors.Is(err, tasks.ErrAgentToken) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	reply(w, http.StatusOK, out, err)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式不对")
		return false
	}
	return true
}

// decodeStrict is decode for a request from another device: a field this riftd does not know means the sender means
// something else by it, so the request is refused rather than done halfway.
func decodeStrict(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式不对")
		return false
	}
	return true
}

func reply(w http.ResponseWriter, status int, v any, err error) {
	var ue *tasks.UserError
	var te *tasks.TooLargeError
	var re *tasks.ResolvedError
	var refused *agent.RefusedError
	var folder *tasks.ChatFolderError
	var gitErr *tasks.GitError
	var conflict *tasks.ConflictError
	switch {
	case err == nil:
		writeJSON(w, status, v)
	case errors.As(err, &ue):
		writeError(w, http.StatusBadRequest, ue.Msg)
	case errors.As(err, &te):
		writeError(w, http.StatusRequestEntityTooLarge, te.Msg)
	case errors.As(err, &re):
		writeJSON(w, http.StatusConflict, struct {
			protocol.PermissionDecisionResponse
			Error string `json:"error"`
		}{re.Resp, re.Error()})
	case errors.As(err, &refused):
		writeError(w, http.StatusBadGateway, refused.Msg)
	case errors.Is(err, tasks.ErrCommandsUnavailable):
		writeError(w, http.StatusBadGateway, tasks.ErrCommandsUnavailable.Error())
	case errors.Is(err, tasks.ErrOutsideProject), errors.Is(err, tasks.ErrChatOwnerOnly), errors.Is(err, tasks.ErrWorktreeOwnerOnly):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.As(err, &conflict):
		writeJSON(w, http.StatusConflict, protocol.ErrorResponse{Error: conflict.Msg, Code: conflict.Code})
	case errors.As(err, &gitErr):
		writeError(w, http.StatusInternalServerError, gitErr.Error())
	case errors.As(err, &folder):
		log.Printf("api: %v", err)
		writeError(w, http.StatusInternalServerError, folder.Error())
	case errors.Is(err, tasks.ErrNotFound), errors.Is(err, tasks.ErrNoWork), errors.Is(err, store.ErrNoTodo), errors.Is(err, tasks.ErrStepNotFound), errors.Is(err, workdirs.ErrNotProject),
		errors.Is(err, tasks.ErrFileNotFound), errors.Is(err, tasks.ErrAttachmentNotFound), errors.Is(err, tasks.ErrImageGone), errors.Is(err, tasks.ErrChatFolderGone):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, tasks.ErrWaiting), errors.Is(err, tasks.ErrNotRunning), errors.Is(err, tasks.ErrDuplicate),
		errors.Is(err, tasks.ErrQueuedGone), errors.Is(err, tasks.ErrStepFinished), errors.Is(err, tasks.ErrNoProcess),
		errors.Is(err, tasks.ErrInitRunning), errors.Is(err, tasks.ErrInitPending), errors.Is(err, tasks.ErrInitDelivered),
		errors.Is(err, tasks.ErrSideIdle), errors.Is(err, tasks.ErrSideBusy), errors.Is(err, tasks.ErrContextUnsupported), errors.Is(err, tasks.ErrForkUnsupported),
		errors.Is(err, tasks.ErrRewindUnsupported), errors.Is(err, tasks.ErrRewindBusy), errors.Is(err, tasks.ErrRewindBackground),
		errors.Is(err, tasks.ErrArchiveRunning), errors.Is(err, tasks.ErrArchiveWaiting), errors.Is(err, tasks.ErrChatArchived),
		errors.Is(err, tasks.ErrChatArchiveOld), errors.Is(err, tasks.ErrDeleteRunning), errors.Is(err, tasks.ErrDeleteWaiting):
		writeError(w, http.StatusConflict, err.Error())
	default:
		log.Printf("api: %v", err)
		writeError(w, http.StatusInternalServerError, "riftd 内部错误")
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, protocol.ErrorResponse{Error: msg})
}

type gzipWriter struct {
	http.ResponseWriter
	zip *gzip.Writer
}

func (g gzipWriter) Write(b []byte) (int, error) { return g.zip.Write(b) }

// compressed packs the response when the caller can read that; the devices on the way pass it on or unpack it.
func compressed(w http.ResponseWriter, r *http.Request) (http.ResponseWriter, func()) {
	w.Header().Set("Vary", "Accept-Encoding")
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		return w, func() {}
	}
	w.Header().Set("Content-Encoding", "gzip")
	zip := gzip.NewWriter(w)
	return gzipWriter{w, zip}, func() { _ = zip.Close() }
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

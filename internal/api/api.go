// Package api serves the riftd HTTP API (port 7443 on the tailnet, plus the local socket).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"rift/internal/agent"
	"rift/internal/auth"
	"rift/internal/devices"
	"rift/internal/protocol"
	"rift/internal/serverclient"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

type InfoFunc func(r *http.Request) protocol.Info

// Services backs the task endpoints; a nil Tasks leaves them unmounted.
type Services struct {
	Tasks    *tasks.Manager
	Workdirs *workdirs.List
	// Heartbeat is the SSE keep-alive interval.
	Heartbeat time.Duration

	// Joined is read on every request because the device can join while running; nil means never joined.
	Joined func() Joined
	// Join joins a rift-server while running; nil leaves POST /v1/join unmounted.
	Join func(ctx context.Context, link string) error
	// Remote serves the tailnet listener: no device management, no forwarding, no whitelist edits, no joining.
	Remote bool
}

// Joined is what exists only after this device has joined a rift-server; the zero value means not joined.
type Joined struct {
	Devices *devices.Directory
	// Proxy forwards /v1/devices/{id}/... to other devices.
	Proxy       http.Handler
	JoinCommand func(ctx context.Context, kind string) (protocol.JoinCommandResponse, error)
}

// AlreadyJoinedError means this device has already joined ServerURL.
type AlreadyJoinedError struct{ ServerURL string }

func (e *AlreadyJoinedError) Error() string { return "这台设备已经加入过 " + e.ServerURL }

func (s Services) joined() Joined {
	if s.Joined == nil {
		return Joined{}
	}
	return s.Joined()
}

func Handler(info InfoFunc, svc Services) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, info(r))
	})
	if !svc.Remote {
		svc.mountDevices(mux, info)
	}
	if svc.Tasks != nil {
		if svc.Heartbeat == 0 {
			svc.Heartbeat = 15 * time.Second
		}
		svc.mount(mux)
	}
	return mux
}

func (s Services) mountDevices(mux *http.ServeMux, info InfoFunc) {
	mux.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, r *http.Request) {
		list := []protocol.Device{{Info: info(r), Online: true, Local: true}}
		if d := s.joined().Devices; d != nil {
			list = append(list, d.List()...)
		}
		writeJSON(w, http.StatusOK, list)
	})
	mux.HandleFunc("POST /v1/devices/join-command", func(w http.ResponseWriter, r *http.Request) {
		joinCommand := s.joined().JoinCommand
		if joinCommand == nil {
			writeError(w, http.StatusConflict, "这台设备还没有加入，不能添加其他设备")
			return
		}
		var req protocol.JoinCommandRequest
		if r.ContentLength != 0 && !decode(w, r, &req) {
			return
		}
		jc, err := joinCommand(r.Context(), req.Kind)
		if err != nil {
			writeError(w, http.StatusBadGateway, "向服务端申请加入命令失败："+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, jc)
	})
	mux.HandleFunc("/v1/devices/{id}/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		proxy := s.joined().Proxy
		if proxy == nil {
			writeError(w, http.StatusNotFound, "这台设备还没有加入，不能访问其他设备")
			return
		}
		proxy.ServeHTTP(w, r)
	})
	if s.Join != nil {
		mux.HandleFunc("POST /v1/join", func(w http.ResponseWriter, r *http.Request) {
			var req protocol.JoinServerRequest
			if !decode(w, r, &req) {
				return
			}
			serverURL, _, err := serverclient.ParseJoin(req.Link)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			if err := s.Join(r.Context(), req.Link); err != nil {
				status, msg := joinFailure(serverURL, err)
				writeError(w, status, msg)
				return
			}
			writeJSON(w, http.StatusOK, info(r))
		})
	}
}

// joinFailure turns a join error into a status and a message for the user; neither may carry the join code or any credential.
func joinFailure(serverURL string, err error) (int, string) {
	var aj *AlreadyJoinedError
	var se *serverclient.StatusError
	switch {
	case errors.As(err, &aj):
		return http.StatusConflict, aj.Error()
	case errors.As(err, &se) && se.Status == http.StatusUnauthorized:
		return http.StatusUnprocessableEntity, "加入码无效或已过期，请重新生成"
	case errors.As(err, &se):
		msg := se.Message
		if msg == "" {
			msg = http.StatusText(se.Status)
		}
		return http.StatusBadGateway, "服务端拒绝了加入：" + msg
	case errors.Is(err, serverclient.ErrUnreachable):
		return http.StatusBadGateway, "连不上服务端 " + serverURL + "，请检查地址和网络"
	default:
		log.Printf("join: %v", err)
		return http.StatusInternalServerError, "加入失败：" + err.Error()
	}
}

func (s Services) mount(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/workdirs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.Workdirs.All())
	})
	if !s.Remote {
		mux.HandleFunc("POST /v1/workdirs", s.workdir(s.Workdirs.Add))
		mux.HandleFunc("DELETE /v1/workdirs", s.workdir(s.Workdirs.Remove))
	}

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
	mux.Handle("POST /v1/tasks/{id}/init-script/retry", ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusAccepted, struct{}{}, s.Tasks.RetryInitScript(r.Context(), r.PathValue("id")))
	}))

	mux.HandleFunc("GET /v1/tasks", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Tasks.Tasks(r.Context())
		reply(w, http.StatusOK, list, err)
	})
	mux.HandleFunc("POST /v1/tasks", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.CreateTaskRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.Create(r.Context(), req)
		reply(w, http.StatusOK, t, err)
	})
	mux.HandleFunc("GET /v1/tasks/search", s.search)
	mux.HandleFunc("GET /v1/tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		t, err := s.Tasks.Task(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, t, err)
	})
	mux.HandleFunc("GET /v1/tasks/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		since, err1 := intParam(r, "since")
		limit, err2 := intParam(r, "limit")
		if err := errors.Join(err1, err2); err != nil {
			writeError(w, http.StatusBadRequest, "since 和 limit 必须是非负整数")
			return
		}
		evs, err := s.Tasks.Events(r.Context(), r.PathValue("id"), since, int(limit))
		reply(w, http.StatusOK, evs, err)
	})
	mux.HandleFunc("POST /v1/tasks/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SendMessageRequest
		if !decode(w, r, &req) {
			return
		}
		resp, err := s.Tasks.Send(r.Context(), r.PathValue("id"), req)
		reply(w, http.StatusAccepted, resp, err)
	})
	mux.HandleFunc("PUT /v1/tasks/{id}/queue/{qid}", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.EditQueuedRequest
		if !decode(w, r, &req) {
			return
		}
		reply(w, http.StatusOK, struct{}{}, s.Tasks.EditQueued(r.Context(), r.PathValue("id"), r.PathValue("qid"), req.Text))
	})
	mux.HandleFunc("DELETE /v1/tasks/{id}/queue/{qid}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, struct{}{}, s.Tasks.WithdrawQueued(r.Context(), r.PathValue("id"), r.PathValue("qid")))
	})
	mux.HandleFunc("POST /v1/tasks/{id}/queue/{qid}/steer", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusAccepted, struct{}{}, s.Tasks.SteerQueued(r.Context(), r.PathValue("id"), r.PathValue("qid")))
	})
	mux.HandleFunc("POST /v1/tasks/{id}/queue/resume", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusAccepted, struct{}{}, s.Tasks.ResumeQueue(r.Context(), r.PathValue("id")))
	})
	mux.HandleFunc("POST /v1/tasks/{id}/permissions/{rid}", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.PermissionDecisionRequest
		if !decode(w, r, &req) {
			return
		}
		resp, err := s.Tasks.Respond(r.Context(), r.PathValue("id"), r.PathValue("rid"), req)
		reply(w, http.StatusOK, resp, err)
	})
	mux.HandleFunc("POST /v1/tasks/{id}/interrupt", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusAccepted, struct{}{}, s.Tasks.Interrupt(r.Context(), r.PathValue("id")))
	})
	mux.HandleFunc("POST /v1/tasks/{id}/steps/{step}/stop", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, struct{}{}, s.Tasks.StopStep(r.Context(), r.PathValue("id"), r.PathValue("step")))
	})
	mux.HandleFunc("POST /v1/tasks/{id}/steps/{step}/background", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, struct{}{}, s.Tasks.BackgroundStep(r.Context(), r.PathValue("id"), r.PathValue("step")))
	})
	mux.HandleFunc("GET /v1/tasks/{id}/steps/{step}/output", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.Tasks.StepOutput(r.Context(), r.PathValue("id"), r.PathValue("step"))
		reply(w, http.StatusOK, out, err)
	})
	mux.HandleFunc("GET /v1/tasks/{id}/side-questions", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Tasks.SideQuestions(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, list, err)
	})
	mux.HandleFunc("POST /v1/tasks/{id}/side-questions", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.AskSideQuestionRequest
		if !decode(w, r, &req) {
			return
		}
		q, err := s.Tasks.AskSide(r.Context(), r.PathValue("id"), req.Question)
		reply(w, http.StatusAccepted, q, err)
	})
	mux.Handle("GET /v1/tasks/{id}/files", ownerGuard("只有设备主人能浏览项目文件", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Tasks.ListFiles(r.Context(), r.PathValue("id"), r.URL.Query().Get("path"))
		reply(w, http.StatusOK, list, err)
	}))
	mux.Handle("GET /v1/tasks/{id}/files/content", ownerGuard("只有设备主人能浏览项目文件", func(w http.ResponseWriter, r *http.Request) {
		f, err := s.Tasks.ReadFile(r.Context(), r.PathValue("id"), r.URL.Query().Get("path"))
		reply(w, http.StatusOK, f, err)
	}))
	mux.HandleFunc("PUT /v1/tasks/{id}/permission_mode", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetPermissionModeRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.SetPermissionMode(r.Context(), r.PathValue("id"), req.PermissionMode)
		reply(w, http.StatusOK, t, err)
	})
	mux.HandleFunc("POST /v1/tasks/{id}/plan", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetPlanModeRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.SetPlanMode(r.Context(), r.PathValue("id"), req.Plan)
		reply(w, http.StatusOK, t, err)
	})
	mux.HandleFunc("PUT /v1/tasks/{id}/title", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetTitleRequest
		if !decode(w, r, &req) {
			return
		}
		t, err := s.Tasks.SetTitle(r.Context(), r.PathValue("id"), req.Title)
		reply(w, http.StatusOK, t, err)
	})
	mux.HandleFunc("POST /v1/tasks/{id}/archive", func(w http.ResponseWriter, r *http.Request) {
		t, err := s.Tasks.SetArchived(r.Context(), r.PathValue("id"), true)
		reply(w, http.StatusOK, t, err)
	})
	mux.HandleFunc("POST /v1/tasks/{id}/unarchive", func(w http.ResponseWriter, r *http.Request) {
		t, err := s.Tasks.SetArchived(r.Context(), r.PathValue("id"), false)
		reply(w, http.StatusOK, t, err)
	})
	mux.HandleFunc("POST /v1/tasks/archive", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.ArchiveTasksRequest
		if !decode(w, r, &req) {
			return
		}
		ids, err := s.Tasks.ArchiveWorkdir(r.Context(), req.Workdir)
		reply(w, http.StatusOK, protocol.ArchiveTasksResponse{TaskIDs: ids}, err)
	})
	mux.HandleFunc("GET /v1/commands", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		list, err := s.Tasks.Commands(r.Context(), protocol.AgentKind(q.Get("agent")), q.Get("workdir"))
		reply(w, http.StatusOK, list, err)
	})
	mux.HandleFunc("GET /v1/events", s.stream)
}

// ownerOnly guards routes that read init scripts or change project settings: running a script is running a command.
func ownerOnly(h http.HandlerFunc) http.Handler {
	return ownerGuard("只有设备主人能查看和修改项目设置", h)
}

func ownerGuard(msg string, h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := auth.From(r.Context()); !ok || !p.Owner {
			writeError(w, http.StatusForbidden, msg)
			return
		}
		h(w, r)
	})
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

// stream pushes task snapshots and events over SSE. It subscribes before reading the store, then
// drops live events it has already replayed, so a reconnect with the last seen seqs misses nothing.
func (s Services) stream(w http.ResponseWriter, r *http.Request) {
	since, err := parseSince(r.URL.Query().Get("since"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "不支持事件流")
		return
	}
	notices, cancel := s.Tasks.Subscribe(1024)
	defer cancel()

	ctx := r.Context()
	list, err := s.Tasks.Tasks(ctx)
	if err != nil {
		reply(w, 0, nil, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)

	sent := map[string]int64{}
	for _, t := range list {
		if !sse(w, "task", t) {
			return
		}
		evs, err := s.Tasks.Events(ctx, t.ID, since[t.ID], 0)
		if err != nil {
			log.Printf("replay %s: %v", t.ID, err)
			return
		}
		sent[t.ID] = since[t.ID]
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
			case n.Task != nil:
				if !sse(w, "task", n.Task) {
					return
				}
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

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式不对")
		return false
	}
	return true
}

func reply(w http.ResponseWriter, status int, v any, err error) {
	var ue *tasks.UserError
	var re *tasks.ResolvedError
	var refused *agent.RefusedError
	switch {
	case err == nil:
		writeJSON(w, status, v)
	case errors.As(err, &ue):
		writeError(w, http.StatusBadRequest, ue.Msg)
	case errors.As(err, &re):
		writeJSON(w, http.StatusConflict, struct {
			protocol.PermissionDecisionResponse
			Error string `json:"error"`
		}{re.Resp, re.Error()})
	case errors.As(err, &refused):
		writeError(w, http.StatusBadGateway, refused.Msg)
	case errors.Is(err, tasks.ErrCommandsUnavailable):
		writeError(w, http.StatusBadGateway, tasks.ErrCommandsUnavailable.Error())
	case errors.Is(err, tasks.ErrOutsideProject):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, tasks.ErrNotFound), errors.Is(err, tasks.ErrStepNotFound), errors.Is(err, workdirs.ErrNotProject),
		errors.Is(err, tasks.ErrFileNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, tasks.ErrWaiting), errors.Is(err, tasks.ErrNotRunning), errors.Is(err, tasks.ErrDuplicate),
		errors.Is(err, tasks.ErrQueuedGone), errors.Is(err, tasks.ErrStepFinished), errors.Is(err, tasks.ErrNoProcess),
		errors.Is(err, tasks.ErrInitRunning), errors.Is(err, tasks.ErrInitPending), errors.Is(err, tasks.ErrInitDelivered),
		errors.Is(err, tasks.ErrSideIdle), errors.Is(err, tasks.ErrSideBusy),
		errors.Is(err, tasks.ErrArchiveRunning), errors.Is(err, tasks.ErrArchiveWaiting):
		writeError(w, http.StatusConflict, err.Error())
	default:
		log.Printf("api: %v", err)
		writeError(w, http.StatusInternalServerError, "riftd 内部错误")
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, protocol.ErrorResponse{Error: msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

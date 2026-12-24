package envvars

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

// Backend is rift-server as this package needs it (serverclient.Client in production).
type Backend interface {
	EnvVars(ctx context.Context) (protocol.EnvVarsResponse, error)
	PutEnvVar(ctx context.Context, v protocol.EnvVarMeta) (protocol.EnvVarMeta, error)
	DeleteEnvVar(ctx context.Context, id string, revision int64) error
	PutEnvVarHeld(ctx context.Context, h protocol.EnvVarHeld) error
}

// Error is a failure in words for the user, with the HTTP status to answer; it never holds a value.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

var (
	errLoggedOut = &Error{http.StatusConflict, "这台设备还没有登录，不能使用环境变量"}
	errGone      = &Error{http.StatusNotFound, "找不到这个环境变量"}
	errChanged   = &Error{http.StatusConflict, "刚在另一台设备上改过，收到最新内容后请重试"}
	errBehind    = &Error{http.StatusConflict, "正在等其他设备送来最新内容，收到后再改"}
	errNoValue   = &Error{http.StatusConflict, "这个环境变量的值不在这台设备上，请到有它的设备上修改，或者重新填写"}
	errOffline   = &Error{http.StatusBadGateway, "暂时连不上服务端，请稍后再试"}
	errNobody    = &Error{http.StatusConflict, "要先有另一台选中的设备在线，收到最新内容后才能从这台设备上移除"}
	errNotPicked = &Error{http.StatusForbidden, "没有选中这两台设备之间传送这个环境变量"}
)

// Service edits the account's variables and carries each value to the devices the user picked, and to no other.
type Service struct {
	Store *Store
	// Account is the current login; ok is false while logged out.
	Account func() (b Backend, selfDeviceID string, ok bool)
	// Devices is this device's directory of the others.
	Devices func() []protocol.Device
	// DeviceKey is the hash of the public key this device has pinned for another; SelfKey is its own.
	DeviceKey func(deviceID string) (string, error)
	SelfKey   func() string
	// Dial reaches the other devices' riftd over mutual TLS 1.3; nil while logged out.
	Dial func() http.RoundTripper
	// RetryEvery is how long to wait before sending a device the same revision again; 0 is a minute.
	RetryEvery time.Duration

	// syncMu keeps two runs of Sync from pushing the same thing twice.
	syncMu sync.Mutex
	// mu guards what follows and every read-then-write of Store. It is never held while talking to anyone.
	mu sync.Mutex
	// writing holds the IDs whose write to the server is under way: only the writer settles those.
	writing  map[string]bool
	cache    []protocol.EnvVarMeta
	cached   bool
	lastPush map[string]push
	outdated map[string]bool
}

func (s *Service) account() (Backend, string, error) {
	b, self, ok := s.Account()
	if !ok {
		return nil, "", errLoggedOut
	}
	return b, self, nil
}

// refused tells the server saying no from not knowing whether it took the write.
func refused(err error) bool {
	var st interface{ HTTPStatus() int }
	return errors.As(err, &st) && st.HTTPStatus() >= 400 && st.HTTPStatus() < 500
}

// told is err for the user: what the server said, or that it could not be reached.
func told(err error) error {
	var said interface {
		HTTPStatus() int
		UserMessage() string
	}
	if !errors.As(err, &said) || !refused(err) {
		return errOffline
	}
	switch {
	case said.HTTPStatus() == http.StatusUnauthorized:
		return &Error{http.StatusConflict, "这台设备的登录已失效，请重新登录"}
	// An unknown route answers without our JSON message: the server predates variables.
	case said.UserMessage() == "":
		return &Error{http.StatusBadGateway, "服务端版本太旧，还不支持环境变量，请先升级服务端"}
	}
	return &Error{said.HTTPStatus(), said.UserMessage()}
}

// stored turns a failure of the local file into words for the user.
func stored(err error) error {
	if errors.Is(err, errLoose) || errors.Is(err, errCorrupt) {
		return &Error{http.StatusConflict, err.Error()}
	}
	return err
}

func newID(prefix string) string {
	b := make([]byte, 9)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// fetch reads the server's list, falling back to the last one when it cannot be reached; synced says which.
func (s *Service) fetch(ctx context.Context, b Backend) (vars []protocol.EnvVarMeta, synced bool, err error) {
	resp, err := b.EnvVars(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.cache, s.cached = resp.Vars, true
		return resp.Vars, true, nil
	}
	if refused(err) || !s.cached {
		return nil, false, told(err)
	}
	return s.cache, false, nil
}

func find(vars []protocol.EnvVarMeta, id string) (protocol.EnvVarMeta, bool) {
	i := slices.IndexFunc(vars, func(v protocol.EnvVarMeta) bool { return v.ID == id })
	if i < 0 {
		return protocol.EnvVarMeta{}, false
	}
	return vars[i], true
}

// List is every variable of the account as this device sees it, without values.
func (s *Service) List(ctx context.Context) (protocol.EnvVarsView, error) {
	b, self, err := s.account()
	if err != nil {
		return protocol.EnvVarsView{}, err
	}
	vars, synced, err := s.fetch(ctx, b)
	if err != nil {
		return protocol.EnvVarsView{}, err
	}
	recs, err := s.Store.All()
	if err != nil {
		return protocol.EnvVarsView{}, stored(err)
	}
	out := protocol.EnvVarsView{Vars: []protocol.EnvVarView{}, Synced: synced, SelfDeviceID: self}
	for _, v := range vars {
		out.Vars = append(out.Vars, s.view(v, recs, self))
	}
	return out, nil
}

func (s *Service) view(v protocol.EnvVarMeta, recs map[string]Record, self string) protocol.EnvVarView {
	r, have := recs[v.ID]
	out := protocol.EnvVarView{Var: v, HasValue: have && !r.Leaving, Devices: []protocol.EnvVarDeviceState{}}
	held := func(id string) int64 {
		if id != self {
			return v.Held[id]
		}
		if !have {
			return 0
		}
		return r.Revision
	}
	own := s.own()
	known := func(id string) bool { return id == self || own[id].Info.DeviceID != "" }
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range v.DeviceIDs {
		if !known(id) {
			continue
		}
		st := protocol.EnvVarDeviceState{DeviceID: id, State: protocol.EnvVarWaiting, NeedsUpdate: s.outdated[id]}
		if held(id) == v.Revision {
			st.State = protocol.EnvVarReady
		}
		out.Devices = append(out.Devices, st)
	}
	left := []string{self}
	for id := range own {
		left = append(left, id)
	}
	slices.Sort(left)
	for _, id := range left {
		if held(id) > 0 && !slices.Contains(v.DeviceIDs, id) {
			out.Devices = append(out.Devices, protocol.EnvVarDeviceState{DeviceID: id, State: protocol.EnvVarRemoving})
		}
	}
	return out
}

// own is the account's other computers and servers: the only ones a value may go to.
func (s *Service) own() map[string]protocol.Device {
	out := map[string]protocol.Device{}
	if s.Devices == nil {
		return out
	}
	for _, d := range s.Devices() {
		if d.Mine && d.Info.DeviceID != "" && (d.Kind == protocol.KindComputer || d.Kind == protocol.KindServer) {
			out[d.Info.DeviceID] = d
		}
	}
	return out
}

// pick turns the device IDs the user chose into devices with their keys; one already picked keeps the key it was picked with.
func (s *Service) pick(ids []string, self string, before []protocol.EnvVarDevice) ([]protocol.EnvVarDevice, error) {
	own := s.own()
	var out []protocol.EnvVarDevice
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			continue
		}
		if id == self {
			out = append(out, protocol.EnvVarDevice{DeviceID: self, KeyHash: s.SelfKey()})
			continue
		}
		d, ok := own[id]
		if !ok {
			return nil, &Error{http.StatusBadRequest, "只能选自己账号里的电脑和服务器设备"}
		}
		if at := slices.IndexFunc(before, func(b protocol.EnvVarDevice) bool { return b.DeviceID == id }); at >= 0 {
			out = append(out, before[at])
			continue
		}
		key, err := s.DeviceKey(id)
		if err != nil || key == "" {
			return nil, &Error{http.StatusConflict, "还不能确认 " + d.Info.Name + " 的身份，等它上线后再选"}
		}
		out = append(out, protocol.EnvVarDevice{DeviceID: id, KeyHash: key})
	}
	return out, nil
}

func deviceIDs(ds []protocol.EnvVarDevice) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.DeviceID
	}
	return out
}

// checked is req as a new variable's record on this device, or why it cannot be one.
func (s *Service) checked(req protocol.SaveEnvVarRequest, self string) (Record, error) {
	name := strings.TrimSpace(req.Name)
	if err := CheckName(name); err != nil {
		return Record{}, &Error{http.StatusBadRequest, err.Error()}
	}
	value, err := CleanValue(req.Value)
	if err != nil {
		return Record{}, &Error{http.StatusBadRequest, err.Error()}
	}
	ids := req.DeviceIDs
	if len(ids) == 0 {
		ids = []string{self}
	}
	if !slices.Contains(ids, self) {
		return Record{}, &Error{http.StatusBadRequest, "新建时要包含当前设备"}
	}
	devices, err := s.pick(ids, self, nil)
	if err != nil {
		return Record{}, err
	}
	return Record{ID: newID("ev_"), Name: name, Note: CleanNote(req.Note), Value: value, Devices: devices, Revision: 1, WriteID: newID("w_"), Pending: true}, nil
}

// Create stores a new variable here and tells the server its name, note and devices.
func (s *Service) Create(ctx context.Context, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) {
	b, self, err := s.account()
	if err != nil {
		return protocol.EnvVarView{}, err
	}
	r, err := s.checked(req, self)
	if err != nil {
		return protocol.EnvVarView{}, err
	}
	return s.write(ctx, b, self, r)
}

// Update changes a variable whose current value is on this device.
func (s *Service) Update(ctx context.Context, id string, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) {
	b, self, err := s.account()
	if err != nil {
		return protocol.EnvVarView{}, err
	}
	name := strings.TrimSpace(req.Name)
	if err := CheckName(name); err != nil {
		return protocol.EnvVarView{}, &Error{http.StatusBadRequest, err.Error()}
	}
	cur, err := s.current(ctx, b, id, req.Revision)
	if err != nil {
		return protocol.EnvVarView{}, err
	}
	recs, err := s.Store.All()
	if err != nil {
		return protocol.EnvVarView{}, stored(err)
	}
	old, ok := recs[id]
	switch {
	case !ok || old.Leaving:
		return protocol.EnvVarView{}, errNoValue
	case old.Pending || old.Revision != cur.Revision:
		return protocol.EnvVarView{}, errBehind
	}
	r := old
	r.Name, r.Note = name, CleanNote(req.Note)
	if req.Value != "" {
		if r.Value, err = CleanValue(req.Value); err != nil {
			return protocol.EnvVarView{}, &Error{http.StatusBadRequest, err.Error()}
		}
	}
	if r.Devices, err = s.pick(req.DeviceIDs, self, old.Devices); err != nil {
		return protocol.EnvVarView{}, err
	}
	if len(r.Devices) == 0 {
		return protocol.EnvVarView{}, &Error{http.StatusBadRequest, "至少要选一台设备"}
	}
	if !slices.Contains(req.DeviceIDs, self) {
		own := s.own()
		if !slices.ContainsFunc(r.Devices, func(d protocol.EnvVarDevice) bool { return own[d.DeviceID].Online }) {
			return protocol.EnvVarView{}, errNobody
		}
		r.Leaving = true
	}
	r.Revision, r.WriteID, r.Pending, r.Prev = old.Revision+1, newID("w_"), true, &old
	return s.write(ctx, b, self, r)
}

// current is the server's word on id, which must still be at the revision the user was looking at.
func (s *Service) current(ctx context.Context, b Backend, id string, revision int64) (protocol.EnvVarMeta, error) {
	vars, synced, err := s.fetch(ctx, b)
	if err != nil {
		return protocol.EnvVarMeta{}, err
	}
	if !synced {
		return protocol.EnvVarMeta{}, errOffline
	}
	cur, ok := find(vars, id)
	if !ok {
		return protocol.EnvVarMeta{}, errGone
	}
	if cur.Revision != revision {
		return protocol.EnvVarMeta{}, errChanged
	}
	return cur, nil
}

// write puts r, one revision ahead of the server, here first and then on the server. The server saying no puts back what
// was here; no answer leaves r pending, for the next look at the server to settle.
func (s *Service) write(ctx context.Context, b Backend, self string, r Record) (protocol.EnvVarView, error) {
	if err := s.begin(r); err != nil {
		return protocol.EnvVarView{}, err
	}
	meta, err := b.PutEnvVar(ctx, protocol.EnvVarMeta{ID: r.ID, Name: r.Name, Note: r.Note, DeviceIDs: deviceIDs(r.Devices), Revision: r.Revision - 1, WriteID: r.WriteID})
	s.mu.Lock()
	delete(s.writing, r.ID)
	var saveErr error
	if err == nil {
		r.Pending, r.Prev = false, nil
		saveErr = s.Store.Put(r)
	} else if refused(err) {
		saveErr = s.restore(r)
	}
	s.mu.Unlock()
	if err != nil {
		var st interface{ HTTPStatus() int }
		if r.Prev != nil && errors.As(err, &st) && st.HTTPStatus() == http.StatusConflict {
			// Either the name is taken, which the server words itself, or someone else wrote first.
			if vars, synced, ferr := s.fetch(ctx, b); ferr == nil && synced {
				if cur, ok := find(vars, r.ID); ok && cur.Revision != r.Revision-1 {
					return protocol.EnvVarView{}, errChanged
				}
			}
		}
		return protocol.EnvVarView{}, told(err)
	}
	if saveErr != nil {
		return protocol.EnvVarView{}, stored(saveErr)
	}
	return s.view(meta, map[string]Record{r.ID: r}, self), nil
}

// begin stores r and marks it as being written, unless another write of it is under way or changed it meanwhile.
func (s *Service) begin(r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.writing[r.ID] {
		return errChanged
	}
	recs, err := s.Store.All()
	if err != nil {
		return stored(err)
	}
	if now := recs[r.ID]; r.Prev != nil && now.WriteID != r.Prev.WriteID {
		return errChanged
	}
	if err := s.Store.Put(r); err != nil {
		return stored(err)
	}
	if s.writing == nil {
		s.writing = map[string]bool{}
	}
	s.writing[r.ID] = true
	return nil
}

// restore puts back what was here before r. Caller holds s.mu.
func (s *Service) restore(r Record) error {
	if r.Prev == nil {
		return s.Store.Delete(r.ID)
	}
	return s.Store.Put(*r.Prev)
}

// Delete removes a variable for the whole account; every device holding it drops the value when it next looks.
func (s *Service) Delete(ctx context.Context, id string, revision int64) error {
	b, _, err := s.account()
	if err != nil {
		return err
	}
	if err := b.DeleteEnvVar(ctx, id, revision); err != nil {
		return told(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return stored(s.Store.Delete(id))
}

// Replace is for a device without the value: the old variable goes and one of the same name typed in here takes its place.
func (s *Service) Replace(ctx context.Context, id string, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) {
	b, self, err := s.account()
	if err != nil {
		return protocol.EnvVarView{}, err
	}
	r, err := s.checked(req, self)
	if err != nil {
		return protocol.EnvVarView{}, err
	}
	if err := s.Delete(ctx, id, req.Revision); err != nil {
		return protocol.EnvVarView{}, err
	}
	return s.write(ctx, b, self, r)
}

// Save is an agent on this device saving a credential it found here: a new variable on this device alone, or a new value
// for one whose value is here, which keeps its devices and, unless there is a new one, its note.
func (s *Service) Save(ctx context.Context, name, note, value string) error {
	b, _, err := s.account()
	if err != nil {
		return err
	}
	vars, synced, err := s.fetch(ctx, b)
	if err != nil {
		return err
	}
	if !synced {
		return errOffline
	}
	defer func() { go s.Sync(context.WithoutCancel(ctx)) }()
	i := slices.IndexFunc(vars, func(v protocol.EnvVarMeta) bool { return strings.EqualFold(v.Name, name) })
	if i < 0 {
		_, err := s.Create(ctx, protocol.SaveEnvVarRequest{Name: name, Note: note, Value: value})
		return err
	}
	cur := vars[i]
	recs, err := s.Store.All()
	if err != nil {
		return stored(err)
	}
	if r, ok := recs[cur.ID]; !ok || r.Leaving {
		own, where := s.own(), []string{}
		for _, id := range cur.DeviceIDs {
			if d, ok := own[id]; ok {
				where = append(where, d.Info.Name)
			}
		}
		return &Error{http.StatusConflict, "已经有叫 " + cur.Name + " 的环境变量，值不在这台设备上（" + strings.Join(where, "、") + "），请用户在设置里处理"}
	}
	if value, err = CleanValue(value); err != nil {
		return &Error{http.StatusBadRequest, err.Error()}
	}
	if note == "" {
		note = cur.Note
	}
	own := s.own()
	_, self, _ := s.account()
	ids := slices.DeleteFunc(slices.Clone(cur.DeviceIDs), func(id string) bool { return id != self && own[id].Info.DeviceID == "" })
	_, err = s.Update(ctx, cur.ID, protocol.SaveEnvVarRequest{Name: cur.Name, Note: note, Value: value, DeviceIDs: ids, Revision: cur.Revision})
	return err
}

// Values is what this device holds for names; missing lists those it has no value for.
func (s *Service) Values(names []string) (values map[string]string, missing []string, err error) {
	recs, err := s.Store.All()
	if err != nil {
		return nil, nil, stored(err)
	}
	byName := map[string]string{}
	for _, r := range recs {
		if !r.Leaving {
			byName[r.Name] = r.Value
		}
	}
	values = map[string]string{}
	for _, n := range names {
		if v, ok := byName[n]; ok {
			values[n] = v
		} else {
			missing = append(missing, n)
		}
	}
	return values, missing, nil
}

// Refs is what agents on this device are told about the account's variables; nothing while logged out.
func (s *Service) Refs(ctx context.Context) ([]protocol.EnvVarRef, error) {
	l, err := s.List(ctx)
	if errors.Is(err, errLoggedOut) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	own := s.own()
	var out []protocol.EnvVarRef
	for _, v := range l.Vars {
		ref := protocol.EnvVarRef{Name: v.Var.Name, Note: v.Var.Note, HasValue: v.HasValue}
		for _, id := range v.Var.DeviceIDs {
			if d, ok := own[id]; ok && v.Var.Held[id] > 0 {
				ref.Devices = append(ref.Devices, d.Info.Name)
			}
		}
		out = append(out, ref)
	}
	return out, nil
}

// SoleValues counts the values no other device is known to hold: logging out here loses them.
func (s *Service) SoleValues(ctx context.Context) (int, error) {
	recs, err := s.Store.All()
	if err != nil {
		return 0, stored(err)
	}
	var vars []protocol.EnvVarMeta
	self := ""
	if b, id, err := s.account(); err == nil {
		self = id
		vars, _, _ = s.fetch(ctx, b)
	}
	own, n := s.own(), 0
	for id := range recs {
		v, _ := find(vars, id)
		elsewhere := false
		for d, rev := range v.Held {
			elsewhere = elsewhere || d != self && rev > 0 && own[d].Info.DeviceID != ""
		}
		if !elsewhere {
			n++
		}
	}
	return n, nil
}

// Forget drops every value, for logout or another account signing in.
func (s *Service) Forget() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cache, s.cached, s.lastPush, s.outdated = nil, false, nil, nil
	return s.Store.Clear()
}

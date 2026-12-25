package envvars

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"maps"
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
	// ReplaceEnvVar puts v in the place of id, both steps or neither.
	ReplaceEnvVar(ctx context.Context, id string, revision int64, v protocol.EnvVarMeta) (protocol.EnvVarMeta, error)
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
	errOldServer = &Error{http.StatusBadGateway, "服务端版本太旧，还不支持普通变量，请先升级服务端"}
	errKind      = &Error{http.StatusBadRequest, "不能直接改变量的类型，要重新填写一个同名的"}
	errMismatch  = &Error{http.StatusConflict, "服务端的记录和这台电脑上的不一致，没有保存。可以删除这个环境变量后重新添加"}
	errSeeFirst  = &Error{http.StatusConflict, "这个环境变量是从别的设备送来的，要送到哪些设备还没有在这台电脑上确认过。请用户先在 Rift 设置里编辑它"}
	// ErrLooksSecret asks the user about a plain variable that looks like a credential.
	ErrLooksSecret = &Error{http.StatusConflict, "这个值像是密码或密钥。存成普通变量后，所有设备上都会有它，Agent 能直接看到"}
	errNotPicked   = &Error{http.StatusForbidden, "没有选中这两台设备之间传送这个环境变量"}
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
	// Secret says why text looks like it holds a credential, or one of known, which maps values to names; empty when it does
	// not. nil asks nobody.
	Secret func(text string, known map[string]string) string
	// RetryEvery is the longest to wait before sending a device the same revision again; 0 is a minute.
	RetryEvery time.Duration

	// Later runs a function once d has passed; nil leaves what failed to the next Sync somebody else asks for.
	Later func(d time.Duration, run func())

	// syncMu keeps two runs of Sync from pushing the same thing twice.
	syncMu sync.Mutex
	// mu guards what follows and every read-then-write of Store. It is never held while talking to anyone.
	mu sync.Mutex
	// writing holds the IDs whose write to the server is under way: only the writer settles those.
	writing  map[string]bool
	cache    []protocol.EnvVarMeta
	cached   bool
	lastPush map[string]push
	outdated map[tooOld]bool
	// arranged is whether Later is to run Sync.
	arranged bool
}

// tooOld is a device whose Rift does not take variables of a kind.
type tooOld struct {
	device string
	kind   protocol.EnvVarKind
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
	if refused(err) {
		return nil, false, told(err)
	}
	vars = s.lastKnown()
	if !s.cached && len(vars) == 0 {
		return nil, false, told(err)
	}
	return vars, false, nil
}

// lastKnown is the server's list as last read or, before the first read, what this device keeps. Caller holds s.mu.
func (s *Service) lastKnown() []protocol.EnvVarMeta {
	if s.cached {
		return s.cache
	}
	recs, err := s.Store.All()
	if err != nil {
		return nil
	}
	var out []protocol.EnvVarMeta
	for _, id := range slices.Sorted(maps.Keys(recs)) {
		r := recs[id]
		out = append(out, protocol.EnvVarMeta{ID: r.ID, Name: r.Name, Note: r.Note, Kind: r.Kind, DeviceIDs: deviceIDs(r.Devices), Revision: r.Revision, WriteID: r.WriteID})
	}
	return out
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
	out := protocol.EnvVarsView{Vars: []protocol.EnvVarView{}, Synced: synced, SelfDeviceID: self, Codes: s.codes(self)}
	for _, v := range vars {
		out.Vars = append(out.Vars, s.view(v, recs, self))
	}
	return out, nil
}

func (s *Service) codes(self string) map[string]string {
	out := map[string]string{}
	add := func(id, hash string) {
		if c := Code(hash); c != "" {
			out[id] = c
		}
	}
	if s.SelfKey != nil {
		add(self, s.SelfKey())
	}
	for id := range s.own() {
		if hash, err := s.DeviceKey(id); err == nil {
			add(id, hash)
		}
	}
	return out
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
	if have {
		out.Var.Kind = r.Kind
	}
	if out.HasValue && r.Kind == protocol.EnvVarPlain {
		out.Value = r.Value
	}
	if out.HasValue {
		out.Unconfirmed, out.Behind = r.Unconfirmed, !r.Pending && r.Revision < v.Revision
		for _, d := range r.Devices {
			if known(d.DeviceID) {
				out.Picked = append(out.Picked, d.DeviceID)
			}
		}
	}
	left := []string{self}
	for id := range own {
		left = append(left, id)
	}
	slices.Sort(left)
	goes := v.DeviceIDs
	if out.Var.Kind == protocol.EnvVarPlain {
		goes = left
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range goes {
		if !known(id) {
			continue
		}
		st := protocol.EnvVarDeviceState{DeviceID: id, State: protocol.EnvVarWaiting, NeedsUpdate: s.outdated[tooOld{id, out.Var.Kind}]}
		if held(id) == v.Revision {
			st.State = protocol.EnvVarReady
		}
		out.Devices = append(out.Devices, st)
	}
	for _, id := range left {
		if held(id) > 0 && !slices.Contains(goes, id) {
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
		at := slices.IndexFunc(before, func(b protocol.EnvVarDevice) bool { return b.DeviceID == id })
		if !ok && at >= 0 {
			// It left the account since it was picked.
			continue
		}
		if !ok {
			return nil, &Error{http.StatusBadRequest, "只能选自己账号里的电脑和服务器设备"}
		}
		if at >= 0 {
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
	if err := checkName(req.Kind, name); err != nil {
		return Record{}, &Error{http.StatusBadRequest, err.Error()}
	}
	value, err := cleanValue(req.Kind, req.Value)
	if err != nil {
		return Record{}, &Error{http.StatusBadRequest, err.Error()}
	}
	r := Record{ID: newID("ev_"), Name: name, Note: CleanNote(req.Note), Kind: req.Kind, Value: value, Revision: 1, WriteID: newID("w_"), Pending: true}
	if req.Kind == protocol.EnvVarPlain {
		return r, nil
	}
	ids := req.DeviceIDs
	if len(ids) == 0 {
		ids = []string{self}
	}
	if !slices.Contains(ids, self) {
		return Record{}, &Error{http.StatusBadRequest, "新建时要包含当前设备"}
	}
	if r.Devices, err = s.pick(ids, self, nil); err != nil {
		return Record{}, err
	}
	return r, nil
}

// askIfSecret is ErrLooksSecret for a plain r that looks like a credential, unless the user has been asked. The value of
// the variable except, whose place r takes, is no reason to ask: making it plain is what the user is doing.
func (s *Service) askIfSecret(r Record, asked bool, except string) error {
	if r.Kind != protocol.EnvVarPlain || asked {
		return nil
	}
	if namesSecret(r.Name) {
		return ErrLooksSecret
	}
	if s.Secret == nil {
		return nil
	}
	known, err := s.secrets(except)
	if err != nil {
		return err
	}
	if s.Secret(r.Name+"="+r.Value, known) != "" {
		return ErrLooksSecret
	}
	return nil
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
	if err := s.askIfSecret(r, req.PlainOK, ""); err != nil {
		return protocol.EnvVarView{}, err
	}
	return s.write(ctx, self, r, b.PutEnvVar)
}

// Update changes a variable whose current value is on this device.
func (s *Service) Update(ctx context.Context, id string, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) {
	b, self, err := s.account()
	if err != nil {
		return protocol.EnvVarView{}, err
	}
	name := strings.TrimSpace(req.Name)
	if err := checkName(req.Kind, name); err != nil {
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
	case old.Kind != req.Kind:
		return protocol.EnvVarView{}, errKind
	case old.Pending || old.Revision != cur.Revision:
		return protocol.EnvVarView{}, errBehind
	case !sameAsHere(cur, old):
		return protocol.EnvVarView{}, errMismatch
	}
	r := old
	r.Name, r.Note, r.Unconfirmed = name, CleanNote(req.Note), false
	if req.Value != "" {
		if r.Value, err = cleanValue(r.Kind, req.Value); err != nil {
			return protocol.EnvVarView{}, &Error{http.StatusBadRequest, err.Error()}
		}
	}
	r.Revision, r.WriteID, r.Pending, r.Prev = old.Revision+1, newID("w_"), true, &old
	if r.Kind == protocol.EnvVarPlain {
		if err := s.askIfSecret(r, req.PlainOK || r.Name == old.Name && r.Value == old.Value, ""); err != nil {
			return protocol.EnvVarView{}, err
		}
		return s.write(ctx, self, r, b.PutEnvVar)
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
	return s.write(ctx, self, r, b.PutEnvVar)
}

// sameAsHere is whether the server tells of a variable what this device, holding the same revision, recorded itself. If
// not, somebody changed the list behind the user's back, and nothing more is typed into it.
func sameAsHere(v protocol.EnvVarMeta, r Record) bool {
	theirs, ours := slices.Clone(v.DeviceIDs), deviceIDs(r.Devices)
	slices.Sort(theirs)
	slices.Sort(ours)
	return v.Name == r.Name && v.Kind == r.Kind && v.WriteID == r.WriteID && slices.Equal(theirs, ours)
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
func (s *Service) write(ctx context.Context, self string, r Record,
	put func(context.Context, protocol.EnvVarMeta) (protocol.EnvVarMeta, error)) (protocol.EnvVarView, error) {
	if err := s.begin(r); err != nil {
		return protocol.EnvVarView{}, err
	}
	meta, err := put(ctx, protocol.EnvVarMeta{ID: r.ID, Name: r.Name, Note: r.Note, Kind: r.Kind, DeviceIDs: deviceIDs(r.Devices), Revision: r.Revision - 1, WriteID: r.WriteID})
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
			if b, _, aerr := s.account(); aerr == nil {
				if vars, synced, ferr := s.fetch(ctx, b); ferr == nil && synced {
					if cur, ok := find(vars, r.ID); ok && cur.Revision != r.Revision-1 {
						return protocol.EnvVarView{}, errChanged
					}
				}
			}
		}
		var said interface{ HTTPStatus() int }
		if r.Kind == protocol.EnvVarPlain && errors.As(err, &said) && said.HTTPStatus() == http.StatusBadRequest {
			// All it could object to was checked here: what is left is a server that does not know kinds.
			return protocol.EnvVarView{}, errOldServer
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

// Replace is for a device without the latest value, and for changing the kind: the old variable goes and one of the same
// name typed in here takes its place. Only the value of a plain one may be left out, to keep it: that of a secret would
// come to light, and this is open to agents.
func (s *Service) Replace(ctx context.Context, id string, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) {
	b, self, err := s.account()
	if err != nil {
		return protocol.EnvVarView{}, err
	}
	if req.Value == "" {
		recs, err := s.Store.All()
		if err != nil {
			return protocol.EnvVarView{}, stored(err)
		}
		if old := recs[id]; old.Kind == protocol.EnvVarPlain && !old.Pending && old.Revision == req.Revision {
			req.Value = old.Value
		}
	}
	r, err := s.checked(req, self)
	if err != nil {
		return protocol.EnvVarView{}, err
	}
	if err := s.askIfSecret(r, req.PlainOK, id); err != nil {
		return protocol.EnvVarView{}, err
	}
	v, err := s.write(ctx, self, r, func(ctx context.Context, meta protocol.EnvVarMeta) (protocol.EnvVarMeta, error) {
		return b.ReplaceEnvVar(ctx, id, req.Revision, meta)
	})
	if err != nil {
		return protocol.EnvVarView{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return v, stored(s.Store.Delete(id))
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
	recs, err := s.Store.All()
	if err != nil {
		return stored(err)
	}
	// Which variable the name means, and where its value goes, is what this device recorded; the server is not asked.
	for _, r := range recs {
		if r.Leaving || !strings.EqualFold(r.Name, name) {
			continue
		}
		if r.Name != name {
			return &Error{http.StatusConflict, "已经有叫 " + r.Name + " 的环境变量，只是大小写不同。要替换它的值，请用这个名字"}
		}
		if r.Kind == protocol.EnvVarPlain {
			return errPlainSave(r.Name)
		}
		if r.Unconfirmed && len(r.Devices) > 1 {
			return errSeeFirst
		}
		cur, ok := find(vars, r.ID)
		if !ok {
			return errGone
		}
		if value, err = CleanValue(value); err != nil {
			return &Error{http.StatusBadRequest, err.Error()}
		}
		if note == "" {
			note = r.Note
		}
		_, err = s.Update(ctx, r.ID, protocol.SaveEnvVarRequest{Name: name, Note: note, Value: value, DeviceIDs: deviceIDs(r.Devices), Revision: cur.Revision})
		return err
	}
	if i := slices.IndexFunc(vars, func(v protocol.EnvVarMeta) bool { return strings.EqualFold(v.Name, name) }); i >= 0 {
		if vars[i].Kind == protocol.EnvVarPlain {
			return errPlainSave(vars[i].Name)
		}
		own, where := s.own(), []string{}
		for _, id := range vars[i].DeviceIDs {
			if d, ok := own[id]; ok {
				where = append(where, d.Info.Name)
			}
		}
		return &Error{http.StatusConflict, "已经有叫 " + vars[i].Name + " 的环境变量，值不在这台设备上（" + strings.Join(where, "、") + "），请用户在设置里处理"}
	}
	_, err = s.Create(ctx, protocol.SaveEnvVarRequest{Name: name, Note: note, Value: value})
	return err
}

func errPlainSave(name string) error {
	return &Error{http.StatusConflict, name + " 是普通变量，所有设备上都有，Agent 能直接看到，不能把凭证存进去。请换一个名字"}
}

// byName is what each name stands for on this device now.
func byName(recs map[string]Record) map[string]Record {
	out := map[string]Record{}
	for _, id := range slices.Sorted(maps.Keys(recs)) {
		// While one takes another's place, the new one is the one being written.
		if r := recs[id]; !r.Leaving && (out[r.Name].ID == "" || r.Pending) {
			out[r.Name] = r
		}
	}
	return out
}

// Values is what this device holds for names; plain lists those that are no secret, missing those it has no value for.
func (s *Service) Values(names []string) (values map[string]string, plain, missing []string, err error) {
	recs, err := s.Store.All()
	if err != nil {
		return nil, nil, nil, stored(err)
	}
	held := byName(recs)
	values = map[string]string{}
	for _, n := range names {
		r, ok := held[n]
		if !ok {
			missing = append(missing, n)
			continue
		}
		values[n] = r.Value
		if r.Kind == protocol.EnvVarPlain {
			plain = append(plain, n)
		}
	}
	return values, plain, missing, nil
}

// Plain maps the plain variables here to their values, for the environment agents start with. The names are checked once
// more: some would change whose login or endpoint an agent uses.
func (s *Service) Plain() (map[string]string, error) {
	recs, err := s.Store.All()
	if err != nil {
		return nil, stored(err)
	}
	out := map[string]string{}
	for name, r := range byName(recs) {
		if r.Kind == protocol.EnvVarPlain && CheckPlainName(name) == nil {
			out[name] = r.Value
		}
	}
	return out, nil
}

// AllValues maps the value of every secret held here, one on its way out too, to its name: for keeping them out of other
// records.
func (s *Service) AllValues() (map[string]string, error) { return s.secrets("") }

func (s *Service) secrets(except string) (map[string]string, error) {
	recs, err := s.Store.All()
	if err != nil {
		return nil, stored(err)
	}
	out := map[string]string{}
	maps.DeleteFunc(recs, func(id string, r Record) bool { return id == except || r.Kind == protocol.EnvVarPlain })
	for _, r := range recs {
		if r.Prev != nil {
			out[r.Prev.Value] = r.Prev.Name
		}
	}
	for _, r := range recs {
		out[r.Value] = r.Name
	}
	return out, nil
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
	return s.refs(l.Vars), nil
}

// Known is Refs as last heard, without asking anyone.
func (s *Service) Known() []protocol.EnvVarRef {
	_, self, err := s.account()
	if err != nil {
		return nil
	}
	recs, err := s.Store.All()
	if err != nil {
		return nil
	}
	s.mu.Lock()
	vars := s.lastKnown()
	s.mu.Unlock()
	var views []protocol.EnvVarView
	for _, v := range vars {
		views = append(views, s.view(v, recs, self))
	}
	return s.refs(views)
}

func (s *Service) refs(views []protocol.EnvVarView) []protocol.EnvVarRef {
	own := s.own()
	var out []protocol.EnvVarRef
	for _, v := range views {
		ref := protocol.EnvVarRef{Name: v.Var.Name, Note: v.Var.Note, Kind: v.Var.Kind, HasValue: v.HasValue, Value: v.Value, Behind: v.Behind}
		for _, st := range v.Devices {
			if d, ok := own[st.DeviceID]; ok && v.Var.Held[st.DeviceID] > 0 && st.State != protocol.EnvVarRemoving {
				ref.Devices = append(ref.Devices, d.Info.Name)
			}
		}
		for _, id := range v.Picked {
			if d, ok := own[id]; ok {
				ref.SendsTo = append(ref.SendsTo, d.Info.Name)
			}
		}
		out = append(out, ref)
	}
	return out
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
	for id, r := range recs {
		v, _ := find(vars, id)
		elsewhere := false
		for d, rev := range v.Held {
			elsewhere = elsewhere || d != self && rev >= r.Revision && own[d].Info.DeviceID != ""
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

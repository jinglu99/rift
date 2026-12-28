package tasks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"rift/internal/protocol"
	"rift/internal/store"
)

const (
	// bringWait bounds how long word of a task may be held up by the images in it, which may be on another device. Less
	// than doWait: the device they come from may be waiting for an answer itself.
	bringWait = 15 * time.Second
	// maxBrought is how many images are taken along with one text.
	maxBrought = 20
)

// ErrImageGone means an image another task showed is not there any more, or never was.
var ErrImageGone = errors.New("这张图已经不在了")

var shownImage = regexp.MustCompile(`!\[[^\]\n]*\]\(` + regexp.QuoteMeta(protocol.AttachmentURLPrefix) + `[A-Za-z0-9_-]+\)`)

// imagesIn are the ids of the attachments text has addresses of, each once.
func imagesIn(text string) []string {
	var ids []string
	for _, sub := range attachmentURL.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(ids, sub[1]) {
			ids = append(ids, sub[1])
		}
	}
	return ids
}

// copyID is what conversation to's own copy of an image is called: always the same, so that there is only ever one.
func copyID(to, id string) string {
	sum := sha256.Sum256([]byte(to + " " + id))
	return "a_" + hex.EncodeToString(sum[:8])
}

// bring gives conversation to its own copies of the images in text, which came to it from another task, and returns text
// with their addresses (decision 0225). One that cannot be had now keeps its address: it is asked for again when it is
// looked at, and missed says why it cannot. No lock may be held: images may come from another device.
func (m *Manager) bring(ctx context.Context, to string, from protocol.MessageFrom, text string) (out string, missed error) {
	ids := imagesIn(text)
	if len(ids) == 0 || m.opt.DataDir == "" {
		return text, nil
	}
	if k, ok := m.kinship(to); !ok || !k.owner {
		return text, nil
	}
	ctx, cancel := context.WithTimeout(ctx, bringWait)
	defer cancel()
	for _, id := range ids[:min(len(ids), maxBrought)] {
		if err := m.take(ctx, to, from, id); err != nil && !errors.Is(err, ErrImageGone) {
			log.Printf("task %s: image %s of %s: %v", to, id, from.TaskID, err)
			missed = err
		}
	}
	return m.pointed(context.WithoutCancel(ctx), to, text), missed
}

// pointed is text with the addresses of conversation to's own copies, where it has some.
func (m *Manager) pointed(ctx context.Context, to, text string) string {
	return attachmentURL.ReplaceAllStringFunc(text, func(address string) string {
		own := copyID(to, strings.TrimPrefix(address, protocol.AttachmentURLPrefix))
		if _, err := m.opt.Store.Attachment(ctx, own); err != nil {
			return address
		}
		return protocol.AttachmentURLPrefix + own
	})
}

// bringReported gets the images in what task id is about to be told.
func (m *Manager) bringReported(ctx context.Context, id string) {
	all, err := m.opt.Store.Reports(ctx, id)
	if err != nil {
		// tell says so.
		return
	}
	ctx, cancel := context.WithTimeout(ctx, bringWait)
	defer cancel()
	for _, r := range all {
		if !bossWord(r.From.Kind) {
			m.bring(ctx, id, r.From, r.Text)
		}
	}
}

// take makes conversation to its own copy of an image the task from shows, unless it has it. The caller has made sure
// that to was given that address by from, or may see it there.
func (m *Manager) take(ctx context.Context, to string, from protocol.MessageFrom, id string) error {
	return m.takeBy(ctx, to, from, id, m.fetch)
}

type fetcher func(ctx context.Context, category string, from protocol.MessageFrom, id string) (name string, data []byte, err error)

func (m *Manager) takeBy(ctx context.Context, to string, from protocol.MessageFrom, id string, fetch fetcher) error {
	if !validSegment(id) || from.TaskID == to {
		return ErrImageGone
	}
	own := copyID(to, id)
	if _, err := m.opt.Store.Attachment(ctx, own); !errors.Is(err, store.ErrNotFound) {
		return err
	}
	k, _ := m.kinship(to)
	name, data, err := fetch(ctx, m.categoryOf(k), from, id)
	if err != nil {
		return err
	}
	m.takeMu.Lock()
	defer m.takeMu.Unlock()
	if _, err := m.opt.Store.Attachment(ctx, own); !errors.Is(err, store.ErrNotFound) {
		return err
	}
	_, err = m.saveAttachmentAs(ctx, own, to, Creator{}, name, "", bytes.NewReader(data))
	return err
}

// fetch reads an image of the task from, for work of a category.
func (m *Manager) fetch(ctx context.Context, category string, from protocol.MessageFrom, id string) (name string, data []byte, err error) {
	if from.DeviceID != "" && from.DeviceID != m.self() {
		name, data, err = m.farImage(ctx, category, from, id)
	} else {
		name, data, err = m.nearImage(ctx, from.TaskID, id)
	}
	if err == nil && (int64(len(data)) > MaxImageBytes || !isImage(name, data)) {
		err = ErrImageGone
	}
	return name, data, err
}

func (m *Manager) nearImage(ctx context.Context, taskID, id string) (string, []byte, error) {
	ref, rc, err := m.OpenAttachment(ctx, taskID, id)
	if errors.Is(err, ErrAttachmentNotFound) || err == nil && ref.Kind != protocol.AttachmentImage {
		if rc != nil {
			_ = rc.Close()
		}
		return "", nil, ErrImageGone
	}
	if err != nil {
		return "", nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, MaxImageBytes+1))
	return ref.Name, data, err
}

func (m *Manager) farImage(ctx context.Context, category string, from protocol.MessageFrom, id string) (string, []byte, error) {
	if in := m.devicesOf(category); m.opt.Peers == nil || len(in) > 0 && !slices.Contains(in, from.DeviceID) {
		return "", nil, ErrImageGone
	}
	where := "图在「" + m.deviceName(from.DeviceID) + "」上，"
	list := m.opt.Peers.List()
	i := slices.IndexFunc(list, func(d protocol.Device) bool { return d.Info.DeviceID == from.DeviceID })
	if i < 0 || !list[i].Online {
		return "", nil, &UserError{where + "现在连不上那台设备"}
	}
	name, data, err := m.opt.Peers.Image(ctx, from.DeviceID, from.TaskID, id)
	if err != nil && !errors.Is(err, ErrImageGone) {
		log.Printf("image %s on %s: %v", id, from.DeviceID, err)
		err = &UserError{where + "那台设备没有回应，稍后再看"}
	}
	return name, data, err
}

// OpenShown opens an image the conversation of taskID shows: one of its own, or one another task gave it or showed where
// the agent may look. Anything else does not exist for it.
func (m *Manager) OpenShown(ctx context.Context, taskID, id string) (protocol.AttachmentRef, io.ReadCloser, error) {
	ref, rc, err := m.OpenAttachment(ctx, taskID, id)
	k, ok := m.kinship(taskID)
	if !errors.Is(err, ErrAttachmentNotFound) || !ok || !k.owner || !validSegment(id) {
		return ref, rc, err
	}
	if ref, rc, err := m.OpenAttachment(ctx, taskID, copyID(taskID, id)); !errors.Is(err, ErrAttachmentNotFound) {
		return ref, rc, err
	}
	sources, serr := m.shownBy(ctx, taskID, k, id)
	if serr != nil {
		return ref, nil, serr
	}
	tctx, cancel := context.WithTimeout(ctx, bringWait)
	defer cancel()
	for _, from := range sources {
		terr := m.take(tctx, taskID, from, id)
		if terr == nil {
			return m.OpenAttachment(ctx, taskID, copyID(taskID, id))
		}
		// Of several that may have shown it, one that cannot be asked now says more than one that has not got it.
		if errors.Is(err, ErrAttachmentNotFound) || errors.Is(err, ErrImageGone) {
			err = terr
		}
	}
	return ref, nil, err
}

// shownBy are the tasks conversation taskID may have an image from: where it is, when it is here, and else whoever told
// the conversation of it from another device.
func (m *Manager) shownBy(ctx context.Context, taskID string, k kin, id string) ([]protocol.MessageFrom, error) {
	address := protocol.AttachmentURLPrefix + id
	rec, err := m.opt.Store.Attachment(ctx, id)
	if err == nil {
		o, ok := m.kinship(rec.TaskID)
		if rec.TaskID == taskID || !ok || !m.sees(k, o) {
			return nil, nil
		}
		// What its user sent it, or it only looked at itself, it has shown to nobody.
		said, err := m.opt.Store.Mentions(ctx, rec.TaskID, address)
		if err != nil || len(said) == 0 {
			return nil, err
		}
		return []protocol.MessageFrom{{TaskID: rec.TaskID}}, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	said, err := m.opt.Store.Mentions(ctx, taskID, address)
	if err != nil {
		return nil, err
	}
	var out []protocol.MessageFrom
	for _, ev := range said {
		for _, f := range ev.From {
			if !bossWord(f.Kind) && !slices.ContainsFunc(out, func(o protocol.MessageFrom) bool { return o.TaskID == f.TaskID }) {
				out = append(out, f)
			}
		}
	}
	return out, nil
}

// isImage is whether data is one of the kinds of image an agent may show.
func isImage(name string, data []byte) bool {
	_, ok := rasterExts[cleanMIME(http.DetectContentType(data))]
	return ok || isSVG(name, data)
}

// clippedShowing is clipped, but names the images that were in what it leaves out: whoever reads it cannot get at them
// otherwise.
func clippedShowing(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	images := shownImage.FindAllString(s, maxBrought)
	left := func(short string) string {
		out := ""
		for _, img := range images {
			if !strings.Contains(short, img) {
				out += "\n" + img
			}
		}
		return out
	}
	const cut, head = "……（太长，后面省略）", "\n\n省略的部分里还有这些图："
	short := func(n int) string { return string([]rune(s)[:max(0, n)]) }
	room := utf8.RuneCountInString(cut + head + left(""))
	if left(short(n)) == "" || room > n {
		return clipped(s, n)
	}
	out := short(n - room)
	return out + cut + head + left(out)
}

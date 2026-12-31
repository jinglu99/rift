package tasks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"rift/internal/agenttools"
	"rift/internal/policy"
	"rift/internal/protocol"
)

// ViewImage reads an image for the agent of the token's task: one its conversation shows, by the same rule as for the
// user who looks at that (decision 0225).
func (m *Manager) ViewImage(ctx context.Context, token, address string) (protocol.AttachmentRef, []byte, error) {
	var none protocol.AttachmentRef
	t := m.taskByToken(token)
	if token == "" || t == nil {
		return none, nil, ErrAgentToken
	}
	if err := t.lock(); err != nil {
		return none, nil, ErrAgentToken
	}
	id, may := t.t.ID, t.sess != nil && slices.Contains(strings.Split(m.hubToolsOf(t), ","), agenttools.ViewImageName)
	t.mu.Unlock()
	if !may {
		return none, nil, ErrAgentToken
	}
	return m.ownImage(ctx, id, imageID(address))
}

// imageID is what an agent names an image by without what is around it: it may write the address or the whole of it.
func imageID(address string) string {
	if ids := imagesIn(address); len(ids) == 1 {
		return ids[0]
	}
	return strings.TrimSpace(address)
}

// ownImage opens an image conversation conv shows and returns it as an attachment of its own.
func (m *Manager) ownImage(ctx context.Context, conv, id string) (protocol.AttachmentRef, []byte, error) {
	ref, rc, err := m.OpenShown(ctx, conv, id)
	if errors.Is(err, ErrAttachmentNotFound) || errors.Is(err, ErrImageGone) {
		return ref, nil, &UserError{"这张图不在了，或者不是你能看的。能看的只有这个对话里的图，和你看得到的任务交回的图"}
	}
	if err != nil {
		return ref, nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, MaxFileBytes+1))
	if err != nil {
		return ref, nil, fmt.Errorf("read image: %w", err)
	}
	if ref.Kind != protocol.AttachmentImage || int64(len(data)) > MaxImageBytes || !isImage(ref.Name, data) {
		return ref, nil, &UserError{"「" + ref.Name + "」不是 PNG、JPEG、GIF、WebP 或 SVG 图片"}
	}
	return ref, data, nil
}

// viewed is the image a call of the tool for that looked at, so that its result does not keep it a second time.
func (m *Manager) viewed(ctx context.Context, conv string, ev protocol.Event) string {
	if ev.Tool != policy.ViewImage {
		return ""
	}
	address, _ := ev.Input["image"].(string)
	id := imageID(address)
	if rec, err := m.opt.Store.Attachment(ctx, id); err == nil && rec.TaskID == conv {
		return id
	}
	return copyID(conv, id)
}

// gather makes ready the images that go along with what conversation conv gives away or writes to another task: those the
// user sent with the words it is about, and those text has addresses of; and the full text of the conversations the user
// quotes in those words. It returns text with conv's own addresses, all of them by their ids, and what to tell the agent
// of the others.
func (m *Manager) gather(ctx context.Context, conv string, sent []protocol.AttachmentRef, quotes []protocol.Quote, text string) (string, []string, string) {
	var ids, why []string
	own := map[string]string{}
	add := func(id, name string) {
		ref, _, err := m.ownImage(ctx, conv, id)
		switch {
		case err != nil:
			why = append(why, orElse(name, protocol.AttachmentURLPrefix+id)+"："+err.Error())
			return
		case slices.Contains(ids, ref.ID):
		case len(ids) == MaxMessageAttachments:
			why = append(why, fmt.Sprintf("%s：一次最多带 %d 张", ref.Name, MaxMessageAttachments))
		default:
			ids = append(ids, ref.ID)
		}
		own[id] = ref.ID
	}
	// First: what is quoted says that it is there.
	for _, q := range quotes {
		i := slices.IndexFunc(sent, func(a protocol.AttachmentRef) bool { return a.ID == q.File })
		if q.File == "" || i < 0 {
			continue
		}
		if _, _, err := m.nearTranscript(ctx, conv, q.File); err != nil {
			why = append(why, sent[i].Name+"：读不到了")
			continue
		}
		ids = append(ids, q.File)
	}
	for _, a := range sent {
		if a.Kind == protocol.AttachmentImage {
			add(a.ID, a.Name)
		}
	}
	in := imagesIn(text)
	for _, id := range in[:min(len(in), maxBrought)] {
		add(id, "")
	}
	text = readdressed(text, own)
	if len(why) == 0 {
		return text, ids, ""
	}
	return text, ids, "\n有图或原文没有带过去：\n- " + strings.Join(why, "\n- ")
}

// readdressed is text with the addresses of images it has under other ids.
func readdressed(text string, ids map[string]string) string {
	return attachmentURL.ReplaceAllStringFunc(text, func(address string) string {
		if id := ids[strings.TrimPrefix(address, protocol.AttachmentURLPrefix)]; id != "" {
			return protocol.AttachmentURLPrefix + id
		}
		return address
	})
}

const picturesHead = "\n\n## 附的图"

// alongside is what goes under text for the images that came with it and are not in it: which is which, and for the user
// to see.
func alongside(text string, refs []protocol.AttachmentRef) string {
	out := ""
	for _, r := range refs {
		// Files are named to the agent with where they are.
		if r.Kind != protocol.AttachmentImage {
			continue
		}
		if address := protocol.AttachmentURLPrefix + r.ID; !strings.Contains(text, address) {
			out += "\n\n![" + strings.NewReplacer("[", "（", "]", "）").Replace(r.Name) + "](" + address + ")"
		}
	}
	if out == "" {
		return ""
	}
	return picturesHead + out
}

// receive gives task to, which is here, the images from sends it along with text; what goes under it for them is not in
// it yet.
func (m *Manager) receive(ctx context.Context, to string, from protocol.MessageFrom, text string, images []string) (string, []protocol.AttachmentRef) {
	text, _ = m.bring(ctx, to, from, text)
	ctx, cancel := context.WithTimeout(ctx, bringWait)
	defer cancel()
	var refs []protocol.AttachmentRef
	for _, id := range images[:min(len(images), MaxMessageAttachments)] {
		if err := m.takeBy(ctx, to, from, id, m.fetchAlong); err != nil {
			continue
		}
		if rec, err := m.opt.Store.Attachment(ctx, copyID(to, id)); err == nil {
			refs = append(refs, rec.AttachmentRef)
		}
	}
	return text, refs
}

// stage puts the images from sends along with work into the staging folder, for a task that is still to be made. It
// returns text with their new addresses, what goes under it, and their ids.
func (m *Manager) stage(ctx context.Context, category string, from protocol.MessageFrom, text string, images []string) (string, string, []string) {
	ctx, cancel := context.WithTimeout(ctx, bringWait)
	defer cancel()
	var ids []string
	var refs []protocol.AttachmentRef
	news := map[string]string{}
	for _, id := range images[:min(len(images), MaxMessageAttachments)] {
		name, data, err := m.fetchAlong(ctx, category, from, id)
		if err != nil {
			continue
		}
		ref, err := m.saveAttachment(ctx, "", Creator{}, name, "", bytes.NewReader(data))
		if err != nil {
			continue
		}
		news[id], ids, refs = ref.ID, append(ids, ref.ID), append(refs, ref)
	}
	text = readdressed(text, news)
	return text, alongside(text, refs), ids
}

// leftBehind tells the agent that a device did not take all of the images sent along: one with a Rift from before knows
// nothing of them.
func leftBehind(d protocol.Device, sent, taken int) string {
	if taken >= sent {
		return ""
	}
	return fmt.Sprintf("\n有 %d 张图没有带到「%s」：那台设备的 Rift 版本太旧，或者取图时断开了。引用的对话原文也算在内。接手的任务看不到，用文字写清楚，或者告诉用户", sent-taken, d.Info.Name)
}

// taken is how many of images task to, which is here, now has.
func (m *Manager) taken(ctx context.Context, to string, images []string) int {
	n := 0
	for _, id := range images {
		if _, err := m.opt.Store.Attachment(ctx, copyID(to, id)); err == nil {
			n++
		}
	}
	return n
}

// withAddresses tells a boss, and only its agent, how to name the images the user sent with text.
func withAddresses(text string, refs []protocol.AttachmentRef) string {
	var list []string
	for _, r := range refs {
		if r.Kind == protocol.AttachmentImage {
			list = append(list, r.Name+"："+protocol.AttachmentURLPrefix+r.ID)
		}
	}
	if len(list) == 0 {
		return text
	}
	return text + "\n\n【来自 Rift】这条消息附的图：\n" + strings.Join(list, "\n") +
		"\n这一轮派活或带话时，它们会自动交给接手的任务。以后再要交给谁，把地址写进 text。"
}

// transcriptName is how the file with the full text of a quoted conversation is called; shared/wholechat.ts writes them.
const transcriptName = "整个对话-"

// isTranscript is whether data is such a file. Nothing else that is no image goes from one task to another.
func isTranscript(name string, data []byte) bool {
	return strings.HasPrefix(name, transcriptName) && strings.HasSuffix(name, ".md") && int64(len(data)) <= MaxImageBytes && utf8.Valid(data)
}

// nearTranscript reads such a file of the conversation conv.
func (m *Manager) nearTranscript(ctx context.Context, conv, id string) (string, []byte, error) {
	ref, rc, err := m.OpenAttachment(ctx, conv, id)
	if err != nil {
		return "", nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, MaxImageBytes+1))
	if err == nil && !isTranscript(ref.Name, data) {
		err = ErrAttachmentNotFound
	}
	return ref.Name, data, err
}

// fetchAlong is fetch for what riftd itself says goes along with work (AgentHubRequest.Images), never for an address an
// agent wrote: that may be the full text of a conversation as well.
func (m *Manager) fetchAlong(ctx context.Context, category string, from protocol.MessageFrom, id string) (string, []byte, error) {
	if from.DeviceID == "" || from.DeviceID == m.self() {
		if name, data, err := m.nearTranscript(ctx, from.TaskID, id); err == nil {
			return name, data, nil
		}
		return m.fetch(ctx, category, from, id)
	}
	name, data, err := m.farImage(ctx, category, from, id)
	if err == nil && !isTranscript(name, data) && (int64(len(data)) > MaxImageBytes || !isImage(name, data)) {
		err = ErrImageGone
	}
	return name, data, err
}

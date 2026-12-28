package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRfake")

var imageAddress = regexp.MustCompile(`rift-attachment://([A-Za-z0-9_]+)`)

// image reads an image a conversation here shows, the way every app does; imageOn one of a conversation on device.
func (r *riftd) image(task, id string) (int, []byte) { return r.imageAt("/v1/tasks/", task, id) }

func (r *riftd) imageOn(device, task, id string) (int, []byte) {
	return r.imageAt("/v1/devices/"+device+"/v1/tasks/", task, id)
}

func (r *riftd) imageAt(path, task, id string) (int, []byte) {
	r.t.Helper()
	resp, err := r.client.Get("http://riftd" + path + task + "/attachments/" + id)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	return resp.StatusCode, body
}

func (r *riftd) picture(dir, name string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), pngBytes, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// passedOn waits until the boss has said something with an image in it, and returns the image's id.
func (r *riftd) passedOn(boss string) string {
	r.t.Helper()
	id := ""
	eventually(r.t, "the boss passes the image on", func() bool {
		if m := imageAddress.FindStringSubmatch(lastOf(r.events(boss), protocol.EventAssistantText).Text); m != nil {
			id = m[1]
		}
		return id != ""
	})
	return id
}

// The boss repeats the result of its work word for word, image and all: the user sees the image right there, also once
// the task it came from is gone.
func TestBossPassesAnImageOn(t *testing.T) {
	r := newRiftd(t)
	r.picture(r.addProject(), "plan.png")
	var projects []protocol.Project
	r.do("GET", "/v1/projects", nil, &projects)
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{projects[0].Path}}, nil); code != 200 {
		t.Fatalf("put it into work: %d", code)
	}
	var boss protocol.Task
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss: %d", code)
	}
	r.say(boss.ID, `[[rift start_task {"text":"[[send_image plan.png]]","project":"proj"}]]`)
	id := r.passedOn(boss.ID)
	if code, body := r.image(boss.ID, id); code != 200 || !bytes.Equal(body, pngBytes) {
		t.Fatalf("the image in the boss's conversation = %d %q", code, body)
	}

	var all []protocol.Task
	r.do("GET", "/v1/tasks", nil, &all)
	i := slices.IndexFunc(all, func(x protocol.Task) bool { return x.ParentTaskID == boss.ID })
	if i < 0 {
		t.Fatal("no task")
	}
	theirs := imageAddress.FindStringSubmatch(lastOf(r.events(all[i].ID), protocol.EventAssistantText).Text)[1]
	if code, _ := r.image(boss.ID, theirs); code != 200 {
		t.Errorf("by the address the task gave it = %d", code)
	}
	// Another device asks for what the task has itself, and is not sent on.
	if code, _ := r.image(boss.ID, theirs+"?own=1"); code != 404 {
		t.Errorf("asked for by a device = %d", code)
	}
	if code := r.do("DELETE", "/v1/tasks/"+all[i].ID, nil, nil); code/100 != 2 {
		t.Fatalf("delete it: %d", code)
	}
	if code, _ := r.image(boss.ID, id); code != 200 {
		t.Errorf("with the task gone = %d", code)
	}
}

// The same with the work done on another device, which is off when the user looks.
func TestBossPassesOnAnImageOfAnotherDevice(t *testing.T) {
	a := newEnvAccount(t)
	a.project(a.desk)
	a.box.picture(a.project(a.box).proj, "plan.png")
	repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != 200 {
		t.Fatalf("sort the project = %d", code)
	}
	eventually(t, "box knows whose project it is", func() bool {
		var cs []protocol.Category
		a.box.do("GET", "/v1/categories", nil, &cs)
		return slices.ContainsFunc(cs, func(c protocol.Category) bool { return c.ID == "work" && len(c.Matched) == 1 })
	})
	var boss protocol.Task
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	a.desk.say(boss.ID, `[[rift start_task {"text":"[[send_image plan.png]]","project":"proj","device":"box"}]]`)
	id := a.desk.passedOn(boss.ID)
	a.box.kill()
	if code, body := a.desk.image(boss.ID, id); code != 200 || !bytes.Equal(body, pngBytes) {
		t.Fatalf("the image in the boss's conversation = %d %q", code, body)
	}
	// Whoever looks from a third device gets it from the boss's.
	if code, body := a.rack.imageOn(a.id[a.desk], boss.ID, id); code != 200 || !bytes.Equal(body, pngBytes) {
		t.Fatalf("from rack = %d %q", code, body)
	}
}

// tells has the user write to a conversation with an image.
func (r *riftd) tells(task, text string) {
	r.t.Helper()
	req, err := http.NewRequest("POST", "http://riftd/v1/tasks/"+task+"/attachments", bytes.NewReader(integrationPNG))
	if err != nil {
		r.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set("X-Filename", "bug.png")
	resp, err := r.client.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	var ref protocol.AttachmentRef
	if err := json.NewDecoder(resp.Body).Decode(&ref); err != nil || resp.StatusCode != 200 {
		r.t.Fatalf("upload: %d %v", resp.StatusCode, err)
	}
	if code := r.do("POST", "/v1/tasks/"+task+"/messages", protocol.SendMessageRequest{Text: text, ClientMsgID: fmt.Sprint(time.Now().UnixNano()), AttachmentIDs: []string{ref.ID}}, nil); code/100 != 2 {
		r.t.Fatalf("say: %d", code)
	}
}

// says waits until the agent of a task has said all of these in one of its replies.
func (r *riftd) says(task, what string, words ...string) {
	r.t.Helper()
	eventually(r.t, what, func() bool {
		return slices.ContainsFunc(r.events(task), func(e protocol.Event) bool {
			return e.Type == protocol.EventAssistantText && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(e.Text, w) })
		})
	})
}

// The boss looks at what its work brought, and what the user shows it reaches whoever does the work, here and on another
// device: the agents themselves get to see the images.
func TestBossSeesImagesAndHandsThemOver(t *testing.T) {
	a := newEnvAccount(t)
	a.desk.picture(a.project(a.desk).proj, "plan.png")
	a.box.picture(a.project(a.box).proj, "plan.png")
	repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != 200 {
		t.Fatalf("sort the project = %d", code)
	}
	eventually(t, "box knows whose project it is", func() bool {
		var cs []protocol.Category
		a.box.do("GET", "/v1/categories", nil, &cs)
		return slices.ContainsFunc(cs, func(c protocol.Category) bool { return c.ID == "work" && len(c.Matched) == 1 })
	})
	var boss protocol.Task
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	for on, r := range map[string]*riftd{"desk": a.desk, "box": a.box} {
		drawn := fmt.Sprintf("[image:image/png:%dB]", len(pngBytes))
		sent := fmt.Sprintf("[image:image/png:%dB]", len(integrationPNG))
		a.desk.say(boss.ID, `[[rift start_task {"text":"[[send_image plan.png]]","project":"proj","device":"`+on+`"}]]`)
		url := "rift-attachment://" + a.desk.passedOn(boss.ID)
		a.desk.wait(boss.ID, protocol.TaskIdle)
		a.desk.say(boss.ID, `[[rift view_image {"image":"`+url+`"}]]`)
		a.desk.says(boss.ID, "the boss sees the image from "+on, drawn)
		a.desk.wait(boss.ID, protocol.TaskIdle)

		a.desk.tells(boss.ID, `[[rift start_task {"text":"fix-on-`+on+`","project":"proj","device":"`+on+`"}]]`)
		var job protocol.Task
		eventually(t, "the work starts on "+on, func() bool {
			var all []protocol.Task
			r.do("GET", "/v1/tasks", nil, &all)
			i := slices.IndexFunc(all, func(x protocol.Task) bool { return strings.HasPrefix(x.Title, "fix-on-"+on) })
			if i >= 0 {
				job = all[i]
			}
			return i >= 0
		})
		r.says(job.ID, "whoever does it sees the user's image on "+on, "fix-on-"+on, sent)
		a.desk.wait(boss.ID, protocol.TaskIdle)
		a.desk.tells(boss.ID, `[[rift message_task {"task_id":"`+job.ID+`","text":"look-again"}]]`)
		r.says(job.ID, "and the one that comes later on "+on, "look-again", sent)
		a.desk.wait(boss.ID, protocol.TaskIdle)
	}
}

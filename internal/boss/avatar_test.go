package boss

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func drawn(t *testing.T, w, h int, as string) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			m.Set(x, y, color.RGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	return encoded(t, m, as)
}

func encoded(t *testing.T, m image.Image, as string) []byte {
	t.Helper()
	var b bytes.Buffer
	var err error
	switch as {
	case "png":
		err = png.Encode(&b, m)
	case "gif":
		err = gif.Encode(&b, m, nil)
	default:
		err = jpeg.Encode(&b, m, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func look(a protocol.Avatar) protocol.CategoryChange { return protocol.CategoryChange{Avatar: &a} }

func TestAvatarIsTheSameOnAllDevices(t *testing.T) {
	d := devices(t, 2)
	set(t, d[0], "work", look(protocol.Avatar{Text: " 👩‍🚀 ", Color: "blue"}))
	talk(t, d[0], d[1])
	if a := work(t, d[1]).Avatar; a.Text != "👩‍🚀" || a.Color != "blue" {
		t.Fatalf("it looks like %+v", a)
	}
	set(t, d[1], "work", look(protocol.Avatar{Image: drawn(t, 160, 160, "png")}))
	talk(t, d[0], d[1])
	a, b := work(t, d[0]).Avatar, work(t, d[1]).Avatar
	if len(a.Image) == 0 || !bytes.Equal(a.Image, b.Image) || a.Text != "" {
		t.Fatalf("%d and %d bytes", len(a.Image), len(b.Image))
	}
	if f, ok := pictureSize(a.Image); f != "jpeg" || !ok {
		t.Errorf("kept as %s", f)
	}
	// Both at once: they end up with one.
	set(t, d[0], "work", look(protocol.Avatar{Text: "甲"}))
	set(t, d[1], "work", look(protocol.Avatar{Text: "乙"}))
	talk(t, d[0], d[1])
	if x, y := work(t, d[0]).Avatar, work(t, d[1]).Avatar; x.Text != y.Text || x.Text == "" {
		t.Errorf("%+v and %+v", x, y)
	}
	// A device that knows of no avatars says nothing of one, which takes none away.
	old := d[1].said()
	for i := range old.Bosses {
		old.Bosses[i].Avatar = nil
		old.Bosses[i].N += 3
	}
	if _, err := d[0].Merge(old); err != nil {
		t.Fatal(err)
	}
	if work(t, d[0]).Avatar.Text == "" {
		t.Error("an older device took it away")
	}
}

func TestAvatarCanBeTakenBack(t *testing.T) {
	s := open(t)
	set(t, s, "work", look(protocol.Avatar{Text: "🐱"}))
	if c, err := s.Undo("work"); err != nil || c.Avatar.Text != "" {
		t.Errorf("%+v %v", c.Avatar, err)
	}
}

func TestAvatarRefusesWhatIsNone(t *testing.T) {
	s := open(t)
	noise := image.NewRGBA(image.Rect(0, 0, 512, 512))
	for i := range noise.Pix {
		noise.Pix[i] = uint8(rand.IntN(256))
	}
	for name, a := range map[string]protocol.Avatar{
		"a sentence":    {Text: "今天天气很好我们去公园玩吧好"},
		"two lines":     {Text: "a\nb"},
		"no such color": {Text: "北", Color: "url(x)"},
		"no picture":    {Image: []byte("<svg onload=x>")},
		"a GIF":         {Image: drawn(t, 160, 160, "gif")},
		"not square":    {Image: drawn(t, 160, 100, "jpeg")},
		"too many dots": {Image: drawn(t, 2000, 2000, "jpeg")},
		"too few dots":  {Image: drawn(t, 8, 8, "png")},
		"cut off":       {Image: drawn(t, 160, 160, "jpeg")[:400]},
		"too heavy":     {Image: encoded(t, noise, "png")},
	} {
		if _, err := s.Update("work", look(a)); !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Nor from another device, which would have it kept as it is.
	for name, a := range map[string]protocol.Avatar{"a PNG": {Image: drawn(t, 160, 160, "png")}, "a long text": {Text: strings.Repeat("长", 40)}} {
		in := protocol.BossRule{ID: "work", Ways: steady("小北"), Avatar: &protocol.AvatarRule{N: 9, Look: a}}
		if _, err := s.Merge(protocol.CategorySync{Bosses: []protocol.BossRule{in}}); err != nil {
			t.Fatal(err)
		}
		if got := work(t, s).Avatar; got.Text != "" || len(got.Image) > 0 {
			t.Errorf("took %s", name)
		}
	}
}

func TestWhatABossIsInChargeOf(t *testing.T) {
	d := devices(t, 2)
	p := func(s string) *string { return &s }
	c, err := d[0].Make(protocol.CategoryChange{Ways: &protocol.WaysChange{Name: p("小满")}})
	if err != nil || c.Name != "小满" || c.Ways.Name != "小满" {
		t.Fatalf("%+v %v", c, err)
	}
	// The other device hears of it, with its name.
	talk(t, d[0], d[1])
	if x, ok := d[1].Get(c.ID); !ok || x.Ways.Name != "小满" {
		t.Fatalf("%+v %v", x, ok)
	}
	// Nothing was said, so it stays nothing under another name.
	if c = set(t, d[0], c.ID, protocol.CategoryChange{Ways: &protocol.WaysChange{Name: p("大满")}}); c.Name != "大满" {
		t.Errorf("in charge of %q", c.Name)
	}
	// Two may do the same, and it can be taken away again.
	if c = set(t, d[0], c.ID, protocol.CategoryChange{Name: p("工作")}); c.Name != "工作" {
		t.Errorf("in charge of %q", c.Name)
	}
	if c = set(t, d[0], c.ID, protocol.CategoryChange{Name: p(" ")}); c.Name != "大满" {
		t.Errorf("in charge of %q", c.Name)
	}
	if _, err := d[0].Make(protocol.CategoryChange{Ways: &protocol.WaysChange{Name: p("小北")}}); !refused(err) {
		t.Errorf("a second one of that name: %v", err)
	}
	if _, err := d[0].Make(protocol.CategoryChange{}); !refused(err) {
		t.Errorf("without a name: %v", err)
	}
	// As older clients ask for one.
	if c, err := d[0].Make(protocol.CategoryChange{Name: p("家里"), Ways: &protocol.WaysChange{Name: p("老周")}}); err != nil || c.Name != "家里" || c.Ways.Name != "老周" {
		t.Errorf("%+v %v", c, err)
	}
}

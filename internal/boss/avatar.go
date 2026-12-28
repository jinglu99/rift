package boss

import (
	"bytes"
	"cmp"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // Pictures come as either.
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"rift/internal/protocol"
)

const (
	// maxAvatarText is enough for one emoji put together from several.
	maxAvatarText = 12
	// maxPicture bounds the picture as it is kept: it goes along whenever devices compare.
	maxPicture  = 48 << 10
	minSide     = 32
	maxSide     = 512
	pictureGood = 85
)

var avatarColors = []string{"", "ink", "gray", "green", "blue", "orange", "yellow", "purple", "teal"}

var errPicture = &ValidationError{"这张图片用不了，请换一张 PNG 或 JPEG"}

func avatarText(a protocol.Avatar) (protocol.Avatar, error) {
	a.Text = strings.TrimSpace(a.Text)
	if !utf8.ValidString(a.Text) || utf8.RuneCountInString(a.Text) > maxAvatarText || strings.ContainsFunc(a.Text, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return a, &ValidationError{"头像只能是一两个字或一个表情"}
	}
	if !slices.Contains(avatarColors, a.Color) {
		return a, &ValidationError{"没有这个底色"}
	}
	return a, nil
}

// pictureSize is whether b is a picture an avatar can be, before all of it is unpacked.
func pictureSize(b []byte) (format string, ok bool) {
	c, format, err := image.DecodeConfig(bytes.NewReader(b))
	return format, err == nil && (format == "jpeg" || format == "png") && c.Width == c.Height && c.Width >= minSide && c.Width <= maxSide
}

// picture writes what the user picked anew, so that nothing but the picture itself is kept and sent around.
func picture(b []byte) ([]byte, error) {
	if _, ok := pictureSize(b); !ok {
		return nil, errPicture
	}
	in, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, errPicture
	}
	flat := image.NewRGBA(in.Bounds())
	draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), in, in.Bounds().Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, flat, &jpeg.Options{Quality: pictureGood}); err != nil {
		return nil, fmt.Errorf("encode the picture: %w", err)
	}
	if out.Len() > maxPicture {
		return nil, &ValidationError{"图片太大，请换一张小一点的"}
	}
	return out.Bytes(), nil
}

func pickAvatar(a protocol.Avatar) (protocol.Avatar, error) {
	a, err := avatarText(a)
	if err != nil || len(a.Image) == 0 {
		return a, err
	}
	a.Image, err = picture(a.Image)
	return a, err
}

// soundAvatar is whether a device could have written this. What it wrote is kept as it is: written once more it would
// be different again on each device.
func soundAvatar(a *protocol.AvatarRule) bool {
	if a == nil {
		return true
	}
	clean, err := avatarText(a.Look)
	if err != nil || clean.Text != a.Look.Text || a.N < 1 || a.N > maxN {
		return false
	}
	format, ok := pictureSize(a.Look.Image)
	return len(a.Look.Image) == 0 || ok && format == "jpeg" && len(a.Look.Image) <= maxPicture
}

func (k *kept) avatarRule() *protocol.AvatarRule {
	if k.AvatarN == 0 {
		return nil
	}
	return &protocol.AvatarRule{N: k.AvatarN, Look: k.Avatar}
}

// setAvatar says whether there is something to tell the other devices.
func (k *kept) setAvatar(a protocol.Avatar) bool {
	if written(k.Avatar) == written(a) {
		return false
	}
	k.Avatar, k.AvatarN = a, k.AvatarN+1
	return true
}

// meetAvatar takes the later of two, else any order that is the same everywhere.
func (k *kept) meetAvatar(r *protocol.AvatarRule) {
	if r != nil && cmp.Or(cmp.Compare(k.AvatarN, r.N), cmp.Compare(written(k.Avatar), written(r.Look))) < 0 {
		k.Avatar, k.AvatarN = r.Look, r.N
	}
}

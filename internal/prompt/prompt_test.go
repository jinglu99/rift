package prompt

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestPrompter(t *testing.T) {
	var echo []bool
	var out bytes.Buffer
	p := &Prompter{In: bufio.NewReader(strings.NewReader(" jinglu \n pass word \npass word2\n")), Out: &out,
		Echo: func(on bool) error { echo = append(echo, on); return nil }}
	if s, err := p.Ask("登录名："); err != nil || s != "jinglu" {
		t.Fatalf("ask = %q %v", s, err)
	}
	if s, err := p.Secret("密码："); err != nil || s != " pass word " {
		t.Fatalf("secret = %q %v", s, err)
	}
	if len(echo) != 2 || echo[0] || !echo[1] {
		t.Fatalf("echo = %v", echo)
	}
	if !strings.Contains(out.String(), "登录名：") || strings.Contains(out.String(), "pass word") {
		t.Fatalf("out = %q", out.String())
	}
	if _, err := p.Secret("x"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Ask("x"); err == nil {
		t.Fatal("read past end of input")
	}
}

func TestNewPassword(t *testing.T) {
	p := &Prompter{In: bufio.NewReader(strings.NewReader("abcdefgh\nabcdefgh\nabcdefgh\nabcdefgX\n")), Out: &bytes.Buffer{}}
	if s, err := p.NewPassword(); err != nil || s != "abcdefgh" {
		t.Fatalf("same twice = %q %v", s, err)
	}
	if _, err := p.NewPassword(); err == nil {
		t.Fatal("different answers accepted")
	}
}

func TestLastLineWithoutNewline(t *testing.T) {
	p := &Prompter{In: bufio.NewReader(strings.NewReader("abc")), Out: &bytes.Buffer{}}
	if s, err := p.Ask("x"); err != nil || s != "abc" {
		t.Fatalf("ask = %q %v", s, err)
	}
}

// When the terminal cannot be made to hide input, nothing is typed in the clear: the password is not read at all.
func TestSecretWhenEchoCannotBeSwitched(t *testing.T) {
	var calls []bool
	p := &Prompter{In: bufio.NewReader(strings.NewReader("hunter2\n")), Out: &bytes.Buffer{},
		Echo: func(on bool) error { calls = append(calls, on); return errors.New("stty: stdin isn't a terminal") }}
	answer, err := p.Secret("密码：")
	if err == nil || !strings.Contains(err.Error(), "hide input") || !strings.Contains(err.Error(), "stty") || answer != "" {
		t.Fatalf("secret = %q %v", answer, err)
	}
	// Echo was never turned off, so it is not switched again and no line is closed; the typed line is still
	// waiting in the input.
	if !slices.Equal(calls, []bool{false}) || p.Out.(*bytes.Buffer).String() != "密码：" {
		t.Fatalf("echo = %v, out = %q", calls, p.Out.(*bytes.Buffer).String())
	}
	if left, err := p.In.ReadString('\n'); err != nil || left != "hunter2\n" {
		t.Fatalf("input left = %q %v", left, err)
	}
	// The second answer missing is an error, not a password that happens to be empty.
	short := &Prompter{In: bufio.NewReader(strings.NewReader("abcdefgh\n")), Out: &bytes.Buffer{}}
	if pw, err := short.NewPassword(); err == nil || !strings.Contains(err.Error(), "read answer") || pw != "" {
		t.Fatalf("second answer not read: %q %v", pw, err)
	}
}

// When stdin is not a terminal (a pipe, a script), no stty is run and answers are read as they are.
func TestTerminalWithoutATerminal(t *testing.T) {
	old := os.Stdin
	f, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Stdin = old; f.Close() })
	if _, err := f.WriteString(" jinglu \n"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	os.Stdin = f
	p := Terminal()
	var out bytes.Buffer
	p.Out = &out
	if p.Echo != nil {
		t.Fatal("stdin is not a terminal, but echo would be switched with stty")
	}
	if s, err := p.Ask("登录名："); err != nil || s != "jinglu" || out.String() != "登录名：" {
		t.Fatalf("ask = %q %v, out = %q", s, err, out.String())
	}
}

package prompt

import (
	"bufio"
	"bytes"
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

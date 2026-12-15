// Package prompt reads answers from a terminal for the CLIs, hiding passwords as they are typed.
package prompt

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Prompter asks questions on Out and reads answers from In; Echo turns terminal echo off and back on.
type Prompter struct {
	In   *bufio.Reader
	Out  io.Writer
	Echo func(on bool) error
}

// Terminal prompts on stderr and reads stdin; echo is switched with stty only when stdin is a terminal.
func Terminal() *Prompter {
	p := &Prompter{In: bufio.NewReader(os.Stdin), Out: os.Stderr}
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		p.Echo = func(on bool) error {
			arg := "-echo"
			if on {
				arg = "echo"
			}
			cmd := exec.CommandContext(context.Background(), "stty", arg)
			cmd.Stdin = os.Stdin
			return cmd.Run()
		}
	}
	return p
}

func (p *Prompter) line() (string, error) {
	s, err := p.In.ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && s != "") {
		return "", fmt.Errorf("read answer: %w", err)
	}
	return strings.TrimRight(s, "\r\n"), nil
}

// Ask shows the question and returns the trimmed answer.
func (p *Prompter) Ask(q string) (string, error) {
	fmt.Fprint(p.Out, q)
	s, err := p.line()
	return strings.TrimSpace(s), err
}

// Secret is Ask without echo; the answer is not trimmed, spaces may belong to a password.
func (p *Prompter) Secret(q string) (string, error) {
	fmt.Fprint(p.Out, q)
	if p.Echo != nil {
		if err := p.Echo(false); err != nil {
			return "", fmt.Errorf("hide input: %w", err)
		}
		defer func() { _ = p.Echo(true); fmt.Fprintln(p.Out) }()
	}
	return p.line()
}

// NewPassword asks twice and fails if the two answers differ.
func (p *Prompter) NewPassword() (string, error) {
	a, err := p.Secret("设置密码（至少 8 位）：")
	if err != nil {
		return "", err
	}
	b, err := p.Secret("再输一次：")
	if err != nil {
		return "", err
	}
	if a != b {
		return "", errors.New("两次输入的密码不一样")
	}
	return a, nil
}

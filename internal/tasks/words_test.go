package tasks

import (
	"errors"
	"fmt"
	"testing"
)

func TestWhatTheUserReadsOfAnError(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{&UserError{"没有这个项目，或者它不归你管：x。现有：app（/Users/me/app）"}, "没有这个项目，或者它不归你管：x"},
		{&UserError{"没能交给 Agent：send to agent: broken pipe"}, "没能交给 Agent"},
		{&UserError{"「box」离线"}, "「box」离线"},
		{&UserError{"没有设备能做这件事，没有派出：\n- 这台设备：没有 docs\n- 「box」离线"}, "没有设备能做这件事，没有派出：这台设备：没有 docs；「box」离线"},
		{errors.Join(&UserError{"它的文件夹现在动不了"}, errors.New("rename /a /b: permission denied")), "它的文件夹现在动不了"},
		{fmt.Errorf("git worktree add: exit status 128"), "其他"},
		{errors.New("EOF"), "其他"},
		{ErrProjectGone, ErrProjectGone.Error()},
	} {
		if got := inWords(c.err, "其他"); got != c.want {
			t.Errorf("%q: %q, want %q", c.err, got, c.want)
		}
	}
}

func TestWhyATurnFailedInWords(t *testing.T) {
	for last, want := range map[string]string{
		"API Error: 529 {\"type\":\"error\"}": "模型服务没有正常回应",
		"Claude Code 未登录，请在终端运行 claude 登录后重试": "Claude Code 未登录，请在终端运行 claude 登录后重试",
		"exit status 1": "写在上面的出错提示里",
	} {
		x := &task{}
		x.t.LastError = last
		if got := x.failure(); got != want {
			t.Errorf("%q: %q", last, got)
		}
	}
}

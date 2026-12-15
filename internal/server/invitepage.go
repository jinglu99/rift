package server

import (
	"errors"
	"html/template"
	"log"
	"net/http"

	"rift/internal/protocol"
)

// invitePageTmpl is a single scriptless page: the invite link opened in a browser creates the account, then the user logs in from Rift.
var invitePageTmpl = template.Must(template.New("invite").Parse(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>加入 Rift</title>
<style>
body{font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif;background:#f6f6f4;color:#1f1f1d;margin:0;display:flex;justify-content:center;padding:48px 16px}
main{background:#fff;border:1px solid #e4e4e0;border-radius:12px;padding:28px;max-width:360px;width:100%}
h1{font-size:20px;margin:0 0 6px}p{color:#6b6b66;font-size:14px;line-height:1.6;margin:0 0 18px}
label{display:block;font-size:13px;margin:14px 0 6px}input{box-sizing:border-box;width:100%;padding:10px;border:1px solid #d6d6d1;border-radius:8px;font-size:15px}
button{margin-top:20px;width:100%;padding:11px;border:0;border-radius:8px;background:#1f1f1d;color:#fff;font-size:15px}
.err{color:#b3261e}
</style></head><body><main>
{{if .Done}}<h1>账号已创建</h1><p>{{.Name}}，你的登录名是 <b>{{.Login}}</b>。打开 Rift，填服务端地址 {{.Server}}、登录名和密码就能登录。</p>
{{else if .Invalid}}<h1>邀请链接不能用</h1><p>{{.Error}}</p>
{{else}}<h1>{{.Name}}，欢迎加入 Rift</h1><p>设置登录名和密码。以后在电脑和手机上都用它们登录。</p>
{{if .Error}}<p class="err">{{.Error}}</p>{{end}}
<form method="post"><label for="login">登录名（3–32 位字母、数字、下划线或连字符）</label>
<input id="login" name="login" value="{{.Login}}" autocomplete="username" required>
<label for="password">密码（至少 8 位）</label><input id="password" name="password" type="password" autocomplete="new-password" required>
<label for="password2">再输一次密码</label><input id="password2" name="password2" type="password" autocomplete="new-password" required>
<button type="submit">创建账号</button></form>{{end}}
</main></body></html>`))

type invitePageData struct {
	Name, Login, Server, Error string
	Done, Invalid              bool
}

func (s *Server) invitePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	code := r.PathValue("code")
	name, err := s.InviteName(r.Context(), code)
	d := invitePageData{Name: name, Server: s.publicURL}
	if err != nil {
		d.Invalid = true
		d.Error = userMessage(err)
		render(w, http.StatusNotFound, d)
		return
	}
	if r.Method != http.MethodPost {
		render(w, http.StatusOK, d)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	d.Login = r.PostFormValue("login")
	if r.PostFormValue("password") != r.PostFormValue("password2") {
		d.Error = "两次输入的密码不一样"
		render(w, http.StatusBadRequest, d)
		return
	}
	resp, err := s.AcceptInvite(r.Context(), code, protocol.AcceptInviteRequest{Login: d.Login, Password: r.PostFormValue("password")})
	if err != nil {
		d.Error = userMessage(err)
		render(w, http.StatusBadRequest, d)
		return
	}
	d.Done, d.Login = true, resp.Account.Login
	render(w, http.StatusOK, d)
}

func userMessage(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Msg
	}
	log.Printf("invite page: %v", err)
	return "服务端暂时无法完成，请稍后再试"
}

func render(w http.ResponseWriter, status int, d invitePageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := invitePageTmpl.Execute(w, d); err != nil {
		log.Printf("render invite page: %v", err)
	}
}

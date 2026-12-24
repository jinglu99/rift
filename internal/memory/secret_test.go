package memory

import (
	"strings"
	"testing"
)

// Every sample is made up, and written in pieces so scanners of this repository do not take it for a real one.
var secretSamples = map[string]string{
	"private key":        "-----BEGIN OPENSSH " + "PRIVATE KEY-----\nb3BlbnNzaC1rZXk\n",
	"sk key":             "用 sk-" + "proj-a1B2c3D4e5F6g7H8i9J0k1L2 调接口",
	"aws":                "AKIA" + "IOSFODNN7EXAMPLE",
	"github":             "ghp_" + "a1B2c3D4e5F6g7H8i9J0k1L2m3N4o5P6q7R8",
	"github fine":        "github_pat_" + "11ABCDEFG0a1B2c3D4e5F6_g7H8i9J0k1L2m3N4",
	"slack":              "xoxb-" + "123456789012-abcdefGHIJKL",
	"google":             "AIza" + "SyA1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q",
	"jwt":                "eyJhbGciOiJIUzI1NiJ9." + "eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N",
	"url":                "postgres://admin:" + "s3cr3tPass@db.internal/app",
	"assignment":         "password = " + "Tr0ub4dor-and-3",
	"quoted":             `api_key: "` + `9f8e7d6c5b4a39281706"`,
	"env line":           "export ACME_SECRET=" + "a8f5f167f44f4964e6c998dee827110c",
	"chinese":            "测试环境密码：" + "Qw3rty-2026",
	"chinese verb":       "登录口令是" + "Qw3rty2026x",
	"digits password":    "密码: " + "8675309123",
	"flag":               "mysql --password " + "Zx9cVb7nM2",
	"bearer":             `curl -H "Authorization: Bearer ` + `a1b2c3d4e5f6a7b8c9d0"`,
	"base64 with slash":  "client_secret=" + "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLE",
	"markdown label":     "**密码**：" + "Abc12345xyz",
	"markdown value":     "密码：**" + "Abc12345xyz**",
	"markdown list":      "- **Token**: `" + "abcd1234efgh5678`",
	"is and colon":       "密码是：" + "Abc12345xyz",
	"english is":         "the password is " + "Abc12345xyz",
	"short name":         "DB_PASS=" + "Abc12345xyz",
	"credential":         "credential: " + "Abc12345xyz",
	"table":              "| 用户 | 密码 |\n|---|---|\n| root | " + "Abc12345xyz |",
	"table row":          "| 密码 | " + "Abc12345xyz |",
	"url without user":   "redis://:" + "Abc12345xyz@host:6379",
	"url letters only":   "postgres://root:" + "supersecret@db/app",
	"brackets inside":    "password: " + "Abc(123)45xyz",
	"with a remark":      "密码（测试环境）：" + "Abc12345xyz",
	"chinese quotes":     "密码：“" + "Abc12345xyz”",
	"plural":             "passwords: " + "Abc12345xyz",
	"weak":               "密码：" + "admin-123",
	"eight digits":       "密码：" + "86753091",
	"known value":        "连接时填 blue-horse-battery 就行",
	"known value inside": "https://x.example/?k=blue-horse-battery&v=1",
}

var knownValues = map[string]string{"blue-horse-battery": "ACME_TOKEN", "short": "TINY"}

func TestSecrets(t *testing.T) {
	for name, text := range secretSamples {
		why := Secret(text, knownValues)
		if why == "" {
			t.Errorf("%s: not noticed", name)
		}
		if strings.Contains(why, "blue-horse") || strings.Contains(why, "Qw3rty") {
			t.Errorf("%s: the reason repeats the secret: %s", name, why)
		}
	}
	if why := Secret("填 blue-horse-battery", knownValues); !strings.Contains(why, "ACME_TOKEN") {
		t.Errorf("reason %q does not say which variable to use", why)
	}
}

func TestOrdinaryTextIsNoSecret(t *testing.T) {
	for _, text := range []string{
		"",
		"修复在提交 a8f5f167f44f4964e6c998dee827110c12345678 里",
		"任务编号 3f2504e0-4f89-11d3-9a0c-0305e82c3301",
		"安装包 sha256: e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		"token 放在环境变量 GITHUB_TOKEN，不要写进代码",
		"密码要用 PBKDF2，至少 600000 次",
		"密码：PBKDF2-HMAC-SHA256，加随机盐",
		"password: bcrypt-cost-12",
		"curl -H \"Authorization: Bearer $TOKEN2026X\"",
		"export API_KEY=${ACME_API_KEY_V2}",
		"token = process.env.GITHUB_TOKEN_2",
		"secret := os.Getenv(\"APP_SECRET_V2\")",
		"密码：见 1Password",
		"密码：在1Password的共享库里",
		"password: required",
		"max_tokens: 128000，token: 200000",
		"token: internal/token/token_v2.go",
		"postgres://user:password@localhost/app 是示例",
		"postgres://user:$PGPASS1@localhost/app",
		"redis://user:<密码1>@host",
		"密钥文件：~/.ssh/id_ed25519",
		"依赖 sk-learn-contrib-something-very-long 这个包",
		"负责人喜欢简短的回复，先说结论；令牌过期时间是 30 天，刷新令牌走 /v1/refresh 接口。",
		"access_key: <your-access-key-id-123>",
		"token: xxxxxxxx1234",
		"密钥：S3_ACCESS_KEY",
		"密码：DB1_PASSWORD，在环境变量里",
		"token: gpt-4o-mini",
		"secret: k8s-secret-name",
		"密码是用户自己设的，至少 8 位",
		"password is hashed with bcrypt",
		"| 变量 | 说明 |\n|---|---|\n| 密码 | 见 1Password |",
		"mongodb://user:password@localhost 是示例",
		"token: getToken(user1)",
		"凭证：1Password 里的条目",
		"密钥是 RSA-2048 位",
		"密钥：AES-256-GCM",
		"获取 token：http://localhost:8080/v1/token",
		"token：cl100k_base",
		"token := cfg.Auth.Token2",
		"密码是 20261224 那天改的",
		"postgres://postgres:postgres@localhost",
		"| 模型 | token 上限 |\n|---|---|\n| mini | 128k-input |",
		"| case | pass |\n|---|---|\n| login | 12ms-ok1 |",
		"凭证是 2026-12-24 换的",
	} {
		if why := Secret(text, knownValues); why != "" {
			t.Errorf("%q: %s", text, why)
		}
	}
}

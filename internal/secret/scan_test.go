package secret

import (
	"strings"
	"testing"
)

func TestScanContent(t *testing.T) {
	// 用重复字符构造假凭据，避免把实际密钥放入测试。
	payload := strings.Repeat("x", 24)
	for _, tc := range []struct {
		name, input, rule string
	}{
		{"PEM", "-----BEGIN " + "PRIVATE KEY-----", "pem"},
		{"RSA", "-----BEGIN RSA " + "PRIVATE KEY-----", "pem"},
		{"github personal", "ghp_" + payload, "github-token"},
		{"github oauth", "gho_" + payload, "github-token"},
		{"github fine grained", "github_pat_" + payload, "github-token"},
		{"generic", "sk-" + payload, "api-key"},
		{"anthropic", "sk-ant-" + payload, "api-key"},
		{"aws", "AKIA" + strings.Repeat("A", 16), "aws-access-key"},
		{"bearer", "authorization = 'Bearer " + payload + "'", "bearer-token"},
		{"JSON bearer", `{"Authorization":"Bearer ` + payload + `"}`, "bearer-token"},
		{"JSON", `{"api_key": "live-value"}`, "sensitive-assignment"},
		{"YAML", `refresh_token: live-value`, "sensitive-assignment"},
		{"TOML", `auth.client_secret = 'live-value'`, "sensitive-assignment"},
		{"escaped", `{"password":"\"live-value\""}`, "sensitive-assignment"},
		{"list", `cookies: ["live-value"]`, "sensitive-assignment"},
		// 引号内的逗号、井号都是值的一部分，不能把前缀当成完整占位符。
		{"quoted comma", `cookie = "example,` + payload + `"`, "sensitive-assignment"},
		{"quoted hash", `password: 'true#` + payload + `'`, "sensitive-assignment"},
		{"triple quotes", `password = """` + payload + `"""`, "sensitive-assignment"},
		{"case", `ACCESS_TOKEN: live-value`, "sensitive-assignment"},
		{"second assignment", `{"api_key":"","private_key":"live-value"}`, "sensitive-assignment"},
		{"empty string", `{"api_key": ""}`, ""},
		{"blank", "password:  # comment", ""},
		{"boolean", `{"password":false,"cookie":true}`, ""},
		{"empty collections", `{"cookie":{}, "cookies": []}`, ""},
		{"env", `api_key: ${ENV}`, ""},
		{"quoted env", `api_key = "${ENV}"`, ""},
		{"placeholder", `client_secret = "<secret here>"`, ""},
		{"template", `password = YOUR_PASSWORD`, ""},
		{"example", `{"password":"example", "cookie":"changeme"}`, ""},
		{"other key", `no_password = "value"`, ""},
		{"allowed", "api_key: sk-" + payload + " # dot:allow-secret", ""},
		{"binary", "\x00ghp_" + payload, ""},
		{"short", "sk-short", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ScanContent("settings", []byte("first\r\n"+tc.input+"\r\n"))
			if tc.rule == "" {
				if len(got) > 0 {
					t.Errorf("unexpected findings: %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0] != (Finding{Path: "settings", Line: 2, Rule: tc.rule, Snippet: "[REDACTED]"}) {
				t.Fatalf("findings: %+v", got)
			}
		})
	}
}

func TestScanContentBoundaries(t *testing.T) {
	// 超长行不应触发 Scanner 的 64 KiB 上限，8 KiB 之后的 NUL 也不应跳过。
	data := strings.Repeat(" ", 8<<10) + "\x00" + strings.Repeat(" ", 70<<10) +
		"password: live-value\ncookie: ignored # dot:allow-secret\ncookie: another"
	got := ScanContent("file", []byte(data))
	if len(got) != 2 || got[0].Line != 1 || got[1].Line != 3 {
		t.Fatalf("findings: %+v", got)
	}
}

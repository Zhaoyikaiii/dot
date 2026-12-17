package jsonmerge

import (
	"bytes"
	"testing"
)

func TestZedSettings(t *testing.T) {
	base := []byte(`{
		// shared settings
		"theme": "base",
		"terminal": {"shell":"bash", "font_size":14,},
		"edit_predictions": {"enabled":true},
		"languages":["go","rust"],
	}`)
	windows := []byte(`{/* settings.windows.json */
		"terminal": {"shell":"system"},
		"languages":["go",],
	}`)
	local := []byte(`{
		"theme":"old",
		"ssh_connections":[{"host":"dev"}],
		"edit_predictions":{"enabled":false,"open_ai_compatible_api":{"model":"local"}},
		"terminal":{"env":{"LANG":"zh_CN"}},
	}`)
	keys := []string{"ssh_connections", "edit_predictions.open_ai_compatible_api", "terminal.env", "absent.path"}
	got, err := Apply(base, windows, local, keys)
	if err != nil {
		t.Fatal(err)
	}
	// 仅恢复指定的本地字段，兄弟字段仍由仓库和系统覆盖层控制。
	want := []byte(`{
		"theme":"base",
		"languages":["go"],
		"terminal":{"shell":"system","font_size":14,"env":{"LANG":"zh_CN"}},
		"ssh_connections":[{"host":"dev"}],
		"edit_predictions":{"enabled":true,"open_ai_compatible_api":{"model":"local"}}
	}`)
	if !Equal(got, want) {
		t.Fatalf("apply: %s", got)
	}
	saved, err := Strip(got, keys)
	if err != nil {
		t.Fatal(err)
	}
	if !Equal(saved, []byte(`{
		"theme":"base","languages":["go"],
		"terminal":{"shell":"system","font_size":14},
		"edit_predictions":{"enabled":true}
	}`)) {
		t.Fatalf("strip: %s", saved)
	}
	for _, data := range [][]byte{got, saved} {
		if !bytes.HasPrefix(data, []byte("{\n  \"")) || !bytes.HasSuffix(data, []byte("}\n")) || bytes.Contains(data, []byte("/*")) {
			t.Errorf("format: %q", data)
		}
	}
}

func TestApply(t *testing.T) {
	for _, tc := range []struct {
		name, base, overlay, local, want string
	}{
		{"base only", `{"x":1,}`, "", "", `{"x":1}`},
		{"replace scalar", `{"a":2}`, `{"a":{"b":"os"}}`, `{"a":{"b":null}}`, `{"a":{"b":null}}`},
		{"create parent", `{}`, "", `{"a":{"b":[1]}}`, `{"a":{"b":[1]}}`},
		{"absent path", `{"a":{"b":5}}`, "", `{"a":7}`, `{"a":{"b":5}}`},
		{"invalid base", "{", "", "", ""},
		{"null base", "null", "", "", ""},
		{"invalid overlay", "{}", "[", "", ""},
		{"invalid local", "{}", "", "{", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Apply([]byte(tc.base), []byte(tc.overlay), []byte(tc.local), []string{"a.b"})
			if (tc.want == "") != (err != nil) || err == nil && !Equal(got, []byte(tc.want)) {
				t.Fatalf("got %s, %v, want %s", got, err, tc.want)
			}
		})
	}
}

func TestStrip(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"remove empty parents", `{"a":{"b":{"c":1}}}`, `{}`},
		{"keep originally empty", `{"a":{"b":{}}}`, `{"a":{"b":{}}}`},
		{"keep siblings", `{"a":{"b":{"c":2,"d":1}},"x":true,}`, `{"a":{"b":{"d":1}}}`},
		{"ignore scalar", `{"a":1}`, `{"a":1}`},
		{"invalid", "{", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Strip([]byte(tc.input), []string{"a.b.c", "x"})
			if (tc.want == "") != (err != nil) || err == nil && !Equal(got, []byte(tc.want)) {
				t.Fatalf("got %s, %v, want %s", got, err, tc.want)
			}
		})
	}
}

func TestEqual(t *testing.T) {
	for _, tc := range []struct {
		name, a, b string
		want       bool
	}{
		{"order and comments", `{"x":1,"y":2}`, `{"y":2,/* x */"x":1.0,}`, true},
		{"arrays", `[1,2,]`, `[1,2]`, true},
		{"array order", `[1,2]`, `[2,1]`, false},
		{"invalid", "{", "{", false},
		{"null", "null", "null", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if Equal([]byte(tc.a), []byte(tc.b)) != tc.want {
				t.Fatalf("want %v", tc.want)
			}
		})
	}
}

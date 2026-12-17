// Package secret checks text files before they are saved to the repository.
package secret

import (
	"bytes"
	"regexp"
	"strings"
)

type Finding struct {
	Path    string
	Line    int
	Rule    string
	Snippet string
}

var signatures = []struct {
	rule string
	re   *regexp.Regexp
}{
	{"pem", regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)},
	{"github-token", regexp.MustCompile(`gh[po]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}`)},
	{"api-key", regexp.MustCompile(`sk-(?:ant-)?[A-Za-z0-9_-]{20,}`)},
	{"aws-access-key", regexp.MustCompile(`AKIA[0-9A-Z]{16}`)},
	{"bearer-token", regexp.MustCompile(`(?i)Authorization["']?\s*[:=]\s*["']?Bearer\s+[A-Za-z0-9._-]{16,}`)},
}

const placeholderPattern = `(?i)^(?:<[^>]*>|\$\{[^}]*\}|YOUR_.*|example|changeme|true|false|null|~|\[\s*\]|\{\s*\})`

var (
	assignment        = regexp.MustCompile(`(?i)(?:^|[\s{,.\[])["']?(?:api_key|access_token|refresh_token|client_secret|private_key|password|cookies?)["']?\s*[:=]\s*`)
	quoted            = regexp.MustCompile(`^(?:"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')`)
	quotedPlaceholder = regexp.MustCompile(placeholderPattern + `$`)
	barePlaceholder   = regexp.MustCompile(placeholderPattern + `\s*(?:$|[,}\]#]|//)`)
)

func hasLiteral(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "#") || strings.HasPrefix(value, "//") {
		return false
	}
	// TOML multiline strings start with three quotes, not an empty string.
	if strings.HasPrefix(value, `"""`) || strings.HasPrefix(value, "'''") {
		body, _, closed := strings.Cut(value[3:], value[:3])
		body = strings.TrimSpace(body)
		return !closed || body != "" && !quotedPlaceholder.MatchString(body)
	}
	if match := quoted.FindString(value); match != "" {
		value = strings.TrimSpace(match[1 : len(match)-1])
		return value != "" && !quotedPlaceholder.MatchString(value)
	}
	return !barePlaceholder.MatchString(value)
}

// ScanContent reports 1-based line numbers. No input text is copied into a snippet.
func ScanContent(path string, data []byte) []Finding {
	if bytes.IndexByte(data[:min(len(data), 8<<10)], 0) >= 0 {
		return nil
	}
	var findings []Finding
	lineNumber := 0
	for raw := range bytes.SplitSeq(data, []byte("\n")) {
		lineNumber++
		if bytes.Contains(raw, []byte("dot:allow-secret")) {
			continue
		}
		report := func(rule string) {
			findings = append(findings, Finding{Path: path, Line: lineNumber, Rule: rule, Snippet: "[REDACTED]"})
		}
		for _, sig := range signatures {
			if sig.re.Match(raw) {
				report(sig.rule)
			}
		}
		for _, m := range assignment.FindAllIndex(raw, -1) {
			if hasLiteral(string(raw[m[1]:])) {
				report("sensitive-assignment")
			}
		}
	}
	return findings
}

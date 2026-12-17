package values

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

const starter = `# Keep this repository private. Uncomment only the entries you need.
version: 1

# clash:
#   subscriptions:
#     - id: main                     # Keep this stable when rotating the URL.
#       name: Main
#       url: "https://example.invalid/replace-me"
#       active: true                 # Select this profile in Clash Verge Rev.
#       update_interval: 1440        # Minutes
#       user_agent: "clash-verge/v2.6.0"
#
# zed_local:
#   proxy: "http://127.0.0.1:7890"
#   ssh_connections:
#     - host: example.invalid
#
# files:
#   - id: example
#     source: files/example.conf     # Relative to this checkout
#     targets:
#       windows: "${APPDATA}/example/local.conf"
#       unix: "${XDG_CONFIG_HOME}/example/local.conf"
#     mode: "0600"
`

// Init creates only missing starter files. Git setup belongs to the CLI.
func Init(valuesDir string) ([]string, error) {
	if err := os.MkdirAll(filepath.Join(valuesDir, "files"), 0o700); err != nil {
		return nil, err
	}
	var created []string
	for _, entry := range []struct{ name, content string }{
		{"values.yaml", starter},
		{".gitignore", ".dot-backups/\n.dot-tmp-*\n.DS_Store\n"},
		{"README.md", "# dots.values\n\nKeep this repository **private**. Store personal settings in `values.yaml` and raw files in `files/`.\n"},
	} {
		f, err := os.OpenFile(filepath.Join(valuesDir, entry.name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return created, err
		}
		_, err = f.WriteString(entry.content)
		if err := errors.Join(err, f.Close()); err != nil {
			return created, err
		}
		created = append(created, entry.name)
	}
	return created, nil
}

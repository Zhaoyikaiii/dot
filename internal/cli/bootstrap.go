package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Zhaoyikaiii/dot/internal/apps"
	"github.com/Zhaoyikaiii/dot/internal/config"
	"github.com/Zhaoyikaiii/dot/internal/netproxy"
)

const clashApp = "clash-verge-rev"

func newBootstrapCmd() *cobra.Command {
	var skipApps, skipWorkspace, skipDotfiles, skipRules, noGit bool
	var noProxyPause bool
	var proxy string
	var private valuesFlags
	var groups []string
	cmd := newCommand("bootstrap", "Set up a new machine from this checkout", func(e *appEnv) error {
		withValues := !private.skip && (e.ValuesRepo != "" || e.hasValuesCheckout())
		needed, err := e.needsClash(skipApps, groups)
		if err != nil {
			return err
		}
		if needed && e.DryRun {
			if err := e.previewHandover(withValues, noProxyPause); err != nil {
				return err
			}
		}
		provisioned := needed && !e.DryRun && withValues
		if needed && !e.DryRun {
			if err := e.installClash(proxy); err != nil {
				return err
			}
			if withValues {
				if err := e.bootstrapValues(noGit); err != nil {
					return err
				}
				if err := e.applyValues(private.noFetch); err != nil {
					return err
				}
			}
			if err := e.handoverProxy(noProxyPause); err != nil {
				return err
			}
		}
		if !skipWorkspace {
			if err := e.ensureWorkspace(false, noGit); err != nil {
				return err
			}
		}
		if !skipApps {
			if err := e.installApps(apps.InstallOptions{Groups: groups}); err != nil {
				return err
			}
		}
		if withValues && !provisioned {
			if err := e.bootstrapValues(noGit); err != nil {
				return err
			}
		}
		if !skipDotfiles {
			if err := e.applyDotfiles(nil); err != nil {
				return err
			}
		}
		if !skipRules && (e.RulesRepo != "" || e.hasRulesCheckout()) {
			if err := e.prepareRules(noGit); err != nil {
				return err
			}
			if e.RulesRepo != "" && !e.DryRun {
				if err := e.rememberCheckout(e.RulesRepo, e.RulesDir, config.SaveRulesUserConfigAt); err != nil {
					return err
				}
			}
			if err := e.syncRules(nil, e.DryRun); err != nil {
				return err
			}
		}
		if withValues && (!provisioned || !skipDotfiles) {
			// Private overrides must win after shared dotfiles. Never download
			// subscriptions a second time through the old proxy.
			return e.applyValues(private.noFetch || provisioned)
		}
		return nil
	})
	private.bind(cmd)
	flags := cmd.Flags()
	flags.BoolVar(&skipApps, "skip-apps", false, "Skip application installation")
	flags.BoolVar(&noProxyPause, "no-proxy-pause", false, "Switch to local Clash or TUN without waiting for a Wi-Fi change")
	flags.StringVar(&proxy, "proxy", "", "Temporary HTTP proxy URL for installing and provisioning Clash Verge Rev")
	flags.StringSliceVar(&groups, "group", nil, "Install only these app groups during bootstrap")
	flags.BoolVar(&skipWorkspace, "skip-workspace", false, "Skip workspace setup")
	flags.BoolVar(&skipDotfiles, "skip-dotfiles", false, "Skip dotfiles")
	flags.BoolVar(&skipRules, "skip-rules", false, "Skip global rules and skills")
	flags.BoolVar(&noGit, "no-git", false, "Skip Git clones and pulls")
	return cmd
}

func (e *appEnv) needsClash(skipApps bool, groups []string) (bool, error) {
	if skipApps {
		return false, nil
	}
	m, err := config.LoadApps(e.RepoDir)
	if err != nil {
		return false, err
	}
	for _, app := range m.Apps {
		if app.Name != clashApp || len(groups) > 0 && !slices.Contains(groups, app.Group) {
			continue
		}
		m.Apps = []config.AppSpec{app}
		status := apps.New(e.OS, e.resolver, e.commandRunner).Inspect(m)[0]
		return status.Supported && !status.Installed && status.Detail == "", nil
	}
	return false, nil
}

func (e *appEnv) previewHandover(withValues, noPause bool) error {
	note := "Phase 1 (proxy): would install " + clashApp
	if withValues {
		note += ", provision dots.values Clash subscriptions"
	}
	if !noPause {
		note += ", then pause for Wi-Fi switch"
	}
	return e.println(note + "\nPhase 2: would switch to local Clash or TUN and continue setup")
}

func (e *appEnv) bootstrapValues(noGit bool) error {
	if err := e.prepareValues(noGit); err != nil {
		return err
	}
	if e.ValuesRepo != "" && !e.DryRun {
		return e.rememberCheckout(e.ValuesRepo, e.ValuesDir, config.SaveUserConfigAt)
	}
	return nil
}

func (e *appEnv) installClash(proxy string) error {
	if proxy == "" && netproxy.FromEnv() == "" && !netproxy.CanReachDirect(e.ctx, "https://github.com", 3*time.Second) {
		if cand, ok := netproxy.DiscoverLAN(e.ctx, netproxy.ProbeOptions{}); ok {
			if _, err := fmt.Fprintf(e.out, "Detected proxy (%s): %s\n", cand.Source, cand.URL); err != nil {
				return err
			}
			proxy = cand.URL
		}
	}
	if proxy != "" {
		if err := netproxy.ApplyEnv(proxy); err != nil {
			return err
		}
	}
	// os/exec drains non-file readers into a pipe even when the installer
	// doesn't read stdin. Reserve injected input for the handover prompt.
	installer := *e
	if _, ok := e.in.(*os.File); !ok {
		installer.in = nil
	}
	return installer.installApps(apps.InstallOptions{Only: []string{clashApp}})
}

func interactiveInput(in io.Reader) bool {
	file, ok := in.(*os.File)
	if !ok {
		return in != nil // Cobra can supply an explicit prompt reader.
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func (e *appEnv) handoverProxy(noPause bool) error {
	var skip bool
	if !noPause && interactiveInput(e.in) {
		if _, err := fmt.Fprint(e.out, `=== Phase 1 Complete: Clash Verge Rev Ready ===
1. Disconnect from your phone hotspot and connect to your PC's Wi-Fi.
2. Open Clash Verge Rev and enable System Proxy or TUN mode.
Press Enter to switch to local Clash proxy and continue (or type 'skip'): `); err != nil {
			return err
		}
		line, err := bufio.NewReader(e.in).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		skip = strings.EqualFold(strings.TrimSpace(line), "skip")
	}
	if err := netproxy.ClearNonLocalEnv(); err != nil {
		return err
	}
	if skip {
		return nil
	}
	if cand, ok := netproxy.DiscoverLocal(e.ctx, netproxy.ProbeOptions{}); ok {
		if err := netproxy.ApplyEnv(cand.URL); err != nil {
			return err
		}
		return e.println("Using local proxy:", cand.URL)
	}
	if netproxy.CanReachDirect(e.ctx, "https://github.com", 3*time.Second) {
		return e.println("Direct/TUN connectivity verified.")
	}
	if err := e.ctx.Err(); err != nil {
		return err
	}
	return e.println("Could not verify local Clash or direct/TUN connectivity. Continuing with the current network settings.")
}

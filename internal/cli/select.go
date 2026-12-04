package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/spachava753/gai/x/classifier"

	"github.com/spachava753/decide/internal/config"
	"github.com/spachava753/decide/internal/provider"
)

// selection is the provider.Config for a call plus settings from the config file.
type selection struct {
	provider.Config
	opCommand string
}

// loadConfig reads the config file chosen by --config, DECIDE_CONFIG, or the
// default location. It returns nil when no file exists at the default location.
func (a *App) loadConfig(opts CommonOpts) (*config.File, string, error) {
	path, explicit := config.Locate(opts.Config, a.Getenv)
	f, err := config.Load(path, explicit, a.ReadFile)
	if err != nil {
		return nil, path, usageErrorf("%v", err)
	}
	return f, path, nil
}

// selectModel chooses between a config entry and the environment-based
// provider path. Precedence, highest first:
//
//  1. --use <entry>
//  2. -p/--provider <name> (environment credentials, as before config files)
//  3. DECIDE_USE
//  4. DECIDE_PROVIDER
//  5. the config file's [defaults] entry for the question kinds, then default
//  6. auto-detection from provider API key environment variables
func (a *App) selectModel(opts CommonOpts, questions []classifier.Question) (selection, error) {
	sel := selection{Config: provider.Config{
		Provider:  opts.Provider,
		Model:     opts.Model,
		BaseURL:   opts.BaseURL,
		Questions: questions,
		Getenv:    a.Getenv,
	}}
	use := strings.TrimSpace(opts.Use)
	if use != "" && strings.TrimSpace(opts.Provider) != "" {
		return sel, usageErrorf("cannot combine --use and --provider; a model entry already names its provider")
	}
	if use == "" && strings.TrimSpace(opts.Provider) == "" {
		use = strings.TrimSpace(a.Getenv("DECIDE_USE"))
		if use == "" && strings.TrimSpace(a.Getenv("DECIDE_PROVIDER")) != "" {
			return sel, nil
		}
	}
	if use == "" && strings.TrimSpace(opts.Provider) != "" {
		return sel, nil
	}

	f, path, err := a.loadConfig(opts)
	if err != nil {
		return sel, err
	}
	if f == nil {
		if use != "" {
			if path == "" {
				return sel, usageErrorf("--use %s: no config file location (set --config or DECIDE_CONFIG)", use)
			}
			return sel, usageErrorf("--use %s: no config file at %s (create it, or set --config or DECIDE_CONFIG)", use, path)
		}
		return sel, nil
	}
	sel.opCommand = f.OpCommand
	if use == "" {
		var kinds []string
		for _, k := range provider.Kinds(questions) {
			kinds = append(kinds, string(k))
		}
		use, err = f.DefaultFor(kinds)
		if err != nil {
			return sel, usageErrorf("config %s: %v", f.Path, err)
		}
		if use == "" {
			return sel, nil
		}
	}
	entry, err := f.Entry(use)
	if err != nil {
		return sel, usageErrorf("%v", err)
	}
	sel.Entry = entry
	return sel, nil
}

// opCommand returns the 1Password CLI to run: DECIDE_OP_COMMAND, then the
// config file's op_command, then "op".
func (a *App) opCommand(fromConfig string) string {
	if c := strings.TrimSpace(a.Getenv("DECIDE_OP_COMMAND")); c != "" {
		return c
	}
	if c := strings.TrimSpace(fromConfig); c != "" {
		return c
	}
	return "op"
}

const opReadTimeout = 2 * time.Minute

// readOpSecret runs `<command> read --no-newline <ref>` and returns stdout.
// The secret is never included in errors; the command's stderr is.
func readOpSecret(ctx context.Context, command, ref string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, opReadTimeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, command, "read", "--no-newline", ref)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", fmt.Errorf("1Password CLI %q not found (install it, or set op_command in the config file or DECIDE_OP_COMMAND)", command)
		}
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 300 {
			msg = msg[:300] + "..."
		}
		if msg == "" {
			return "", fmt.Errorf("%s read: %w", command, err)
		}
		return "", fmt.Errorf("%s read: %w: %s", command, err, msg)
	}
	return stdout.String(), nil
}

// entriesThatCan lists config entries whose model is known to answer every
// kind. Config errors are ignored; this only adds a hint to another error.
func (a *App) entriesThatCan(opts CommonOpts, kinds []classifier.QuestionKind) []string {
	f, _, err := a.loadConfig(opts)
	if err != nil || f == nil || len(kinds) == 0 {
		return nil
	}
	var out []string
	for _, name := range f.Names() {
		m := f.Models[name]
		model := m.Model
		if model == "" {
			model = provider.DefaultModel(m.Provider, m.API, kinds)
		}
		ok := true
		for _, k := range kinds {
			if provider.Capability(m.Provider, m.API, model, k) != provider.SupportYes {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, name)
		}
	}
	return out
}

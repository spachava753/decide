package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/spachava753/gai/x/classifier"

	"github.com/spachava753/decide/internal/config"
	"github.com/spachava753/decide/internal/provider"
)

// selection is the provider.Config for a call plus settings from the config file.
type selection struct {
	provider.Config
	commandTimeout time.Duration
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
	sel := selection{commandTimeout: config.DefaultCommandTimeout, Config: provider.Config{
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
	sel.commandTimeout = f.Timeout()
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

// maxCommandStderr bounds the stderr quoted in a credential command error.
const maxCommandStderr = 500

// runCredentialCommand runs command with `sh -c` and returns its standard
// output. Stdin is /dev/null (decide's own stdin is the classifier input).
// The child inherits the environment. On timeout the whole process group is
// killed. Errors include the exit status and stderr, never stdout.
func runCredentialCommand(ctx context.Context, command string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	setProcessGroup(cmd)
	err := cmd.Run()
	if err == nil {
		return stdout.String(), nil
	}
	msg := strings.TrimSpace(stderr.String())
	if len(msg) > maxCommandStderr {
		msg = msg[:maxCommandStderr] + "..."
	}
	if msg != "" {
		msg = ": " + msg
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "", fmt.Errorf("timed out after %s%s", timeout, msg)
	case ctx.Err() != nil:
		return "", fmt.Errorf("was canceled")
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if exitErr.ExitCode() < 0 { // killed by a signal
			return "", fmt.Errorf("failed (%v)%s", exitErr, msg)
		}
		return "", fmt.Errorf("exited with status %d%s", exitErr.ExitCode(), msg)
	}
	return "", fmt.Errorf("could not run sh: %v%s", err, msg)
}

// commandRunner returns a provider.Config.RunCommand that runs each distinct
// command at most once per invocation, however many times it is resolved.
func (a *App) commandRunner(ctx context.Context, timeout time.Duration) func(string) (string, error) {
	type result struct {
		out string
		err error
	}
	var mu sync.Mutex
	done := map[string]result{}
	return func(command string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if r, ok := done[command]; ok {
			return r.out, r.err
		}
		out, err := a.RunCommand(ctx, command, timeout)
		done[command] = result{out, err}
		return out, err
	}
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

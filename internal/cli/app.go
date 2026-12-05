package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/spachava753/gai"
	"github.com/spachava753/gai/x/classifier"
	"github.com/spf13/pflag"

	"github.com/spachava753/decide/internal/provider"
)

// Version is set at build time via -ldflags "-X github.com/spachava753/decide/internal/cli.Version=v0.1.0".
// When left at "dev", resolvedVersion falls back to Go module build info.
var Version = "dev"

func resolvedVersion() string {
	if Version != "" && Version != "dev" {
		return Version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// Exit codes following Unix/POSIX conventions.
const (
	ExitOK      = 0 // Success (for `yes`: true / probability >= threshold)
	ExitFalse   = 1 // For `yes`: false / probability < threshold
	ExitUsage   = 2 // Usage, flag, input, config, or request validation error
	ExitError   = 3 // Provider API, network, timeout, or response decoding error
	ExitRefused = 4 // Model refused to answer
)

// exitError carries a specific exit code and optional message already or yet to be printed.
type exitError struct {
	code    int
	err     error
	printed bool
}

func (e *exitError) Error() string {
	if e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e *exitError) Unwrap() error { return e.err }

func usageErrorf(format string, args ...any) error {
	return &exitError{code: ExitUsage, err: fmt.Errorf(format, args...)}
}

func runtimeErrorf(format string, args ...any) error {
	return &exitError{code: ExitError, err: fmt.Errorf(format, args...)}
}

// Resolver builds a classifier and resolves the model for a command.
// Tests replace this on App to inject a fake classifier.Classifier.
type Resolver func(cfg provider.Config) (provider.Resolved, error)

// App holds I/O streams and injectable dependencies for testing without globals.
type App struct {
	Stdin    io.Reader
	Stdout   io.Writer
	Stderr   io.Writer
	Getenv   func(string) string
	IsTTY    func() bool
	Resolve  Resolver
	ReadFile func(string) ([]byte, error)
	// RunCommand runs a config entry's credential command (sh -c) and
	// returns its standard output. Tests replace it; they must not run shells
	// for credentials unless they test the runner itself.
	RunCommand func(ctx context.Context, command string, timeout time.Duration) (string, error)
}

// DefaultApp constructs an App wired to standard OS streams, env, and gai providers.
func DefaultApp() *App {
	return &App{
		Stdin:      os.Stdin,
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		Getenv:     os.Getenv,
		IsTTY:      stdinIsTTY,
		Resolve:    provider.Resolve,
		ReadFile:   os.ReadFile,
		RunCommand: runCredentialCommand,
	}
}

func stdinIsTTY() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

// Run parses args (excluding argv[0]), executes the requested subcommand,
// prints any unhandled error to Stderr, and returns the process exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	a.fillDefaults()

	code, err := a.run(ctx, args)
	if err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			if !ee.printed && ee.err != nil {
				fmt.Fprintf(a.Stderr, "decide: %s\n", formatError(ee.err))
			}
			return ee.code
		}
		fmt.Fprintf(a.Stderr, "decide: %s\n", formatError(err))
		return classifyErrorCode(err)
	}
	return code
}

func (a *App) fillDefaults() {
	if a.Stdin == nil {
		a.Stdin = strings.NewReader("")
	}
	if a.Stdout == nil {
		a.Stdout = io.Discard
	}
	if a.Stderr == nil {
		a.Stderr = io.Discard
	}
	if a.Getenv == nil {
		a.Getenv = func(string) string { return "" }
	}
	if a.IsTTY == nil {
		a.IsTTY = func() bool { return false }
	}
	if a.Resolve == nil {
		a.Resolve = provider.Resolve
	}
	if a.ReadFile == nil {
		a.ReadFile = os.ReadFile
	}
	if a.RunCommand == nil {
		a.RunCommand = runCredentialCommand
	}
}

func (a *App) run(ctx context.Context, args []string) (int, error) {
	opts := CommonOpts{Concurrency: 1}
	var showHelp, showVersion bool

	rootFS := pflag.NewFlagSet("decide", pflag.ContinueOnError)
	rootFS.SetOutput(io.Discard)
	rootFS.SetInterspersed(false)
	rootHeaders, rootMedia := bindCommonFlags(rootFS, &opts)
	rootFS.BoolVarP(&showHelp, "help", "h", false, "Show help")
	rootFS.BoolVarP(&showVersion, "version", "V", false, "Show version")

	if err := rootFS.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide --help' for usage.", err)
	}
	finalizeCommonFlags(rootFS, &opts, rootHeaders, rootMedia)
	if showVersion {
		fmt.Fprintf(a.Stdout, "decide %s\n", resolvedVersion())
		return ExitOK, nil
	}

	rest := rootFS.Args()
	if showHelp || len(rest) == 0 {
		fmt.Fprint(a.Stdout, rootHelp())
		return ExitOK, nil
	}

	cmd := rest[0]
	subArgs := rest[1:]

	switch cmd {
	case "help":
		return a.runHelp(subArgs)
	case "version":
		fmt.Fprintf(a.Stdout, "decide %s\n", resolvedVersion())
		return ExitOK, nil
	case "skills":
		return a.runSkills(opts, subArgs)
	case "yes":
		return a.runYes(ctx, opts, subArgs)
	case "choose":
		return a.runChoose(ctx, opts, subArgs)
	case "score":
		return a.runScore(ctx, opts, subArgs)
	case "extract":
		return a.runExtract(ctx, opts, subArgs)
	case "estimate":
		return a.runEstimate(ctx, opts, subArgs)
	case "forecast":
		return a.runForecast(ctx, opts, subArgs)
	case "box":
		return a.runBox(ctx, opts, subArgs)
	case "spans":
		return a.runSpans(ctx, opts, subArgs)
	case "ask":
		return a.runAsk(ctx, opts, subArgs)
	case "models":
		return a.runModels(opts, subArgs)
	default:
		return ExitUsage, usageErrorf("unknown command %q\nRun 'decide --help' for usage.", cmd)
	}
}

func (a *App) runHelp(args []string) (int, error) {
	if len(args) == 0 {
		fmt.Fprint(a.Stdout, rootHelp())
		return ExitOK, nil
	}
	text, ok := subcommandHelp(args[0])
	if !ok {
		return ExitUsage, usageErrorf("unknown help topic %q", args[0])
	}
	fmt.Fprint(a.Stdout, text)
	return ExitOK, nil
}

// resolveClient resolves the provider, model, timeout, headers, and safety ID.
func (a *App) resolveClient(ctx context.Context, opts CommonOpts, questions []classifier.Question) (execContext, error) {
	timeout, err := opts.resolveTimeout(a.Getenv)
	if err != nil {
		return execContext{}, usageErrorf("%v", err)
	}
	headers, err := parseHeaders(opts.Headers)
	if err != nil {
		return execContext{}, usageErrorf("%v", err)
	}
	safetyID := opts.SafetyID
	if safetyID == "" {
		safetyID = strings.TrimSpace(a.Getenv("DECIDE_SAFETY_ID"))
	}
	if opts.Concurrency < 1 {
		return execContext{}, usageErrorf("--concurrency must be at least 1")
	}
	pcfg, err := a.selectModel(opts, questions)
	if err != nil {
		return execContext{}, err
	}
	pcfg.RunCommand = a.commandRunner(ctx, pcfg.commandTimeout)
	res, err := a.Resolve(pcfg.Config)
	if err != nil {
		var capErr *provider.CapabilityError
		if errors.As(err, &capErr) {
			if names := a.entriesThatCan(opts, provider.Kinds(questions)); len(names) > 0 {
				return execContext{}, usageErrorf("%v; configured entries that can: %s (pass --use)", err, strings.Join(names, ", "))
			}
		}
		return execContext{}, usageErrorf("%v", err)
	}
	return execContext{
		classifier: res.Classifier,
		entry:      res.Entry,
		provider:   res.Provider,
		model:      res.Model,
		timeout:    timeout,
		headers:    headers,
		safetyID:   safetyID,
	}, nil
}

type execContext struct {
	classifier classifier.Classifier
	entry      string
	provider   string
	model      string
	timeout    time.Duration
	headers    map[string][]string
	safetyID   string
}

func (e execContext) classify(ctx context.Context, input classifier.Input, questions []classifier.Question) (classifier.Response, error) {
	callCtx := ctx
	var cancel context.CancelFunc
	if e.timeout > 0 {
		callCtx, cancel = context.WithTimeout(ctx, e.timeout)
		defer cancel()
	}
	req := classifier.Request{
		Headers:          e.headers,
		Model:            e.model,
		SafetyIdentifier: e.safetyID,
		Input:            input,
		Questions:        questions,
	}
	resp, err := e.classifier.Classify(callCtx, req)
	if err != nil {
		var apiErr *gai.ApiErr
		if errors.As(err, &apiErr) && isModelRejection(apiErr.StatusCode) {
			return resp, &modelRejectedError{entry: e.entry, provider: e.provider, model: e.model, err: err}
		}
	}
	return resp, err
}

// isModelRejection reports HTTP statuses providers use when a model cannot
// answer a request (as opposed to auth, quota, or server failures).
func isModelRejection(status int) bool {
	return status == 400 || status == 404 || status == 422
}

// modelRejectedError names the model when a provider rejects a request with
// a 4xx status, which is how providers report model-level capability gaps.
type modelRejectedError struct {
	entry, provider, model string
	err                    error
}

func (e *modelRejectedError) Error() string { return formatError(e) }
func (e *modelRejectedError) Unwrap() error { return e.err }

func classifyErrorCode(err error) int {
	var invalidErr gai.InvalidParameterErr
	if errors.As(err, &invalidErr) {
		return ExitUsage
	}
	if errors.Is(err, gai.ErrMissingAPIKey) {
		return ExitUsage
	}
	var unsupported gai.UnsupportedInputModalityErr
	if errors.As(err, &unsupported) {
		return ExitUsage
	}
	if errors.Is(err, classifier.ErrUnsupported) {
		return ExitUsage
	}
	var capErr *provider.CapabilityError
	if errors.As(err, &capErr) {
		return ExitUsage
	}
	return ExitError
}

// formatError formats provider and validation errors cleanly without leaking credentials.
func formatError(err error) string {
	var rejected *modelRejectedError
	if errors.As(err, &rejected) {
		who := fmt.Sprintf("model %q (%s)", rejected.model, rejected.provider)
		if rejected.entry != "" {
			who = fmt.Sprintf("model entry %q (%s %s)", rejected.entry, rejected.provider, rejected.model)
		}
		return fmt.Sprintf("%s rejected the request: %s", who, formatError(rejected.err))
	}
	var unsupported *classifier.UnsupportedError
	if errors.As(err, &unsupported) {
		return fmt.Sprintf("%s can't do %s", unsupported.Provider, unsupported.Feature) + questionSuffix(unsupported.Question)
	}
	var apiErr *gai.ApiErr
	if errors.As(err, &apiErr) {
		msg := strings.TrimSpace(apiErr.Message)
		if msg == "" {
			msg = string(apiErr.Kind)
		}
		if apiErr.StatusCode > 0 {
			return fmt.Sprintf("%s API error (%d): %s", apiErr.Provider, apiErr.StatusCode, msg)
		}
		return fmt.Sprintf("%s API error: %s", apiErr.Provider, msg)
	}
	return err.Error()
}

func questionSuffix(name string) string {
	if name == "" {
		return ""
	}
	return fmt.Sprintf(" (question %q)", name)
}

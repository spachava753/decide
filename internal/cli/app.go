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
}

// DefaultApp constructs an App wired to standard OS streams, env, and gai providers.
func DefaultApp() *App {
	return &App{
		Stdin:    os.Stdin,
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
		Getenv:   os.Getenv,
		IsTTY:    stdinIsTTY,
		Resolve:  provider.Resolve,
		ReadFile: os.ReadFile,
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
	case "ask":
		return a.runAsk(ctx, opts, subArgs)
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
func (a *App) resolveClient(opts CommonOpts, questions []classifier.Question) (execContext, error) {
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
	res, err := a.Resolve(provider.Config{
		Provider: opts.Provider,
		Model:    opts.Model,
		BaseURL:  opts.BaseURL,
		Family:   provider.DetectFamily(questions),
		Getenv:   a.Getenv,
	})
	if err != nil {
		return execContext{}, usageErrorf("%v", err)
	}
	return execContext{
		classifier: res.Classifier,
		provider:   res.Provider,
		model:      res.Model,
		timeout:    timeout,
		headers:    headers,
		safetyID:   safetyID,
	}, nil
}

type execContext struct {
	classifier classifier.Classifier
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
	return e.classifier.Classify(callCtx, req)
}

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
	return ExitError
}

// formatError formats provider and validation errors cleanly without leaking credentials.
func formatError(err error) string {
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

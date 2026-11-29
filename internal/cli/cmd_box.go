package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spachava753/gai/x/classifier"
	"github.com/spf13/pflag"
)

func (a *App) runBox(ctx context.Context, opts CommonOpts, args []string) (int, error) {
	var showHelp bool

	fs := pflag.NewFlagSet("box", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	extraHeaders, extraMedia := bindCommonFlags(fs, &opts)
	fs.BoolVarP(&showHelp, "help", "h", false, "Show help")

	if err := fs.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide box --help' for usage.", err)
	}
	if showHelp {
		fmt.Fprint(a.Stdout, boxHelp())
		return ExitOK, nil
	}
	finalizeCommonFlags(fs, &opts, extraHeaders, extraMedia)

	instruction := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if instruction == "" {
		return ExitUsage, usageErrorf("box requires instructions describing what to locate\nRun 'decide box --help' for usage.")
	}
	if len(opts.Media) == 0 {
		return ExitUsage, usageErrorf("box requires at least one image via --media")
	}

	questions := []classifier.Question{{
		Name:         "box",
		Instructions: instruction,
		Box:          &classifier.Box{},
	}}

	if opts.isBatch() {
		return ExitUsage, usageErrorf("box does not support --lines or --ndjson")
	}

	input, err := a.loadSingleInput(opts)
	if err != nil {
		return ExitUsage, err
	}
	ec, err := a.resolveClient(opts, questions)
	if err != nil {
		return ExitUsage, err
	}

	resp, err := ec.classify(ctx, input, questions)
	if err != nil {
		return classifyErrorCode(err), err
	}
	if len(resp.Answers) != 1 {
		return ExitError, runtimeErrorf("provider returned %d answers, expected 1", len(resp.Answers))
	}
	ans := resp.Answers[0]
	if ans.Refused {
		if opts.JSON {
			_ = writeJSONLine(a.Stdout, BoxOutputJSON{
				Confidence: ans.Confidence,
				Refused:    true,
				Model:      resp.Model,
				Usage:      extractUsage(resp.UsageMetadata),
			})
		} else {
			fmt.Fprintln(a.Stderr, "decide: model refused to answer")
		}
		return ExitRefused, nil
	}
	if ans.Box == nil {
		return ExitError, runtimeErrorf("provider returned non-box answer")
	}

	if opts.JSON {
		out := BoxOutputJSON{
			Box:        ans.Box,
			Confidence: ans.Confidence,
			Model:      resp.Model,
			Usage:      extractUsage(resp.UsageMetadata),
		}
		if err := writeJSONLine(a.Stdout, out); err != nil {
			return ExitError, runtimeErrorf("write output: %v", err)
		}
	} else {
		fmt.Fprintf(a.Stdout, "%s %s %s %s\n", ans.Box.Top, ans.Box.Bottom, ans.Box.Left, ans.Box.Right)
	}
	return ExitOK, nil
}

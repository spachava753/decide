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
	var (
		all      bool
		maxBoxes int
		count    bool
		showHelp bool
	)

	fs := pflag.NewFlagSet("box", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	extraHeaders, extraMedia := bindCommonFlags(fs, &opts)
	fs.BoolVarP(&all, "all", "a", false, "Locate every instance (boxes question)")
	fs.IntVar(&maxBoxes, "max", 0, "With --all: most instances to locate (default: provider's)")
	fs.BoolVar(&count, "count", false, "With --all: print only the number of instances")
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
		return ExitUsage, usageErrorf("box requires an image via --media")
	}
	if !all && (fs.Changed("max") || count) {
		return ExitUsage, usageErrorf("--max and --count require --all")
	}
	if fs.Changed("max") && maxBoxes < 1 {
		return ExitUsage, usageErrorf("--max must be at least 1")
	}
	if count && opts.JSON {
		return ExitUsage, usageErrorf("cannot combine --count and --json (JSON output includes the count)")
	}
	if opts.isBatch() {
		return ExitUsage, usageErrorf("box does not support --lines or --ndjson")
	}

	q := classifier.Question{Name: "box", Instructions: instruction, Box: &classifier.Box{}}
	if all {
		q = classifier.Question{Name: "boxes", Instructions: instruction, Boxes: &classifier.Boxes{}}
		if fs.Changed("max") {
			m := maxBoxes
			q.Boxes.Max = &m
		}
	}
	questions := []classifier.Question{q}

	input, err := a.loadSingleInput(opts)
	if err != nil {
		return ExitUsage, err
	}
	ec, err := a.resolveClient(ctx, opts, questions)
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

	if all {
		if ans.Boxes == nil {
			return ExitError, runtimeErrorf("provider returned non-boxes answer")
		}
		n := len(ans.Boxes.Boxes)
		if ans.Boxes.Count != nil {
			n = *ans.Boxes.Count
		}
		switch {
		case opts.JSON:
			out := BoxOutputJSON{
				Boxes:      boxesOrEmpty(ans.Boxes.Boxes),
				Count:      &n,
				AtLeast:    ans.Boxes.AtLeast,
				Presence:   ans.Boxes.Presence,
				Confidence: ans.Confidence,
				Model:      resp.Model,
				Usage:      extractUsage(resp.UsageMetadata),
			}
			if err := writeJSONLine(a.Stdout, out); err != nil {
				return ExitError, runtimeErrorf("write output: %v", err)
			}
		case count:
			fmt.Fprintln(a.Stdout, formatCount(n, ans.Boxes.AtLeast))
		default:
			for _, b := range ans.Boxes.Boxes {
				if b.Region != nil {
					fmt.Fprintln(a.Stdout, formatRegion(*b.Region))
				}
			}
		}
		if n == 0 {
			return ExitFalse, nil
		}
		return ExitOK, nil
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
	} else if ans.Box.Region != nil {
		fmt.Fprintln(a.Stdout, formatRegion(*ans.Box.Region))
	} else {
		fmt.Fprintln(a.Stderr, "decide: object not found")
	}
	if ans.Box.Region == nil {
		return ExitFalse, nil
	}
	return ExitOK, nil
}

func formatRegion(r classifier.Region) string {
	return fmt.Sprintf("%s %s %s %s", r.Top, r.Bottom, r.Left, r.Right)
}

// formatCount prints n, with a trailing "+" when the provider filled every
// slot and the image may contain more.
func formatCount(n int, atLeast *bool) string {
	if atLeast != nil && *atLeast {
		return fmt.Sprintf("%d+", n)
	}
	return fmt.Sprint(n)
}

func boxesOrEmpty(b []classifier.BoxAnswer) *[]classifier.BoxAnswer {
	if b == nil {
		b = []classifier.BoxAnswer{}
	}
	return &b
}

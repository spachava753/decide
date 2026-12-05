package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spachava753/gai/x/classifier"
	"github.com/spf13/pflag"
)

func (a *App) runSpans(ctx context.Context, opts CommonOpts, args []string) (int, error) {
	var (
		name     string
		maxSpans int
		showHelp bool
	)

	fs := pflag.NewFlagSet("spans", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	extraHeaders, extraMedia := bindCommonFlags(fs, &opts)
	fs.StringVar(&name, "name", "spans", "Question name")
	fs.IntVar(&maxSpans, "max", 0, "Most passages to return (Liquid only; default: provider's)")
	fs.BoolVarP(&showHelp, "help", "h", false, "Show help")

	if err := fs.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide spans --help' for usage.", err)
	}
	if showHelp {
		fmt.Fprint(a.Stdout, spansHelp())
		return ExitOK, nil
	}
	finalizeCommonFlags(fs, &opts, extraHeaders, extraMedia)

	name = strings.TrimSpace(name)
	if name == "" {
		return ExitUsage, usageErrorf("--name must not be empty")
	}
	instruction := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if instruction == "" {
		return ExitUsage, usageErrorf("spans requires instructions describing what to find\nRun 'decide spans --help' for usage.")
	}
	q := classifier.Question{Name: name, Instructions: instruction, Spans: &classifier.Spans{}}
	if fs.Changed("max") {
		if maxSpans < 1 {
			return ExitUsage, usageErrorf("--max must be at least 1")
		}
		m := maxSpans
		q.Spans.Max = &m
	}
	questions := []classifier.Question{q}

	if opts.isBatch() {
		return a.runSpansBatch(ctx, opts, questions)
	}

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
			_ = writeJSONLine(a.Stdout, SpansOutputJSON{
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
	if ans.Spans == nil {
		return ExitError, runtimeErrorf("provider returned %s answer for a spans question", answerKind(ans))
	}
	if opts.JSON {
		if err := writeJSONLine(a.Stdout, spansOutput(ans, resp)); err != nil {
			return ExitError, runtimeErrorf("write output: %v", err)
		}
	} else {
		for _, sp := range ans.Spans.Spans {
			fmt.Fprintf(a.Stdout, "%d\t%d\t%s\n", sp.Start, sp.End, escapeField(sp.Text))
		}
	}
	if len(ans.Spans.Spans) == 0 {
		return ExitFalse, nil
	}
	return ExitOK, nil
}

func spansOutput(ans classifier.Answer, resp classifier.Response) SpansOutputJSON {
	n := len(ans.Spans.Spans)
	if ans.Spans.Count != nil {
		n = *ans.Spans.Count
	}
	return SpansOutputJSON{
		Matches:    matchesOrEmpty(ans.Spans.Spans),
		Count:      &n,
		AtLeast:    ans.Spans.AtLeast,
		Presence:   ans.Spans.Presence,
		Confidence: ans.Confidence,
		Model:      resp.Model,
		Usage:      extractUsage(resp.UsageMetadata),
	}
}

func (a *App) runSpansBatch(ctx context.Context, opts CommonOpts, questions []classifier.Question) (int, error) {
	ec, err := a.resolveClient(ctx, opts, questions)
	if err != nil {
		return ExitUsage, err
	}
	sharedMedia, err := a.loadMediaFiles(opts.Media)
	if err != nil {
		return ExitUsage, err
	}
	rc, err := a.openBatchReader(opts)
	if err != nil {
		return ExitUsage, err
	}
	defer rc.Close()

	reader := newBatchReader(rc, opts, sharedMedia)
	hadErr, hadRefusal, err := runBatch(ctx, ec, reader, questions, opts.Concurrency, opts.ContinueOnError, func(o batchOutcome) error {
		idx := o.item.Index
		lineNum := o.item.LineNum
		if o.err != nil {
			if opts.JSON {
				out := SpansOutputJSON{Index: &idx, Error: formatError(o.err)}
				if opts.IncludeInput {
					out.Input = o.item.Record
				}
				return writeJSONLine(a.Stdout, out)
			}
			fmt.Fprintf(a.Stderr, "decide: line %d: %s\n", lineNum, formatError(o.err))
			return nil
		}
		if len(o.resp.Answers) != 1 {
			return runtimeErrorf("line %d: provider returned %d answers, expected 1", lineNum, len(o.resp.Answers))
		}
		ans := o.resp.Answers[0]
		if ans.Refused {
			if opts.JSON {
				out := SpansOutputJSON{
					Index:      &idx,
					Confidence: ans.Confidence,
					Refused:    true,
					Model:      o.resp.Model,
					Usage:      extractUsage(o.resp.UsageMetadata),
				}
				if opts.IncludeInput {
					out.Input = o.item.Record
				}
				return writeJSONLine(a.Stdout, out)
			}
			fmt.Fprintln(a.Stdout, "REFUSED")
			return nil
		}
		if ans.Spans == nil {
			return runtimeErrorf("line %d: provider returned %s answer for a spans question", lineNum, answerKind(ans))
		}
		if opts.JSON {
			out := spansOutput(ans, o.resp)
			out.Index = &idx
			if opts.IncludeInput {
				out.Input = o.item.Record
			}
			return writeJSONLine(a.Stdout, out)
		}
		fmt.Fprintln(a.Stdout, formatSpanTexts(ans.Spans.Spans))
		return nil
	})
	if err != nil {
		return classifyErrorCode(err), err
	}
	if hadErr {
		return ExitError, nil
	}
	if hadRefusal {
		return ExitRefused, nil
	}
	return ExitOK, nil
}

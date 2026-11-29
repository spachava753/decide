package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spachava753/gai/x/classifier"
	"github.com/spf13/pflag"
)

func (a *App) runChoose(ctx context.Context, opts CommonOpts, args []string) (int, error) {
	var (
		optionFlags []string
		optionsCSV  string
		showHelp    bool
	)

	fs := pflag.NewFlagSet("choose", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	extraHeaders, extraMedia := bindCommonFlags(fs, &opts)
	fs.StringArrayVarP(&optionFlags, "option", "o", nil, "Option 'value' or 'value=description' (repeatable)")
	fs.StringVar(&optionsCSV, "options", "", "Comma-separated option values (shorthand for -o)")
	fs.BoolVarP(&showHelp, "help", "h", false, "Show help")

	if err := fs.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide choose --help' for usage.", err)
	}
	if showHelp {
		fmt.Fprint(a.Stdout, chooseHelp())
		return ExitOK, nil
	}
	finalizeCommonFlags(fs, &opts, extraHeaders, extraMedia)

	options, err := parseChoiceOptions(optionFlags, optionsCSV)
	if err != nil {
		return ExitUsage, err
	}

	instruction := strings.TrimSpace(strings.Join(fs.Args(), " "))
	q := classifier.Question{
		Name:   "choice",
		Choice: &classifier.Choice{Options: options},
	}
	if instruction != "" {
		q.Instructions = instruction
	}
	questions := []classifier.Question{q}

	if opts.isBatch() {
		return a.runChooseBatch(ctx, opts, questions)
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
			_ = writeJSONLine(a.Stdout, ChooseOutputJSON{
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
	if ans.Choice == nil {
		return ExitError, runtimeErrorf("provider returned non-choice answer")
	}

	if opts.JSON {
		val := ans.Choice.Value
		out := ChooseOutputJSON{
			Answer:        &val,
			Probabilities: ans.Choice.Probabilities,
			Confidence:    ans.Confidence,
			Model:         resp.Model,
			Usage:         extractUsage(resp.UsageMetadata),
		}
		if err := writeJSONLine(a.Stdout, out); err != nil {
			return ExitError, runtimeErrorf("write output: %v", err)
		}
	} else {
		fmt.Fprintln(a.Stdout, formatClassifierValue(ans.Choice.Value))
	}
	return ExitOK, nil
}

func (a *App) runChooseBatch(ctx context.Context, opts CommonOpts, questions []classifier.Question) (int, error) {
	rc, err := a.openBatchReader(opts)
	if err != nil {
		return ExitUsage, err
	}
	defer rc.Close()

	sharedMedia, err := a.loadMediaFiles(opts.Media)
	if err != nil {
		return ExitUsage, err
	}
	items, err := readBatchItems(rc, opts, sharedMedia)
	if err != nil {
		return ExitUsage, err
	}
	ec, err := a.resolveClient(opts, questions)
	if err != nil {
		return ExitUsage, err
	}

	hadErr, hadRefusal, err := runBatch(ctx, ec, items, questions, opts.Concurrency, opts.ContinueOnError, func(o batchOutcome) error {
		idx := o.item.Index
		if o.err != nil {
			if opts.JSON {
				out := ChooseOutputJSON{Index: &idx, Error: formatError(o.err)}
				if opts.IncludeInput {
					out.Input = o.item.Record
				}
				return writeJSONLine(a.Stdout, out)
			}
			fmt.Fprintf(a.Stderr, "decide: line %d: %s\n", idx+1, formatError(o.err))
			return nil
		}
		if len(o.resp.Answers) != 1 {
			return runtimeErrorf("line %d: provider returned %d answers, expected 1", idx+1, len(o.resp.Answers))
		}
		ans := o.resp.Answers[0]
		if ans.Refused {
			if opts.JSON {
				out := ChooseOutputJSON{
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
		if ans.Choice == nil {
			return runtimeErrorf("line %d: provider returned non-choice answer", idx+1)
		}
		if opts.JSON {
			val := ans.Choice.Value
			out := ChooseOutputJSON{
				Index:         &idx,
				Answer:        &val,
				Probabilities: ans.Choice.Probabilities,
				Confidence:    ans.Confidence,
				Model:         o.resp.Model,
				Usage:         extractUsage(o.resp.UsageMetadata),
			}
			if opts.IncludeInput {
				out.Input = o.item.Record
			}
			return writeJSONLine(a.Stdout, out)
		}
		fmt.Fprintln(a.Stdout, formatClassifierValue(ans.Choice.Value))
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

func parseChoiceOptions(optionFlags []string, optionsCSV string) ([]classifier.ChoiceOption, error) {
	var options []classifier.ChoiceOption
	if optionsCSV != "" {
		for _, raw := range strings.Split(optionsCSV, ",") {
			v := strings.TrimSpace(raw)
			if v == "" {
				return nil, usageErrorf("--options contains an empty value")
			}
			options = append(options, classifier.ChoiceOption{Value: classifier.StringValue(v)})
		}
	}
	for _, raw := range optionFlags {
		val, desc := splitNameDesc(raw)
		if val == "" {
			return nil, usageErrorf("--option value must not be empty")
		}
		options = append(options, classifier.ChoiceOption{
			Value:       classifier.StringValue(val),
			Description: desc,
		})
	}
	if len(options) < 2 {
		return nil, usageErrorf("choose requires at least 2 options via -o/--option or --options")
	}
	seen := make(map[string]bool, len(options))
	for _, opt := range options {
		v := formatClassifierValue(opt.Value)
		if seen[v] {
			return nil, usageErrorf("duplicate option %q", v)
		}
		seen[v] = true
	}
	return options, nil
}

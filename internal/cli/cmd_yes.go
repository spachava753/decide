package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"strings"

	"github.com/spachava753/gai/x/classifier"
	"github.com/spf13/pflag"
)

func (a *App) runYes(ctx context.Context, opts CommonOpts, args []string) (int, error) {
	var (
		thresholdStr string
		trueCrit     string
		falseCrit    string
		quiet        bool
		showProb     bool
		filter       bool
		showHelp     bool
	)

	fs := pflag.NewFlagSet("yes", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	extraHeaders, extraMedia := bindCommonFlags(fs, &opts)
	fs.StringVarP(&thresholdStr, "threshold", "t", "0.5", "Probability threshold in [0, 1] for yes")
	fs.StringVar(&trueCrit, "true", "", "Criteria describing when the answer is yes")
	fs.StringVar(&falseCrit, "false", "", "Criteria describing when the answer is no")
	fs.BoolVarP(&quiet, "quiet", "q", false, "Suppress stdout; signal yes/no via exit code only")
	fs.BoolVar(&showProb, "prob", false, "Print the probability number instead of yes/no")
	fs.BoolVar(&filter, "filter", false, "In --lines/--ndjson mode, output only items answered yes")
	fs.BoolVarP(&showHelp, "help", "h", false, "Show help")

	if err := fs.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide yes --help' for usage.", err)
	}
	if showHelp {
		fmt.Fprint(a.Stdout, yesHelp())
		return ExitOK, nil
	}
	finalizeCommonFlags(fs, &opts, extraHeaders, extraMedia)

	if filter && !opts.isBatch() {
		return ExitUsage, usageErrorf("--filter requires --lines or --ndjson")
	}
	if filter && showProb {
		return ExitUsage, usageErrorf("cannot combine --filter and --prob")
	}
	if quiet && opts.isBatch() {
		return ExitUsage, usageErrorf("cannot combine --quiet with --lines or --ndjson")
	}
	if quiet && opts.JSON {
		return ExitUsage, usageErrorf("cannot combine --quiet and --json")
	}
	if quiet && showProb {
		return ExitUsage, usageErrorf("cannot combine --quiet and --prob")
	}

	threshold, thresholdNum, err := parseExactProbability(thresholdStr)
	if err != nil {
		return ExitUsage, usageErrorf("invalid --threshold: %v", err)
	}

	instruction := strings.TrimSpace(strings.Join(fs.Args(), " "))
	var criteria *classifier.PredicateCriteria
	if trueCrit != "" || falseCrit != "" {
		criteria = &classifier.PredicateCriteria{}
		if trueCrit != "" {
			criteria.True = trueCrit
		}
		if falseCrit != "" {
			criteria.False = falseCrit
		}
	}
	if instruction == "" && criteria == nil {
		return ExitUsage, usageErrorf("yes requires a question or --true/--false criteria\nRun 'decide yes --help' for usage.")
	}

	q := classifier.Question{
		Name:      "answer",
		Predicate: &classifier.Predicate{Criteria: criteria},
	}
	if instruction != "" {
		q.Instructions = instruction
	}
	questions := []classifier.Question{q}

	if opts.isBatch() {
		return a.runYesBatch(ctx, opts, questions, threshold, thresholdNum, quiet, showProb, filter)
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
			out := YesOutputJSON{
				Threshold:  &thresholdNum,
				Confidence: ans.Confidence,
				Refused:    true,
				Model:      resp.Model,
				Usage:      extractUsage(resp.UsageMetadata),
			}
			_ = writeJSONLine(a.Stdout, out)
		} else {
			fmt.Fprintln(a.Stderr, "decide: model refused to answer")
		}
		return ExitRefused, nil
	}
	if ans.Predicate == nil {
		return ExitError, runtimeErrorf("provider returned non-predicate answer")
	}

	isYes, err := compareProbability(ans.Predicate.Probability, threshold)
	if err != nil {
		return ExitError, runtimeErrorf("%v", err)
	}

	label := "no"
	exitCode := ExitFalse
	if isYes {
		label = "yes"
		exitCode = ExitOK
	}

	if opts.JSON {
		prob := ans.Predicate.Probability
		out := YesOutputJSON{
			Answer:      label,
			Yes:         &isYes,
			Probability: &prob,
			Threshold:   &thresholdNum,
			Confidence:  ans.Confidence,
			Model:       resp.Model,
			Usage:       extractUsage(resp.UsageMetadata),
		}
		if err := writeJSONLine(a.Stdout, out); err != nil {
			return ExitError, runtimeErrorf("write output: %v", err)
		}
	} else if !quiet {
		if showProb {
			fmt.Fprintln(a.Stdout, ans.Predicate.Probability)
		} else {
			fmt.Fprintln(a.Stdout, label)
		}
	}
	return exitCode, nil
}

func (a *App) runYesBatch(
	ctx context.Context,
	opts CommonOpts,
	questions []classifier.Question,
	threshold *big.Rat,
	thresholdNum json.Number,
	quiet bool,
	showProb bool,
	filter bool,
) (int, error) {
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
				out := YesOutputJSON{Index: &idx, Error: formatError(o.err)}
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
			if filter {
				fmt.Fprintf(a.Stderr, "decide: line %d: model refused to answer\n", lineNum)
				return nil
			}
			if opts.JSON {
				out := YesOutputJSON{
					Index:      &idx,
					Threshold:  &thresholdNum,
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
			if !quiet {
				fmt.Fprintln(a.Stdout, "REFUSED")
			}
			return nil
		}
		if ans.Predicate == nil {
			return runtimeErrorf("line %d: provider returned non-predicate answer", lineNum)
		}
		isYes, cmpErr := compareProbability(ans.Predicate.Probability, threshold)
		if cmpErr != nil {
			return runtimeErrorf("line %d: %v", lineNum, cmpErr)
		}
		if filter {
			if !isYes {
				return nil
			}
			if opts.JSON {
				prob := ans.Predicate.Probability
				out := YesOutputJSON{
					Index:       &idx,
					Input:       o.item.Record,
					Answer:      "yes",
					Yes:         &isYes,
					Probability: &prob,
					Threshold:   &thresholdNum,
					Confidence:  ans.Confidence,
					Model:       o.resp.Model,
					Usage:       extractUsage(o.resp.UsageMetadata),
				}
				return writeJSONLine(a.Stdout, out)
			}
			if !quiet {
				fmt.Fprintln(a.Stdout, o.item.RawLine)
			}
			return nil
		}

		label := "no"
		if isYes {
			label = "yes"
		}
		if opts.JSON {
			prob := ans.Predicate.Probability
			out := YesOutputJSON{
				Index:       &idx,
				Answer:      label,
				Yes:         &isYes,
				Probability: &prob,
				Threshold:   &thresholdNum,
				Confidence:  ans.Confidence,
				Model:       o.resp.Model,
				Usage:       extractUsage(o.resp.UsageMetadata),
			}
			if opts.IncludeInput {
				out.Input = o.item.Record
			}
			return writeJSONLine(a.Stdout, out)
		}
		if !quiet {
			if showProb {
				fmt.Fprintln(a.Stdout, ans.Predicate.Probability)
			} else {
				fmt.Fprintln(a.Stdout, label)
			}
		}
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

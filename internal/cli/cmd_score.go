package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spachava753/gai/x/classifier"
	"github.com/spf13/pflag"
)

func (a *App) runScore(ctx context.Context, opts CommonOpts, args []string) (int, error) {
	var (
		levelFlags []string
		levelsCSV  string
		showHelp   bool
	)

	fs := pflag.NewFlagSet("score", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	extraHeaders, extraMedia := bindCommonFlags(fs, &opts)
	fs.StringArrayVarP(&levelFlags, "level", "l", nil, "Ordered level 'label' or 'label=description' from lowest to highest (repeatable)")
	fs.StringVar(&levelsCSV, "levels", "", "Comma-separated ordered level labels (shorthand for -l)")
	fs.BoolVarP(&showHelp, "help", "h", false, "Show help")

	if err := fs.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide score --help' for usage.", err)
	}
	if showHelp {
		fmt.Fprint(a.Stdout, scoreHelp())
		return ExitOK, nil
	}
	finalizeCommonFlags(fs, &opts, extraHeaders, extraMedia)

	levels, err := parseScoreLevels(levelFlags, levelsCSV)
	if err != nil {
		return ExitUsage, err
	}

	instruction := strings.TrimSpace(strings.Join(fs.Args(), " "))
	q := classifier.Question{
		Name:  "score",
		Score: &classifier.Score{Levels: levels},
	}
	if instruction != "" {
		q.Instructions = instruction
	}
	questions := []classifier.Question{q}

	if opts.isBatch() {
		return a.runScoreBatch(ctx, opts, questions, levels)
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
			_ = writeJSONLine(a.Stdout, ScoreOutputJSON{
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
	if ans.Score == nil {
		return ExitError, runtimeErrorf("provider returned non-score answer")
	}

	if opts.JSON {
		sc := ans.Score.Score
		out := ScoreOutputJSON{
			Score:      &sc,
			Levels:     scoreLevelProbs(levels, ans.Score.Probabilities),
			Confidence: ans.Confidence,
			Model:      resp.Model,
			Usage:      extractUsage(resp.UsageMetadata),
		}
		if err := writeJSONLine(a.Stdout, out); err != nil {
			return ExitError, runtimeErrorf("write output: %v", err)
		}
	} else {
		fmt.Fprintln(a.Stdout, ans.Score.Score)
	}
	return ExitOK, nil
}

func (a *App) runScoreBatch(ctx context.Context, opts CommonOpts, questions []classifier.Question, levels []classifier.ScoreLevel) (int, error) {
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
				out := ScoreOutputJSON{Index: &idx, Error: formatError(o.err)}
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
				out := ScoreOutputJSON{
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
		if ans.Score == nil {
			return runtimeErrorf("line %d: provider returned non-score answer", idx+1)
		}
		if opts.JSON {
			sc := ans.Score.Score
			out := ScoreOutputJSON{
				Index:      &idx,
				Score:      &sc,
				Levels:     scoreLevelProbs(levels, ans.Score.Probabilities),
				Confidence: ans.Confidence,
				Model:      o.resp.Model,
				Usage:      extractUsage(o.resp.UsageMetadata),
			}
			if opts.IncludeInput {
				out.Input = o.item.Record
			}
			return writeJSONLine(a.Stdout, out)
		}
		fmt.Fprintln(a.Stdout, ans.Score.Score)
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

func parseScoreLevels(levelFlags []string, levelsCSV string) ([]classifier.ScoreLevel, error) {
	var levels []classifier.ScoreLevel
	if levelsCSV != "" {
		for _, raw := range strings.Split(levelsCSV, ",") {
			label := strings.TrimSpace(raw)
			if label == "" {
				return nil, usageErrorf("--levels contains an empty label")
			}
			levels = append(levels, classifier.ScoreLevel{Label: label})
		}
	}
	for _, raw := range levelFlags {
		label, desc := splitNameDesc(raw)
		if strings.TrimSpace(label) == "" {
			return nil, usageErrorf("--level label must not be empty")
		}
		levels = append(levels, classifier.ScoreLevel{
			Label:       label,
			Description: desc,
		})
	}
	if len(levels) < 2 {
		return nil, usageErrorf("score requires at least 2 levels via -l/--level or --levels")
	}
	return levels, nil
}

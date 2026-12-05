package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spachava753/gai/x/classifier"
	"github.com/spf13/pflag"
)

func (a *App) runForecast(ctx context.Context, opts CommonOpts, args []string) (int, error) {
	var (
		name          string
		minStr        string
		maxStr        string
		stepStr       string
		scale         string
		nullThreshold string
		horizon       int
		interval      string
		showHelp      bool
	)

	fs := pflag.NewFlagSet("forecast", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	extraHeaders, extraMedia := bindCommonFlags(fs, &opts)
	fs.StringVar(&name, "name", "forecast", "Field name")
	fs.StringVar(&minStr, "min", "", "Lower bound (number or YYYY-MM-DD, required)")
	fs.StringVar(&maxStr, "max", "", "Upper bound (number or YYYY-MM-DD, required)")
	fs.StringVar(&stepStr, "step", "", "Grid step (positive number, 'month', or 'year')")
	fs.StringVar(&scale, "scale", "", "Grid scale: linear or log")
	fs.StringVar(&nullThreshold, "null-threshold", "", "Absence probability threshold in (0, 1]")
	fs.IntVar(&horizon, "horizon", 0, "Number of forecast steps, 1-64 (required)")
	fs.StringVar(&interval, "interval", "", "Step interval: step, minute, hour, day, week, month, quarter, year (required)")
	fs.BoolVarP(&showHelp, "help", "h", false, "Show help")

	if err := fs.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide forecast --help' for usage.", err)
	}
	if showHelp {
		fmt.Fprint(a.Stdout, forecastHelp())
		return ExitOK, nil
	}
	finalizeCommonFlags(fs, &opts, extraHeaders, extraMedia)

	name = strings.TrimSpace(name)
	if name == "" {
		return ExitUsage, usageErrorf("--name must not be empty")
	}

	est, err := buildEstimateSpec(minStr, maxStr, stepStr, scale, nullThreshold)
	if err != nil {
		return ExitUsage, err
	}
	if horizon < 1 || horizon > 64 {
		return ExitUsage, usageErrorf("--horizon must be between 1 and 64")
	}
	interval = strings.TrimSpace(interval)
	if !slices.Contains([]string{"step", "minute", "hour", "day", "week", "month", "quarter", "year"}, interval) {
		return ExitUsage, usageErrorf("invalid --interval %q (supported: step, minute, hour, day, week, month, quarter, year)", interval)
	}

	instruction := strings.TrimSpace(strings.Join(fs.Args(), " "))
	q := classifier.Question{
		Name: name,
		Forecast: &classifier.Forecast{
			Estimate: est,
			Horizon:  horizon,
			Interval: interval,
		},
	}
	if instruction != "" {
		q.Instructions = instruction
	}
	questions := []classifier.Question{q}

	if opts.isBatch() {
		return a.runForecastBatch(ctx, opts, questions)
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
			_ = writeJSONLine(a.Stdout, ForecastOutputJSON{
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
	if ans.Forecast == nil {
		return ExitError, runtimeErrorf("provider returned non-forecast answer")
	}

	if opts.JSON {
		out := ForecastOutputJSON{
			Value:           ptrAny(ans.Forecast.Value),
			NullProbability: ans.Forecast.NullProbability,
			Steps:           ans.Forecast.Steps,
			Confidence:      ans.Confidence,
			Model:           resp.Model,
			Usage:           extractUsage(resp.UsageMetadata),
		}
		if err := writeJSONLine(a.Stdout, out); err != nil {
			return ExitError, runtimeErrorf("write output: %v", err)
		}
	} else {
		for _, step := range ans.Forecast.Steps {
			fmt.Fprintln(a.Stdout, formatScalarAny(step.Value))
		}
	}
	return ExitOK, nil
}

func (a *App) runForecastBatch(ctx context.Context, opts CommonOpts, questions []classifier.Question) (int, error) {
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
				out := ForecastOutputJSON{Index: &idx, Error: formatError(o.err)}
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
				out := ForecastOutputJSON{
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
		if ans.Forecast == nil {
			return runtimeErrorf("line %d: provider returned non-forecast answer", lineNum)
		}
		if opts.JSON {
			out := ForecastOutputJSON{
				Index:           &idx,
				Value:           ptrAny(ans.Forecast.Value),
				NullProbability: ans.Forecast.NullProbability,
				Steps:           ans.Forecast.Steps,
				Confidence:      ans.Confidence,
				Model:           o.resp.Model,
				Usage:           extractUsage(o.resp.UsageMetadata),
			}
			if opts.IncludeInput {
				out.Input = o.item.Record
			}
			return writeJSONLine(a.Stdout, out)
		}
		parts := make([]string, len(ans.Forecast.Steps))
		for i, step := range ans.Forecast.Steps {
			parts[i] = formatScalarAny(step.Value)
		}
		fmt.Fprintln(a.Stdout, strings.Join(parts, "\t"))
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

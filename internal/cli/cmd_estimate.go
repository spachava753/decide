package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spachava753/gai/x/classifier"
	"github.com/spf13/pflag"
)

func (a *App) runEstimate(ctx context.Context, opts CommonOpts, args []string) (int, error) {
	var (
		name          string
		minStr        string
		maxStr        string
		stepStr       string
		scale         string
		nullThreshold string
		showHelp      bool
	)

	fs := pflag.NewFlagSet("estimate", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	extraHeaders, extraMedia := bindCommonFlags(fs, &opts)
	fs.StringVar(&name, "name", "estimate", "Field name")
	fs.StringVar(&minStr, "min", "", "Lower bound (number or YYYY-MM-DD, required)")
	fs.StringVar(&maxStr, "max", "", "Upper bound (number or YYYY-MM-DD, required)")
	fs.StringVar(&stepStr, "step", "", "Grid step (positive number, 'month', or 'year')")
	fs.StringVar(&scale, "scale", "", "Grid scale: linear or log")
	fs.StringVar(&nullThreshold, "null-threshold", "", "Absence probability threshold in (0, 1]")
	fs.BoolVarP(&showHelp, "help", "h", false, "Show help")

	if err := fs.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide estimate --help' for usage.", err)
	}
	if showHelp {
		fmt.Fprint(a.Stdout, estimateHelp())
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

	instruction := strings.TrimSpace(strings.Join(fs.Args(), " "))
	q := classifier.Question{
		Name:     name,
		Estimate: &est,
	}
	if instruction != "" {
		q.Instructions = instruction
	}
	questions := []classifier.Question{q}

	if opts.isBatch() {
		return a.runEstimateBatch(ctx, opts, questions)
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
			_ = writeJSONLine(a.Stdout, EstimateOutputJSON{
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
	if ans.Estimate == nil {
		return ExitError, runtimeErrorf("provider returned non-estimate answer")
	}

	if opts.JSON {
		conf := ans.Confidence
		if conf == nil {
			conf = ans.Estimate.Confidence
		}
		out := EstimateOutputJSON{
			Value:            ptrAny(ans.Estimate.Value),
			Mean:             ans.Estimate.Mean,
			Median:           ans.Estimate.Median,
			P10:              ans.Estimate.P10,
			P90:              ans.Estimate.P90,
			BelowProbability: ans.Estimate.BelowProbability,
			AboveProbability: ans.Estimate.AboveProbability,
			NullProbability:  ans.Estimate.NullProbability,
			Quantiles:        ans.Estimate.Quantiles,
			Confidence:       conf,
			Model:            resp.Model,
			Usage:            extractUsage(resp.UsageMetadata),
		}
		if err := writeJSONLine(a.Stdout, out); err != nil {
			return ExitError, runtimeErrorf("write output: %v", err)
		}
	} else if ans.Estimate.Value != nil {
		fmt.Fprintln(a.Stdout, formatScalarAny(ans.Estimate.Value))
	}
	return ExitOK, nil
}

func (a *App) runEstimateBatch(ctx context.Context, opts CommonOpts, questions []classifier.Question) (int, error) {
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
				out := EstimateOutputJSON{Index: &idx, Error: formatError(o.err)}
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
				out := EstimateOutputJSON{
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
		if ans.Estimate == nil {
			return runtimeErrorf("line %d: provider returned non-estimate answer", lineNum)
		}
		if opts.JSON {
			conf := ans.Confidence
			if conf == nil {
				conf = ans.Estimate.Confidence
			}
			out := EstimateOutputJSON{
				Index:            &idx,
				Value:            ptrAny(ans.Estimate.Value),
				Mean:             ans.Estimate.Mean,
				Median:           ans.Estimate.Median,
				P10:              ans.Estimate.P10,
				P90:              ans.Estimate.P90,
				BelowProbability: ans.Estimate.BelowProbability,
				AboveProbability: ans.Estimate.AboveProbability,
				NullProbability:  ans.Estimate.NullProbability,
				Quantiles:        ans.Estimate.Quantiles,
				Confidence:       conf,
				Model:            o.resp.Model,
				Usage:            extractUsage(o.resp.UsageMetadata),
			}
			if opts.IncludeInput {
				out.Input = o.item.Record
			}
			return writeJSONLine(a.Stdout, out)
		}
		fmt.Fprintln(a.Stdout, formatScalarAny(ans.Estimate.Value))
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

func buildEstimateSpec(minStr, maxStr, stepStr, scale, nullThreshold string) (classifier.Estimate, error) {
	if strings.TrimSpace(minStr) == "" || strings.TrimSpace(maxStr) == "" {
		return classifier.Estimate{}, usageErrorf("--min and --max are required")
	}
	minVal, err := parseBound(minStr)
	if err != nil {
		return classifier.Estimate{}, usageErrorf("--min: %v", err)
	}
	maxVal, err := parseBound(maxStr)
	if err != nil {
		return classifier.Estimate{}, usageErrorf("--max: %v", err)
	}
	scale = strings.TrimSpace(scale)
	if scale != "" && scale != "linear" && scale != "log" {
		return classifier.Estimate{}, usageErrorf("invalid --scale %q (supported: linear, log)", scale)
	}

	var dateGrid bool
	switch low := minVal.(type) {
	case json.Number:
		high, ok := maxVal.(json.Number)
		if !ok {
			return classifier.Estimate{}, usageErrorf("--min and --max must both be numbers or both be YYYY-MM-DD dates")
		}
		l, _, lerr := parseExactNumber(low.String())
		h, _, herr := parseExactNumber(high.String())
		if lerr != nil || herr != nil || l.Cmp(h) >= 0 {
			return classifier.Estimate{}, usageErrorf("--min must be less than --max")
		}
		if scale == "log" && l.Sign() <= 0 {
			return classifier.Estimate{}, usageErrorf("--scale log requires positive --min")
		}
	case string:
		dateGrid = true
		high, ok := maxVal.(string)
		if !ok {
			return classifier.Estimate{}, usageErrorf("--min and --max must both be numbers or both be YYYY-MM-DD dates")
		}
		l, lerr := time.Parse(time.DateOnly, low)
		h, herr := time.Parse(time.DateOnly, high)
		if lerr != nil || herr != nil || !l.Before(h) {
			return classifier.Estimate{}, usageErrorf("--min date must be before --max date")
		}
	}

	stepVal, err := parseStep(stepStr)
	if err != nil {
		return classifier.Estimate{}, usageErrorf("--step: %v", err)
	}
	if stepVal != nil {
		switch st := stepVal.(type) {
		case json.Number:
			n, _, serr := parseExactNumber(st.String())
			if serr != nil || n.Sign() <= 0 {
				return classifier.Estimate{}, usageErrorf("--step must be a positive number")
			}
		case string:
			if !dateGrid || (st != "month" && st != "year") {
				return classifier.Estimate{}, usageErrorf("--step %q requires YYYY-MM-DD date bounds", st)
			}
		}
	}

	nt, err := parseNullThresholdFlag(nullThreshold)
	if err != nil {
		return classifier.Estimate{}, err
	}
	return classifier.Estimate{
		Min:           minVal,
		Max:           maxVal,
		Step:          stepVal,
		Scale:         scale,
		NullThreshold: nt,
	}, nil
}

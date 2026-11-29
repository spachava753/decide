package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spachava753/gai/x/classifier"
	"github.com/spf13/pflag"
)

func (a *App) runExtract(ctx context.Context, opts CommonOpts, args []string) (int, error) {
	var (
		name          string
		extractType   string
		itemsType     string
		unit          string
		integer       bool
		decimals      int
		nullThreshold string
		showHelp      bool
	)

	fs := pflag.NewFlagSet("extract", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	extraHeaders, extraMedia := bindCommonFlags(fs, &opts)
	fs.StringVar(&name, "name", "value", "Field name")
	fs.StringVarP(&extractType, "type", "T", "text", "Extraction type: text, number, date, time, datetime, duration, list")
	fs.StringVar(&itemsType, "items", "", "Element type for --type list: text, number, date")
	fs.StringVar(&unit, "unit", "", "Unit for numbers or durations (seconds, minutes, hours, days, weeks, months, years)")
	fs.BoolVar(&integer, "integer", false, "Request integral numbers or durations")
	fs.IntVar(&decimals, "decimals", -1, "Decimal places (0-6) for numbers, durations, or number lists")
	fs.StringVar(&nullThreshold, "null-threshold", "", "Absence probability threshold in (0, 1]")
	fs.BoolVarP(&showHelp, "help", "h", false, "Show help")

	if err := fs.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide extract --help' for usage.", err)
	}
	if showHelp {
		fmt.Fprint(a.Stdout, extractHelp())
		return ExitOK, nil
	}
	finalizeCommonFlags(fs, &opts, extraHeaders, extraMedia)

	name = strings.TrimSpace(name)
	if name == "" {
		return ExitUsage, usageErrorf("--name must not be empty")
	}

	nt, err := parseNullThresholdFlag(nullThreshold)
	if err != nil {
		return ExitUsage, err
	}
	ext := &classifier.Extraction{
		Type:          strings.TrimSpace(extractType),
		Items:         strings.TrimSpace(itemsType),
		Unit:          strings.TrimSpace(unit),
		Integer:       integer,
		NullThreshold: nt,
	}
	if fs.Changed("decimals") {
		d := decimals
		ext.Decimals = &d
	}
	if err := validateExtractionFlags(*ext); err != nil {
		return ExitUsage, err
	}

	instruction := strings.TrimSpace(strings.Join(fs.Args(), " "))
	q := classifier.Question{
		Name:       name,
		Extraction: ext,
	}
	if instruction != "" {
		q.Instructions = instruction
	}
	questions := []classifier.Question{q}

	if opts.isBatch() {
		return a.runExtractBatch(ctx, opts, questions)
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
			_ = writeJSONLine(a.Stdout, ExtractOutputJSON{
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
	if ans.Extraction == nil {
		return ExitError, runtimeErrorf("provider returned non-extraction answer")
	}

	if opts.JSON {
		out := ExtractOutputJSON{
			Value:           ptrAny(ans.Extraction.Value),
			Guess:           ans.Extraction.Guess,
			NullProbability: ans.Extraction.NullProbability,
			Span:            ans.Extraction.Span,
			Spans:           ans.Extraction.Spans,
			Confidence:      ans.Confidence,
			Model:           resp.Model,
			Usage:           extractUsage(resp.UsageMetadata),
		}
		if err := writeJSONLine(a.Stdout, out); err != nil {
			return ExitError, runtimeErrorf("write output: %v", err)
		}
	} else if ans.Extraction.Value != nil {
		fmt.Fprintln(a.Stdout, formatExtractionPlain(ans.Extraction.Value, false))
	}
	return ExitOK, nil
}

func (a *App) runExtractBatch(ctx context.Context, opts CommonOpts, questions []classifier.Question) (int, error) {
	ec, err := a.resolveClient(opts, questions)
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
				out := ExtractOutputJSON{Index: &idx, Error: formatError(o.err)}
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
				out := ExtractOutputJSON{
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
		if ans.Extraction == nil {
			return runtimeErrorf("line %d: provider returned non-extraction answer", lineNum)
		}
		if opts.JSON {
			out := ExtractOutputJSON{
				Index:           &idx,
				Value:           ptrAny(ans.Extraction.Value),
				Guess:           ans.Extraction.Guess,
				NullProbability: ans.Extraction.NullProbability,
				Span:            ans.Extraction.Span,
				Spans:           ans.Extraction.Spans,
				Confidence:      ans.Confidence,
				Model:           o.resp.Model,
				Usage:           extractUsage(o.resp.UsageMetadata),
			}
			if opts.IncludeInput {
				out.Input = o.item.Record
			}
			return writeJSONLine(a.Stdout, out)
		}
		fmt.Fprintln(a.Stdout, formatExtractionPlain(ans.Extraction.Value, true))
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

func validateExtractionFlags(e classifier.Extraction) error {
	if !slices.Contains([]string{"text", "number", "date", "time", "datetime", "duration", "list"}, e.Type) {
		return usageErrorf("invalid --type %q (supported: text, number, date, time, datetime, duration, list)", e.Type)
	}
	if e.Type == "list" {
		if !slices.Contains([]string{"text", "number", "date"}, e.Items) {
			return usageErrorf("--type list requires --items (text, number, or date)")
		}
	} else if e.Items != "" {
		return usageErrorf("--items is only valid with --type list")
	}
	if e.Integer && e.Type != "number" && e.Type != "duration" {
		return usageErrorf("--integer is only valid with --type number or duration")
	}
	if e.Decimals != nil {
		if *e.Decimals < 0 || *e.Decimals > 6 {
			return usageErrorf("--decimals must be between 0 and 6")
		}
		if e.Type != "number" && e.Type != "duration" && !(e.Type == "list" && e.Items == "number") {
			return usageErrorf("--decimals is only valid with number, duration, or number lists")
		}
	}
	if e.Type == "duration" && e.Unit != "" && !slices.Contains([]string{"seconds", "minutes", "hours", "days", "weeks", "months", "years"}, e.Unit) {
		return usageErrorf("invalid duration --unit %q (supported: seconds, minutes, hours, days, weeks, months, years)", e.Unit)
	}
	return nil
}

func parseNullThresholdFlag(raw string) (*json.Number, error) {
	if raw == "" {
		return nil, nil
	}
	r, num, err := parseExactProbability(raw)
	if err != nil || r.Sign() == 0 {
		return nil, usageErrorf("invalid --null-threshold %q: must be > 0 and <= 1", raw)
	}
	return &num, nil
}

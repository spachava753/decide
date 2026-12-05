package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"strings"

	"github.com/spachava753/gai/x/classifier"
	"github.com/spf13/pflag"
)

type askSpecKind int

const (
	askSpecFile askSpecKind = iota
	askSpecJSON
	askSpecYes
	askSpecChoose
	askSpecScore
	askSpecMulti
	askSpecSpans
)

type askSpec struct {
	kind askSpecKind
	raw  string
}

// orderedAskFlag records question specs in exact command-line order across
// --questions, --questions-json, --yes, --choose, and --score.
type orderedAskFlag struct {
	kind     askSpecKind
	typeName string
	dest     *[]askSpec
}

func (f *orderedAskFlag) String() string { return "" }
func (f *orderedAskFlag) Type() string   { return f.typeName }
func (f *orderedAskFlag) Set(val string) error {
	*f.dest = append(*f.dest, askSpec{kind: f.kind, raw: val})
	return nil
}

func (a *App) runAsk(ctx context.Context, opts CommonOpts, args []string) (int, error) {
	var (
		specs        []askSpec
		thresholdStr string
		showProb     bool
		showHelp     bool
	)

	fs := pflag.NewFlagSet("ask", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	extraHeaders, extraMedia := bindCommonFlags(fs, &opts)
	fs.VarP(&orderedAskFlag{kind: askSpecFile, typeName: "file", dest: &specs}, "questions", "Q", "JSON file of questions ([...] or {\"questions\":[...]})")
	fs.Var(&orderedAskFlag{kind: askSpecJSON, typeName: "json", dest: &specs}, "questions-json", "Inline JSON spec of questions")
	fs.Var(&orderedAskFlag{kind: askSpecYes, typeName: "name:instructions", dest: &specs}, "yes", "Predicate question 'name:instructions' (repeatable)")
	fs.Var(&orderedAskFlag{kind: askSpecChoose, typeName: "name:opts:instructions", dest: &specs}, "choose", "Choice question 'name:opt1,opt2,...:instructions' (repeatable)")
	fs.Var(&orderedAskFlag{kind: askSpecScore, typeName: "name:levels:instructions", dest: &specs}, "score", "Score question 'name:lvl1,lvl2,...:instructions' (repeatable)")
	fs.Var(&orderedAskFlag{kind: askSpecMulti, typeName: "name:opts:instructions", dest: &specs}, "multi", "Multi-choice question 'name:opt1,opt2,...:instructions' (repeatable)")
	fs.Var(&orderedAskFlag{kind: askSpecSpans, typeName: "name:instructions", dest: &specs}, "spans", "Spans question 'name:instructions' (repeatable)")
	fs.StringVarP(&thresholdStr, "threshold", "t", "0.5", "Probability threshold in [0, 1] for predicate answers")
	fs.BoolVar(&showProb, "prob", false, "In plain output, print raw probability for predicate answers")
	fs.BoolVarP(&showHelp, "help", "h", false, "Show help")

	if err := fs.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide ask --help' for usage.", err)
	}
	if showHelp {
		fmt.Fprint(a.Stdout, askHelp())
		return ExitOK, nil
	}
	finalizeCommonFlags(fs, &opts, extraHeaders, extraMedia)

	if len(fs.Args()) > 0 {
		return ExitUsage, usageErrorf("ask does not accept positional arguments (got %q); use --questions, --questions-json, --yes, --choose, --score, --multi, or --spans", strings.Join(fs.Args(), " "))
	}

	threshold, _, err := parseExactProbability(thresholdStr)
	if err != nil {
		return ExitUsage, usageErrorf("invalid --threshold: %v", err)
	}

	var questions []classifier.Question
	for _, spec := range specs {
		switch spec.kind {
		case askSpecFile:
			raw, err := a.ReadFile(spec.raw)
			if err != nil {
				return ExitUsage, usageErrorf("read --questions %q: %v", spec.raw, err)
			}
			qs, err := decodeQuestionsSpec(raw)
			if err != nil {
				return ExitUsage, usageErrorf("parse --questions %q: %v", spec.raw, err)
			}
			questions = append(questions, qs...)
		case askSpecJSON:
			qs, err := decodeQuestionsSpec([]byte(spec.raw))
			if err != nil {
				return ExitUsage, usageErrorf("parse --questions-json: %v", err)
			}
			questions = append(questions, qs...)
		case askSpecYes:
			q, err := parseInlineYes(spec.raw)
			if err != nil {
				return ExitUsage, err
			}
			questions = append(questions, q)
		case askSpecChoose:
			q, err := parseInlineChoose(spec.raw)
			if err != nil {
				return ExitUsage, err
			}
			questions = append(questions, q)
		case askSpecScore:
			q, err := parseInlineScore(spec.raw)
			if err != nil {
				return ExitUsage, err
			}
			questions = append(questions, q)
		case askSpecMulti:
			q, err := parseInlineChoose(spec.raw)
			if err != nil {
				return ExitUsage, usageErrorf("%s", strings.Replace(err.Error(), "--choose", "--multi", 1))
			}
			q.MultiChoice = &classifier.MultiChoice{Options: q.Choice.Options}
			q.Choice = nil
			questions = append(questions, q)
		case askSpecSpans:
			name, instr, ok := strings.Cut(spec.raw, ":")
			name, instr = strings.TrimSpace(name), strings.TrimSpace(instr)
			if !ok || name == "" || instr == "" {
				return ExitUsage, usageErrorf("invalid --spans %q: expected 'name:instructions'", spec.raw)
			}
			questions = append(questions, classifier.Question{Name: name, Instructions: instr, Spans: &classifier.Spans{}})
		}
	}

	if len(questions) == 0 {
		return ExitUsage, usageErrorf("ask requires at least one question via --questions, --questions-json, --yes, --choose, --score, --multi, or --spans\nRun 'decide ask --help' for usage.")
	}

	seen := make(map[string]bool, len(questions))
	for _, q := range questions {
		if strings.TrimSpace(q.Name) == "" {
			return ExitUsage, usageErrorf("every question must have a nonempty name")
		}
		if seen[q.Name] {
			return ExitUsage, usageErrorf("duplicate question name %q", q.Name)
		}
		seen[q.Name] = true
	}

	if opts.isBatch() {
		return a.runAskBatch(ctx, opts, questions, threshold, showProb)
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
	if len(resp.Answers) != len(questions) {
		return ExitError, runtimeErrorf("provider returned %d answers, expected %d", len(resp.Answers), len(questions))
	}

	ordered, plains, refused, err := collectAskAnswers(questions, resp.Answers, threshold, showProb)
	if err != nil {
		return ExitError, runtimeErrorf("%v", err)
	}

	if opts.JSON {
		out := AskOutputJSON{
			Model:   resp.Model,
			Answers: ordered,
			Usage:   extractUsage(resp.UsageMetadata),
		}
		if err := writeJSONLine(a.Stdout, out); err != nil {
			return ExitError, runtimeErrorf("write output: %v", err)
		}
	} else {
		for i, q := range questions {
			fmt.Fprintf(a.Stdout, "%s\t%s\n", q.Name, plains[i])
		}
	}
	if refused {
		return ExitRefused, nil
	}
	return ExitOK, nil
}

func (a *App) runAskBatch(
	ctx context.Context,
	opts CommonOpts,
	questions []classifier.Question,
	threshold *big.Rat,
	showProb bool,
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
				out := AskOutputJSON{Index: &idx, Error: formatError(o.err)}
				if opts.IncludeInput {
					out.Input = o.item.Record
				}
				return writeJSONLine(a.Stdout, out)
			}
			fmt.Fprintf(a.Stderr, "decide: line %d: %s\n", lineNum, formatError(o.err))
			return nil
		}
		if len(o.resp.Answers) != len(questions) {
			return runtimeErrorf("line %d: provider returned %d answers, expected %d", lineNum, len(o.resp.Answers), len(questions))
		}
		ordered, plains, _, buildErr := collectAskAnswers(questions, o.resp.Answers, threshold, showProb)
		if buildErr != nil {
			return runtimeErrorf("line %d: %v", lineNum, buildErr)
		}
		if opts.JSON {
			out := AskOutputJSON{
				Index:   &idx,
				Model:   o.resp.Model,
				Answers: ordered,
				Usage:   extractUsage(o.resp.UsageMetadata),
			}
			if opts.IncludeInput {
				out.Input = o.item.Record
			}
			return writeJSONLine(a.Stdout, out)
		}
		fmt.Fprintln(a.Stdout, strings.Join(plains, "\t"))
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

func collectAskAnswers(
	questions []classifier.Question,
	answers []classifier.Answer,
	threshold *big.Rat,
	showProb bool,
) (OrderedAnswers, []string, bool, error) {
	ordered := make(OrderedAnswers, 0, len(questions))
	plains := make([]string, 0, len(questions))
	refused := false

	for i, q := range questions {
		ans := answers[i]
		if ans.Refused {
			refused = true
		}
		item, plain, err := buildAskAnswer(q, ans, threshold)
		if err != nil {
			return nil, nil, false, err
		}
		if showProb && !ans.Refused && ans.Predicate != nil {
			plain = ans.Predicate.Probability.String()
		}
		ordered = append(ordered, NamedAskAnswer{Name: q.Name, Answer: item})
		plains = append(plains, plain)
	}
	return ordered, plains, refused, nil
}

func decodeQuestionsSpec(raw []byte) ([]classifier.Question, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("empty JSON spec")
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	dec.DisallowUnknownFields()

	var questions []classifier.Question
	switch trimmed[0] {
	case '[':
		if err := dec.Decode(&questions); err != nil {
			return nil, err
		}
	case '{':
		var wrapper struct {
			Questions []classifier.Question `json:"questions"`
		}
		if err := dec.Decode(&wrapper); err != nil {
			return nil, err
		}
		questions = wrapper.Questions
	default:
		return nil, fmt.Errorf("expected a JSON array or {\"questions\": [...]} object")
	}

	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("unexpected trailing data after JSON spec")
	}
	return questions, nil
}

func parseInlineYes(spec string) (classifier.Question, error) {
	name, instr, ok := strings.Cut(spec, ":")
	name = strings.TrimSpace(name)
	instr = strings.TrimSpace(instr)
	if !ok || name == "" || instr == "" {
		return classifier.Question{}, usageErrorf("invalid --yes %q: expected 'name:instructions'", spec)
	}
	return classifier.Question{
		Name:         name,
		Instructions: instr,
		Predicate:    &classifier.Predicate{},
	}, nil
}

func parseInlineChoose(spec string) (classifier.Question, error) {
	parts := strings.SplitN(spec, ":", 3)
	if len(parts) < 2 {
		return classifier.Question{}, usageErrorf("invalid --choose %q: expected 'name:opt1,opt2,...:instructions'", spec)
	}
	name := strings.TrimSpace(parts[0])
	if name == "" {
		return classifier.Question{}, usageErrorf("invalid --choose %q: empty name", spec)
	}
	options, err := parseChoiceOptions(nil, parts[1])
	if err != nil {
		return classifier.Question{}, usageErrorf("invalid --choose %q: %v", spec, err)
	}
	q := classifier.Question{
		Name:   name,
		Choice: &classifier.Choice{Options: options},
	}
	if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
		q.Instructions = strings.TrimSpace(parts[2])
	}
	return q, nil
}

func parseInlineScore(spec string) (classifier.Question, error) {
	parts := strings.SplitN(spec, ":", 3)
	if len(parts) < 2 {
		return classifier.Question{}, usageErrorf("invalid --score %q: expected 'name:lvl1,lvl2,...:instructions'", spec)
	}
	name := strings.TrimSpace(parts[0])
	if name == "" {
		return classifier.Question{}, usageErrorf("invalid --score %q: empty name", spec)
	}
	levels, err := parseScoreLevels(nil, parts[1])
	if err != nil {
		return classifier.Question{}, usageErrorf("invalid --score %q: %v", spec, err)
	}
	q := classifier.Question{
		Name:  name,
		Score: &classifier.Score{Levels: levels},
	}
	if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
		q.Instructions = strings.TrimSpace(parts[2])
	}
	return q, nil
}

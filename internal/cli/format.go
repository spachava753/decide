package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"strconv"
	"strings"

	"github.com/spachava753/gai"
	"github.com/spachava753/gai/x/classifier"
)

// UsageJSON is a clean JSON representation of reported usage metrics.
// Pointer fields distinguish explicit 0 from unreported metrics.
type UsageJSON struct {
	InputTokens      *int `json:"input_tokens,omitempty"`
	OutputTokens     *int `json:"output_tokens,omitempty"`
	CacheReadTokens  *int `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens *int `json:"cache_write_tokens,omitempty"`
	ReasoningTokens  *int `json:"reasoning_tokens,omitempty"`
}

func extractUsage(meta gai.Metadata) *UsageJSON {
	if len(meta) == 0 {
		return nil
	}
	u := &UsageJSON{}
	anySet := false
	if v, ok := gai.InputTokens(meta); ok {
		u.InputTokens = &v
		anySet = true
	}
	if v, ok := gai.OutputTokens(meta); ok {
		u.OutputTokens = &v
		anySet = true
	}
	if v, ok := gai.CacheReadTokens(meta); ok {
		u.CacheReadTokens = &v
		anySet = true
	}
	if v, ok := gai.CacheWriteTokens(meta); ok {
		u.CacheWriteTokens = &v
		anySet = true
	}
	if v, ok := gai.GetMetric[int](meta, gai.UsageMetricReasoningTokens); ok {
		u.ReasoningTokens = &v
		anySet = true
	}
	if !anySet {
		return nil
	}
	return u
}

type ScoreLevelProbJSON struct {
	Index       int         `json:"index"`
	Label       string      `json:"label"`
	Probability json.Number `json:"probability"`
}

type YesOutputJSON struct {
	Index       *int         `json:"index,omitempty"`
	Input       any          `json:"input,omitempty"`
	Answer      string       `json:"answer,omitempty"`
	Yes         *bool        `json:"yes,omitempty"`
	Probability *json.Number `json:"probability,omitempty"`
	Threshold   *json.Number `json:"threshold,omitempty"`
	Confidence  *json.Number `json:"confidence,omitempty"`
	Refused     bool         `json:"refused,omitempty"`
	Model       string       `json:"model,omitempty"`
	Usage       *UsageJSON   `json:"usage,omitempty"`
	Error       string       `json:"error,omitempty"`
}

type ChooseOutputJSON struct {
	Index         *int                           `json:"index,omitempty"`
	Input         any                            `json:"input,omitempty"`
	Answer        *classifier.Value              `json:"answer,omitempty"`
	Answers       *[]classifier.Value            `json:"answers,omitempty"`
	Probabilities []classifier.ChoiceProbability `json:"probabilities,omitempty"`
	Confidence    *json.Number                   `json:"confidence,omitempty"`
	Refused       bool                           `json:"refused,omitempty"`
	Model         string                         `json:"model,omitempty"`
	Usage         *UsageJSON                     `json:"usage,omitempty"`
	Error         string                         `json:"error,omitempty"`
}

type ScoreOutputJSON struct {
	Index      *int                 `json:"index,omitempty"`
	Input      any                  `json:"input,omitempty"`
	Score      *json.Number         `json:"score,omitempty"`
	Levels     []ScoreLevelProbJSON `json:"levels,omitempty"`
	Confidence *json.Number         `json:"confidence,omitempty"`
	Refused    bool                 `json:"refused,omitempty"`
	Model      string               `json:"model,omitempty"`
	Usage      *UsageJSON           `json:"usage,omitempty"`
	Error      string               `json:"error,omitempty"`
}

func ptrAny(v any) *any { return &v }

type ExtractOutputJSON struct {
	Index           *int         `json:"index,omitempty"`
	Input           any          `json:"input,omitempty"`
	Value           *any         `json:"value,omitempty"`
	Guess           any          `json:"guess,omitempty"`
	NullProbability *json.Number `json:"null_probability,omitempty"`
	Span            []int        `json:"span,omitempty"`
	Spans           [][]int      `json:"spans,omitempty"`
	Text            *string      `json:"text,omitempty"`
	Unit            *string      `json:"unit,omitempty"`
	Found           *json.Number `json:"found,omitempty"`
	Path            string       `json:"path,omitempty"`
	Confidence      *json.Number `json:"confidence,omitempty"`
	Refused         bool         `json:"refused,omitempty"`
	Model           string       `json:"model,omitempty"`
	Usage           *UsageJSON   `json:"usage,omitempty"`
	Error           string       `json:"error,omitempty"`
}

// newExtractOutput maps an extraction answer to its JSON output.
func newExtractOutput(x *classifier.ExtractionAnswer) ExtractOutputJSON {
	return ExtractOutputJSON{
		Value:           ptrAny(x.Value),
		Guess:           x.Guess,
		NullProbability: x.NullProbability,
		Span:            x.Span,
		Spans:           x.Spans,
		Text:            x.Text,
		Unit:            x.Unit,
		Found:           x.Found,
		Path:            x.Path,
	}
}

type EstimateOutputJSON struct {
	Index            *int         `json:"index,omitempty"`
	Input            any          `json:"input,omitempty"`
	Value            *any         `json:"value,omitempty"`
	Mean             any          `json:"mean,omitempty"`
	Median           any          `json:"median,omitempty"`
	P10              any          `json:"p10,omitempty"`
	P90              any          `json:"p90,omitempty"`
	BelowProbability *json.Number `json:"below_probability,omitempty"`
	AboveProbability *json.Number `json:"above_probability,omitempty"`
	NullProbability  *json.Number `json:"null_probability,omitempty"`
	Quantiles        []any        `json:"quantiles,omitempty"`
	Confidence       *json.Number `json:"confidence,omitempty"`
	Refused          bool         `json:"refused,omitempty"`
	Model            string       `json:"model,omitempty"`
	Usage            *UsageJSON   `json:"usage,omitempty"`
	Error            string       `json:"error,omitempty"`
}

type ForecastOutputJSON struct {
	Index           *int                        `json:"index,omitempty"`
	Input           any                         `json:"input,omitempty"`
	Value           *any                        `json:"value,omitempty"`
	NullProbability *json.Number                `json:"null_probability,omitempty"`
	Steps           []classifier.EstimateAnswer `json:"steps,omitempty"`
	Confidence      *json.Number                `json:"confidence,omitempty"`
	Refused         bool                        `json:"refused,omitempty"`
	Model           string                      `json:"model,omitempty"`
	Usage           *UsageJSON                  `json:"usage,omitempty"`
	Error           string                      `json:"error,omitempty"`
}

type BoxOutputJSON struct {
	Index      *int                    `json:"index,omitempty"`
	Input      any                     `json:"input,omitempty"`
	Box        *classifier.BoxAnswer   `json:"box,omitempty"`
	Boxes      *[]classifier.BoxAnswer `json:"boxes,omitempty"`
	Count      *int                    `json:"count,omitempty"`
	AtLeast    *bool                   `json:"at_least,omitempty"`
	Presence   []json.Number           `json:"presence,omitempty"`
	Confidence *json.Number            `json:"confidence,omitempty"`
	Refused    bool                    `json:"refused,omitempty"`
	Model      string                  `json:"model,omitempty"`
	Usage      *UsageJSON              `json:"usage,omitempty"`
	Error      string                  `json:"error,omitempty"`
}

// SpansOutputJSON is the `decide spans --json` record.
type SpansOutputJSON struct {
	Index      *int                    `json:"index,omitempty"`
	Input      any                     `json:"input,omitempty"`
	Matches    *[]classifier.SpanMatch `json:"matches,omitempty"`
	Count      *int                    `json:"count,omitempty"`
	AtLeast    *bool                   `json:"at_least,omitempty"`
	Presence   []json.Number           `json:"presence,omitempty"`
	Confidence *json.Number            `json:"confidence,omitempty"`
	Refused    bool                    `json:"refused,omitempty"`
	Model      string                  `json:"model,omitempty"`
	Usage      *UsageJSON              `json:"usage,omitempty"`
	Error      string                  `json:"error,omitempty"`
}

// AskAnswerJSON represents a single answer inside `decide ask --json`.
type AskAnswerJSON struct {
	Type             string                         `json:"type"`
	Answer           any                            `json:"answer,omitempty"`
	Yes              *bool                          `json:"yes,omitempty"`
	Probability      *json.Number                   `json:"probability,omitempty"`
	Probabilities    []classifier.ChoiceProbability `json:"probabilities,omitempty"`
	Score            *json.Number                   `json:"score,omitempty"`
	Levels           []ScoreLevelProbJSON           `json:"levels,omitempty"`
	Box              *classifier.BoxAnswer          `json:"box,omitempty"`
	Boxes            *[]classifier.BoxAnswer        `json:"boxes,omitempty"`
	Matches          *[]classifier.SpanMatch        `json:"matches,omitempty"`
	Count            *int                           `json:"count,omitempty"`
	AtLeast          *bool                          `json:"at_least,omitempty"`
	Presence         []json.Number                  `json:"presence,omitempty"`
	Value            *any                           `json:"value,omitempty"`
	Guess            any                            `json:"guess,omitempty"`
	Mean             any                            `json:"mean,omitempty"`
	Median           any                            `json:"median,omitempty"`
	P10              any                            `json:"p10,omitempty"`
	P90              any                            `json:"p90,omitempty"`
	BelowProbability *json.Number                   `json:"below_probability,omitempty"`
	AboveProbability *json.Number                   `json:"above_probability,omitempty"`
	NullProbability  *json.Number                   `json:"null_probability,omitempty"`
	Quantiles        []any                          `json:"quantiles,omitempty"`
	Span             []int                          `json:"span,omitempty"`
	Spans            [][]int                        `json:"spans,omitempty"`
	Text             *string                        `json:"text,omitempty"`
	Unit             *string                        `json:"unit,omitempty"`
	Found            *json.Number                   `json:"found,omitempty"`
	Path             string                         `json:"path,omitempty"`
	Steps            []classifier.EstimateAnswer    `json:"steps,omitempty"`
	Confidence       *json.Number                   `json:"confidence,omitempty"`
	Refused          bool                           `json:"refused,omitempty"`
}

// OrderedAnswers marshals a slice of named answers as a JSON object preserving question order.
type OrderedAnswers []NamedAskAnswer

type NamedAskAnswer struct {
	Name   string
	Answer AskAnswerJSON
}

func marshalNoEscapeHTML(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func (o OrderedAnswers) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, item := range o {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := marshalNoEscapeHTML(item.Name)
		if err != nil {
			return nil, err
		}
		val, err := marshalNoEscapeHTML(item.Answer)
		if err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(val)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

type AskOutputJSON struct {
	Index   *int           `json:"index,omitempty"`
	Input   any            `json:"input,omitempty"`
	Model   string         `json:"model,omitempty"`
	Answers OrderedAnswers `json:"answers,omitempty"`
	Usage   *UsageJSON     `json:"usage,omitempty"`
	Error   string         `json:"error,omitempty"`
}

func writeJSONLine(w io.Writer, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func formatClassifierValue(v classifier.Value) string {
	switch {
	case v.String != nil:
		return *v.String
	case v.Boolean != nil:
		return strconv.FormatBool(*v.Boolean)
	default:
		return ""
	}
}

func formatScalarAny(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return string(b)
	}
}

func formatExtractionPlain(v any, singleLine bool) string {
	if v == nil {
		return ""
	}
	if list, ok := v.([]any); ok {
		parts := make([]string, len(list))
		for i, elem := range list {
			parts[i] = formatScalarAny(elem)
		}
		if singleLine {
			return strings.Join(parts, "\t")
		}
		return strings.Join(parts, "\n")
	}
	return formatScalarAny(v)
}

func scoreLevelProbs(levels []classifier.ScoreLevel, probs []json.Number) []ScoreLevelProbJSON {
	out := make([]ScoreLevelProbJSON, len(probs))
	for i, p := range probs {
		label := ""
		if i < len(levels) {
			label = levels[i].Label
		}
		out[i] = ScoreLevelProbJSON{Index: i, Label: label, Probability: p}
	}
	return out
}

func buildAskAnswer(q classifier.Question, ans classifier.Answer, threshold *big.Rat) (AskAnswerJSON, string, error) {
	kind := questionKind(q)
	out := AskAnswerJSON{
		Type:       kind,
		Confidence: ans.Confidence,
		Refused:    ans.Refused,
	}
	if ans.Refused {
		return out, "REFUSED", nil
	}
	switch {
	case ans.Predicate != nil:
		out.Type = "predicate"
		p := ans.Predicate.Probability
		out.Probability = &p
		isYes, err := compareProbability(p, threshold)
		if err != nil {
			return out, "", err
		}
		out.Yes = &isYes
		if isYes {
			out.Answer = "yes"
		} else {
			out.Answer = "no"
		}
		return out, out.Answer.(string), nil

	case ans.Choice != nil:
		out.Type = "choice"
		out.Answer = ans.Choice.Value
		out.Probabilities = ans.Choice.Probabilities
		return out, formatClassifierValue(ans.Choice.Value), nil

	case ans.Score != nil:
		out.Type = "score"
		s := ans.Score.Score
		out.Score = &s
		if q.Score != nil {
			out.Levels = scoreLevelProbs(q.Score.Levels, ans.Score.Probabilities)
		}
		return out, s.String(), nil

	case ans.MultiChoice != nil:
		out.Type = "multi_choice"
		vals := ans.MultiChoice.Values
		if vals == nil {
			vals = []classifier.Value{}
		}
		out.Answer = vals
		out.Probabilities = ans.MultiChoice.Probabilities
		parts := make([]string, len(vals))
		for i, v := range vals {
			parts[i] = formatClassifierValue(v)
		}
		return out, strings.Join(parts, ","), nil

	case ans.Box != nil:
		out.Type = "box"
		out.Box = ans.Box
		if ans.Box.Region == nil {
			return out, "not found", nil
		}
		return out, formatRegion(*ans.Box.Region), nil

	case ans.Boxes != nil:
		out.Type = "boxes"
		n := len(ans.Boxes.Boxes)
		if ans.Boxes.Count != nil {
			n = *ans.Boxes.Count
		}
		out.Boxes = boxesOrEmpty(ans.Boxes.Boxes)
		out.Count = &n
		out.AtLeast = ans.Boxes.AtLeast
		out.Presence = ans.Boxes.Presence
		return out, formatCount(n, ans.Boxes.AtLeast), nil

	case ans.Spans != nil:
		out.Type = "spans"
		n := len(ans.Spans.Spans)
		if ans.Spans.Count != nil {
			n = *ans.Spans.Count
		}
		out.Matches = matchesOrEmpty(ans.Spans.Spans)
		out.Count = &n
		out.AtLeast = ans.Spans.AtLeast
		out.Presence = ans.Spans.Presence
		return out, formatSpanTexts(ans.Spans.Spans), nil

	case ans.Extraction != nil:
		out.Type = "extraction"
		out.Value = ptrAny(ans.Extraction.Value)
		out.Guess = ans.Extraction.Guess
		out.NullProbability = ans.Extraction.NullProbability
		out.Span = ans.Extraction.Span
		out.Spans = ans.Extraction.Spans
		out.Text = ans.Extraction.Text
		out.Unit = ans.Extraction.Unit
		out.Found = ans.Extraction.Found
		out.Path = ans.Extraction.Path
		return out, formatExtractionPlain(ans.Extraction.Value, true), nil

	case ans.Estimate != nil:
		out.Type = "estimate"
		out.Value = ptrAny(ans.Estimate.Value)
		out.Mean = ans.Estimate.Mean
		out.Median = ans.Estimate.Median
		out.P10 = ans.Estimate.P10
		out.P90 = ans.Estimate.P90
		out.BelowProbability = ans.Estimate.BelowProbability
		out.AboveProbability = ans.Estimate.AboveProbability
		out.NullProbability = ans.Estimate.NullProbability
		out.Quantiles = ans.Estimate.Quantiles
		return out, formatScalarAny(ans.Estimate.Value), nil

	case ans.Forecast != nil:
		out.Type = "forecast"
		out.Value = ptrAny(ans.Forecast.Value)
		out.NullProbability = ans.Forecast.NullProbability
		out.Steps = ans.Forecast.Steps
		parts := make([]string, len(ans.Forecast.Steps))
		for i, st := range ans.Forecast.Steps {
			parts[i] = formatScalarAny(st.Value)
		}
		return out, strings.Join(parts, "\t"), nil

	default:
		return out, "", fmt.Errorf("provider returned empty answer for %q", ans.Name)
	}
}

func questionKind(q classifier.Question) string {
	return string(q.Kind())
}

func matchesOrEmpty(m []classifier.SpanMatch) *[]classifier.SpanMatch {
	if m == nil {
		m = []classifier.SpanMatch{}
	}
	return &m
}

// escapeField makes text safe for one tab-separated field on one line.
func escapeField(s string) string {
	return strings.NewReplacer("\\", "\\\\", "\t", "\\t", "\n", "\\n", "\r", "\\r").Replace(s)
}

// formatSpanTexts joins span texts, escaped, with tabs.
func formatSpanTexts(spans []classifier.SpanMatch) string {
	parts := make([]string, len(spans))
	for i, sp := range spans {
		parts[i] = escapeField(sp.Text)
	}
	return strings.Join(parts, "\t")
}

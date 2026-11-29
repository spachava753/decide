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

type ExtractOutputJSON struct {
	Index           *int         `json:"index,omitempty"`
	Input           any          `json:"input,omitempty"`
	Value           any          `json:"value"`
	Guess           any          `json:"guess,omitempty"`
	NullProbability *json.Number `json:"null_probability,omitempty"`
	Span            []int        `json:"span,omitempty"`
	Spans           [][]int      `json:"spans,omitempty"`
	Confidence      *json.Number `json:"confidence,omitempty"`
	Refused         bool         `json:"refused,omitempty"`
	Model           string       `json:"model,omitempty"`
	Usage           *UsageJSON   `json:"usage,omitempty"`
	Error           string       `json:"error,omitempty"`
}

type EstimateOutputJSON struct {
	Index            *int         `json:"index,omitempty"`
	Input            any          `json:"input,omitempty"`
	Value            any          `json:"value"`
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
	Value           any                         `json:"value"`
	NullProbability *json.Number                `json:"null_probability,omitempty"`
	Steps           []classifier.EstimateAnswer `json:"steps,omitempty"`
	Confidence      *json.Number                `json:"confidence,omitempty"`
	Refused         bool                        `json:"refused,omitempty"`
	Model           string                      `json:"model,omitempty"`
	Usage           *UsageJSON                  `json:"usage,omitempty"`
	Error           string                      `json:"error,omitempty"`
}

type BoxOutputJSON struct {
	Index      *int                  `json:"index,omitempty"`
	Input      any                   `json:"input,omitempty"`
	Box        *classifier.BoxAnswer `json:"box,omitempty"`
	Confidence *json.Number          `json:"confidence,omitempty"`
	Refused    bool                  `json:"refused,omitempty"`
	Model      string                `json:"model,omitempty"`
	Usage      *UsageJSON            `json:"usage,omitempty"`
	Error      string                `json:"error,omitempty"`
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
	Value            any                            `json:"value,omitempty"`
	HasValue         bool                           `json:"-"`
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
	Steps            []classifier.EstimateAnswer    `json:"steps,omitempty"`
	Confidence       *json.Number                   `json:"confidence,omitempty"`
	Refused          bool                           `json:"refused,omitempty"`
}

// MarshalJSON ensures explicit null "value" is preserved for extraction/estimate/forecast answers.
func (a AskAnswerJSON) MarshalJSON() ([]byte, error) {
	type alias AskAnswerJSON
	if !a.HasValue || a.Value != nil {
		return json.Marshal(alias(a))
	}
	// HasValue && Value == nil: emit explicit "value": null.
	raw, err := json.Marshal(alias(a))
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	m["value"] = json.RawMessage("null")
	return json.Marshal(m)
}

// OrderedAnswers marshals a slice of named answers as a JSON object preserving question order.
type OrderedAnswers []NamedAskAnswer

type NamedAskAnswer struct {
	Name   string
	Answer AskAnswerJSON
}

func (o OrderedAnswers) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, item := range o {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := json.Marshal(item.Name)
		if err != nil {
			return nil, err
		}
		val, err := json.Marshal(item.Answer)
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

	case ans.Box != nil:
		out.Type = "box"
		out.Box = ans.Box
		plain := fmt.Sprintf("%s %s %s %s", ans.Box.Top, ans.Box.Bottom, ans.Box.Left, ans.Box.Right)
		return out, plain, nil

	case ans.Extraction != nil:
		out.Type = "extraction"
		out.Value = ans.Extraction.Value
		out.HasValue = true
		out.Guess = ans.Extraction.Guess
		out.NullProbability = ans.Extraction.NullProbability
		out.Span = ans.Extraction.Span
		out.Spans = ans.Extraction.Spans
		return out, formatExtractionPlain(ans.Extraction.Value, true), nil

	case ans.Estimate != nil:
		out.Type = "estimate"
		out.Value = ans.Estimate.Value
		out.HasValue = true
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
		out.Value = ans.Forecast.Value
		out.HasValue = true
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
	switch {
	case q.Predicate != nil:
		return "predicate"
	case q.Choice != nil:
		return "choice"
	case q.Score != nil:
		return "score"
	case q.Box != nil:
		return "box"
	case q.Extraction != nil:
		return "extraction"
	case q.Estimate != nil:
		return "estimate"
	case q.Forecast != nil:
		return "forecast"
	default:
		return ""
	}
}

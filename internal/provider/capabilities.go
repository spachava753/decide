package provider

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spachava753/gai/x/classifier"
)

// Support says whether a provider route and model can answer a question kind.
type Support int

const (
	// SupportUnknown means the model is not in the built-in matrix. decide
	// sends the request and the provider decides.
	SupportUnknown Support = iota
	// SupportYes means the provider documents and gai implements the kind for this model.
	SupportYes
	// SupportModel means the protocol can express the kind but this model (or
	// route) does not answer it; the provider would reject the request.
	SupportModel
	// SupportProtocol means the provider's API has no way to express the kind;
	// gai returns classifier.ErrUnsupported before sending.
	SupportProtocol
)

// OpenRouter APIs. OpenRouter serves two decision protocols at different paths.
const (
	APISystemOne = "system-one" // TypeSafe System One at /api/v1, via classifier.NewTypeSafe
	APIDecisions = "decisions"  // Decisions at /api/alpha, via classifier.NewPerplexity
)

// AllKinds lists every question kind in display order.
var AllKinds = []classifier.QuestionKind{
	classifier.KindPredicate, classifier.KindChoice, classifier.KindMultiChoice,
	classifier.KindScore, classifier.KindBox, classifier.KindBoxes, classifier.KindSpans,
	classifier.KindExtraction, classifier.KindEstimate, classifier.KindForecast,
}

// ParseKind returns the question kind named s.
func ParseKind(s string) (classifier.QuestionKind, bool) {
	for _, k := range AllKinds {
		if string(k) == s {
			return k, true
		}
	}
	return "", false
}

// KindLabel is a short human description of a question kind.
func KindLabel(k classifier.QuestionKind) string {
	switch k {
	case classifier.KindPredicate:
		return "yes/no (predicate)"
	case classifier.KindMultiChoice:
		return "multi-choice"
	case classifier.KindBoxes:
		return "boxes (find every instance)"
	default:
		return string(k)
	}
}

// protocolKinds lists the kinds each gai client can send.
var protocolKinds = map[string][]classifier.QuestionKind{
	"openai":     {classifier.KindPredicate, classifier.KindChoice, classifier.KindScore},
	"systemone":  {classifier.KindPredicate, classifier.KindChoice, classifier.KindScore, classifier.KindBox},
	"decisions":  {classifier.KindPredicate, classifier.KindChoice, classifier.KindScore, classifier.KindSpans},
	"cloudflare": {classifier.KindPredicate, classifier.KindChoice, classifier.KindScore, classifier.KindExtraction, classifier.KindEstimate, classifier.KindForecast},
	"liquid": {
		classifier.KindPredicate, classifier.KindChoice, classifier.KindMultiChoice, classifier.KindScore,
		classifier.KindBox, classifier.KindBoxes, classifier.KindSpans, classifier.KindExtraction, classifier.KindEstimate,
	},
}

// Protocol returns the wire protocol (gai client) used for a provider and,
// for OpenRouter, its API.
func Protocol(providerName, api string) string {
	switch providerName {
	case OpenAI:
		return "openai"
	case TypeSafe:
		return "systemone"
	case Perplexity:
		return "decisions"
	case Cloudflare:
		return "cloudflare"
	case Liquid:
		return "liquid"
	case OpenRouter:
		if api == APIDecisions {
			return "decisions"
		}
		return "systemone"
	}
	return ""
}

// OpenRouterAPI returns the OpenRouter API used for model when api is empty:
// Decisions for perplexity/ and liquid/ models, System One otherwise.
func OpenRouterAPI(model, api string) string {
	if api != "" {
		return api
	}
	if strings.HasPrefix(model, "perplexity/") || strings.HasPrefix(model, "liquid/") {
		return APIDecisions
	}
	return APISystemOne
}

var (
	standardKinds = []classifier.QuestionKind{classifier.KindPredicate, classifier.KindChoice, classifier.KindScore}
	liquidKinds   = []classifier.QuestionKind{
		classifier.KindPredicate, classifier.KindChoice, classifier.KindMultiChoice, classifier.KindScore,
		classifier.KindBox, classifier.KindBoxes, classifier.KindSpans, classifier.KindExtraction, classifier.KindEstimate,
	}
	clairicKinds = []classifier.QuestionKind{classifier.KindExtraction, classifier.KindEstimate, classifier.KindForecast}
)

// KnownModel is one row of the built-in capability matrix. It mirrors the
// matrix in gai's x/classifier/design.md (reviewed 2026-12-04).
type KnownModel struct {
	Provider string
	API      string // OpenRouter only
	Models   []string
	Yes      []classifier.QuestionKind
	No       []classifier.QuestionKind // protocol can express it, model or route cannot
	Note     string
}

// anyModel marks a route-level row that applies to every model on the route.
const anyModel = "*"

// KnownModels is the built-in capability matrix.
var KnownModels = []KnownModel{
	{Provider: OpenAI, Models: []string{"gpt-6-luna"}, Yes: standardKinds},
	{Provider: TypeSafe, Models: []string{"jev-1.14.0"}, Yes: append(slices.Clone(standardKinds), classifier.KindBox)},
	{Provider: TypeSafe, Models: []string{"jev-1.13.0"}, Yes: standardKinds, No: []classifier.QuestionKind{classifier.KindBox}},
	{Provider: Perplexity, Models: []string{"pplx-decider-v1.3", "pplx-decider-flash-v1.3"}, Yes: append(slices.Clone(standardKinds), classifier.KindSpans)},
	{Provider: Perplexity, Models: []string{"pplx-decider-v1.2", "pplx-decider-flash-v1.2", "pplx-decider-v1-27b", "pplx-decider-v1.1-27b"}, Yes: standardKinds, No: []classifier.QuestionKind{classifier.KindSpans}},
	{Provider: Cloudflare, Models: []string{"@cf/cloudflare/clef", "@cf/cloudflare/clef-flash", "@cf/cloudflare/clef-omni"}, Yes: standardKinds, No: clairicKinds},
	{Provider: Cloudflare, Models: []string{"@cf/cloudflare/clairic"}, Yes: clairicKinds, No: standardKinds},
	{Provider: Liquid, Models: []string{"d1.2", "d1.2-ultra", "d1.3-ultra"}, Yes: liquidKinds, Note: "extract: text, number, date; estimate: numeric bounds"},
	{Provider: Liquid, Models: []string{"d1", "d1.1", "d1-ultra"}, Yes: standardKinds, No: []classifier.QuestionKind{
		classifier.KindMultiChoice, classifier.KindBox, classifier.KindBoxes, classifier.KindSpans, classifier.KindExtraction, classifier.KindEstimate,
	}, Note: "deprecated"},
	{Provider: OpenRouter, API: APISystemOne, Models: []string{"typesafe/jev-1.13"}, Yes: standardKinds, No: []classifier.QuestionKind{classifier.KindBox}},
	{Provider: OpenRouter, API: APIDecisions, Models: []string{"typesafe/jev-1.13", "perplexity/pplx-decider-v1.2", "liquid/d1.2"}, Yes: standardKinds},
	{Provider: OpenRouter, API: APIDecisions, Models: []string{anyModel}, No: []classifier.QuestionKind{classifier.KindSpans}, Note: "OpenRouter Decisions rejects spans (locate) questions"},
}

// Capability reports whether a provider route and model can answer kind.
func Capability(providerName, api, model string, kind classifier.QuestionKind) Support {
	if providerName == OpenRouter {
		api = OpenRouterAPI(model, api)
	} else {
		api = ""
	}
	if !slices.Contains(protocolKinds[Protocol(providerName, api)], kind) {
		return SupportProtocol
	}
	for _, wildcard := range []bool{false, true} {
		for _, row := range KnownModels {
			if row.Provider != providerName || row.API != api {
				continue
			}
			if wildcard != slices.Contains(row.Models, anyModel) || (!wildcard && !slices.Contains(row.Models, model)) {
				continue
			}
			if slices.Contains(row.Yes, kind) {
				return SupportYes
			}
			if slices.Contains(row.No, kind) {
				return SupportModel
			}
		}
	}
	return SupportUnknown
}

// CapabilityError reports a question kind that the chosen model cannot answer.
// decide returns it before resolving credentials or making a network call.
type CapabilityError struct {
	Entry    string // config entry name, if any
	Provider string
	API      string
	Model    string
	Question string
	Kind     classifier.QuestionKind
	Support  Support
}

func (e *CapabilityError) Error() string {
	route := e.Provider
	if e.Provider == OpenRouter && e.API != "" {
		route += " " + e.API
	}
	who := fmt.Sprintf("model %q (%s)", e.Model, route)
	if e.Entry != "" {
		who = fmt.Sprintf("model entry %q (%s %s)", e.Entry, route, e.Model)
	}
	msg := fmt.Sprintf("%s can't do %s questions", who, KindLabel(e.Kind))
	if e.Question != "" {
		msg += fmt.Sprintf(" (question %q)", e.Question)
	}
	if e.Support == SupportProtocol {
		msg += fmt.Sprintf("; the %s API has no %s question type", route, e.Kind)
	}
	if alts := ModelsThatCan(e.Kind); len(alts) > 0 {
		msg += "; known models that can: " + strings.Join(alts, ", ")
	}
	return msg
}

// ModelsThatCan lists known provider/model pairs that answer kind.
func ModelsThatCan(kind classifier.QuestionKind) []string {
	var out []string
	for _, row := range KnownModels {
		if !slices.Contains(row.Yes, kind) || row.Note == "deprecated" {
			continue
		}
		for _, m := range row.Models {
			label := row.Provider + " " + m
			if m == anyModel || slices.Contains(out, label) {
				continue
			}
			out = append(out, label)
		}
	}
	return out
}

// CheckKinds returns a *CapabilityError for the first question the route and
// model cannot answer. Unknown support passes; the provider decides.
func CheckKinds(entry, providerName, api, model string, questions []classifier.Question) error {
	if providerName == OpenRouter {
		api = OpenRouterAPI(model, api)
	}
	for _, q := range questions {
		kind := q.Kind()
		if kind == "" {
			continue // gai reports malformed questions
		}
		if s := Capability(providerName, api, model, kind); s == SupportProtocol || s == SupportModel {
			return &CapabilityError{Entry: entry, Provider: providerName, API: api, Model: model, Question: q.Name, Kind: kind, Support: s}
		}
	}
	return nil
}

// Kinds returns the distinct kinds of questions, in first-seen order.
func Kinds(questions []classifier.Question) []classifier.QuestionKind {
	var out []classifier.QuestionKind
	for _, q := range questions {
		if k := q.Kind(); k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

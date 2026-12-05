package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/spachava753/gai"
	"github.com/spachava753/gai/x/classifier"

	"github.com/spachava753/decide/internal/provider"
)

const testConfig = `
default = "jev"
command_timeout = "7s"

[defaults]
spans = "liquid"

[models.jev]
provider = "openrouter"
model = "typesafe/jev-1.13"
api_key_command = "op read 'op://V/OpenRouter/key'"

[models.liquid]
provider = "liquid"
model = "d1.2"
api_key_command = "printenv LIQUID_API_KEY"

[models.clef]
provider = "cloudflare"
api_key_command = "printenv CF_TOKEN"
account_id_command = "printenv CF_ACCOUNT"
`

type commandCall struct {
	command string
	timeout time.Duration
}

// useRealResolve runs provider.Resolve (selection, capability checks, and
// credential resolution) and swaps in the harness's fake classifier.
func (h *testHarness) useRealResolve() *[]commandCall {
	var calls []commandCall
	h.app.RunCommand = func(_ context.Context, command string, timeout time.Duration) (string, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		calls = append(calls, commandCall{command, timeout})
		return "secret-from-command\n", nil
	}
	h.app.Resolve = func(cfg provider.Config) (provider.Resolved, error) {
		h.lastCfg = cfg
		res, err := provider.Resolve(cfg)
		if err != nil {
			return res, err
		}
		res.Classifier = classifier.Func(func(ctx context.Context, req classifier.Request) (classifier.Response, error) {
			h.mu.Lock()
			h.requests = append(h.requests, req)
			h.mu.Unlock()
			return h.classifyFn(ctx, req)
		})
		return res, nil
	}
	return &calls
}

func withConfig(h *testHarness) {
	h.env["DECIDE_CONFIG"] = "/cfg/decide.toml"
	h.files["/cfg/decide.toml"] = []byte(testConfig)
}

// echoAnswers answers every question with a plausible value of its kind.
func echoAnswers(_ context.Context, req classifier.Request) (classifier.Response, error) {
	resp := classifier.Response{Model: req.Model}
	for _, q := range req.Questions {
		a := classifier.Answer{Name: q.Name}
		switch q.Kind() {
		case classifier.KindPredicate:
			a.Predicate = &classifier.PredicateAnswer{Probability: "0.9"}
		case classifier.KindSpans:
			a.Spans = &classifier.SpansAnswer{Spans: []classifier.SpanMatch{{Text: "Ada", Start: 0, End: 3}}}
		}
		resp.Answers = append(resp.Answers, a)
	}
	return resp, nil
}

func TestConfigEntrySelection(t *testing.T) {
	newH := func() (*testHarness, *[]commandCall) {
		h := newHarness(echoAnswers)
		withConfig(h)
		h.env["LIQUID_API_KEY"] = "lq"
		h.env["OPENAI_API_KEY"] = "sk"
		return h, h.useRealResolve()
	}

	t.Run("default entry runs only its own credential command, with command_timeout", func(t *testing.T) {
		h, calls := newH()
		if code := h.run("hi", "yes", "Greeting?"); code != ExitOK {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		if h.requests[0].Model != "typesafe/jev-1.13" {
			t.Fatalf("model = %q", h.requests[0].Model)
		}
		want := commandCall{"op read 'op://V/OpenRouter/key'", 7 * time.Second}
		if len(*calls) != 1 || (*calls)[0] != want {
			t.Fatalf("command calls = %+v", *calls)
		}
	})

	t.Run("batch with concurrency runs the command once", func(t *testing.T) {
		h, calls := newH()
		if code := h.run("a\nb\nc\nd\ne\nf\n", "yes", "--lines", "-c", "4", "Greeting?"); code != ExitOK {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		if len(h.requests) != 6 || len(*calls) != 1 {
			t.Fatalf("requests=%d command calls=%+v", len(h.requests), *calls)
		}
	})

	t.Run("cloudflare entry runs both commands once each", func(t *testing.T) {
		h, calls := newH()
		if code := h.run("hi", "-u", "clef", "yes", "Greeting?"); code != ExitOK {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		if len(*calls) != 2 || (*calls)[0].command != "printenv CF_TOKEN" || (*calls)[1].command != "printenv CF_ACCOUNT" {
			t.Fatalf("command calls = %+v", *calls)
		}
	})

	t.Run("--use and DECIDE_USE pick entries; -m overrides the model", func(t *testing.T) {
		h, _ := newH()
		if code := h.run("hi", "-u", "liquid", "yes", "Greeting?"); code != ExitOK || h.requests[0].Model != "d1.2" {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		if code := h.run("hi", "yes", "--use", "liquid", "-m", "d1.3-ultra", "Greeting?"); code != ExitOK || h.requests[1].Model != "d1.3-ultra" {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		h.env["DECIDE_USE"] = "liquid"
		if code := h.run("hi", "yes", "Greeting?"); code != ExitOK || h.requests[2].Model != "d1.2" {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
	})

	t.Run("[defaults] picks an entry per question kind", func(t *testing.T) {
		h, _ := newH()
		if code := h.run("Ada wrote this", "spans", "Names"); code != ExitOK || h.lastCfg.Entry.Name != "liquid" {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
	})

	t.Run("-p and DECIDE_PROVIDER bypass the config", func(t *testing.T) {
		h, calls := newH()
		if code := h.run("hi", "-p", "openai", "yes", "Greeting?"); code != ExitOK || h.lastCfg.Entry != nil || h.requests[0].Model != provider.DefaultOpenAIModel {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		h.env["DECIDE_PROVIDER"] = "openai"
		if code := h.run("hi", "yes", "Greeting?"); code != ExitOK || h.lastCfg.Entry != nil {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		if len(*calls) != 0 {
			t.Fatalf("credential command ran: %+v", *calls)
		}
	})

	t.Run("usage errors", func(t *testing.T) {
		h, _ := newH()
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"-u", "liquid", "-p", "openai", "yes", "q"}, "cannot combine --use and --provider"},
			{[]string{"-u", "nope", "yes", "q"}, `no model entry named "nope"`},
			{[]string{"--config", "/missing.toml", "yes", "q"}, "read config /missing.toml"},
		} {
			if code := h.run("hi", tc.args...); code != ExitUsage || !strings.Contains(h.stderr.String(), tc.want) {
				t.Fatalf("%v: code=%d stderr=%s", tc.args, code, h.stderr.String())
			}
		}
		delete(h.env, "DECIDE_CONFIG")
		h.env["HOME"] = "/home/u"
		if code := h.run("hi", "-u", "liquid", "yes", "q"); code != ExitUsage || !strings.Contains(h.stderr.String(), "no config file at /home/u/.config/decide/config.toml") {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
	})
}

func TestCapabilityErrors(t *testing.T) {
	t.Run("default entry can't do boxes: exit 2 before commands or network", func(t *testing.T) {
		h := newHarness(echoAnswers)
		withConfig(h)
		calls := h.useRealResolve()
		h.files["img.png"] = []byte("\x89PNG\r\n\x1a\nfake")
		h.app.IsTTY = func() bool { return true }
		code := h.run("", "box", "--all", "--media", "img.png", "People")
		if code != ExitUsage || len(h.requests) != 0 || len(*calls) != 0 {
			t.Fatalf("code=%d requests=%d commands=%d", code, len(h.requests), len(*calls))
		}
		msg := h.stderr.String()
		for _, want := range []string{`model entry "jev" (openrouter system-one typesafe/jev-1.13) can't do boxes`, "configured entries that can: liquid"} {
			if !strings.Contains(msg, want) {
				t.Fatalf("stderr %q missing %q", msg, want)
			}
		}
	})

	t.Run("entry hints require every question kind (F1)", func(t *testing.T) {
		h := newHarness(echoAnswers)
		h.env["DECIDE_CONFIG"] = "/cfg/mixed.toml"
		h.files["/cfg/mixed.toml"] = []byte(`
default = "cf"
[models.cf]
provider = "cloudflare"
[models.jev]
provider = "openrouter"
model = "typesafe/jev-1.13"
[models.liquid]
provider = "liquid"
`)
		h.useRealResolve()
		code := h.run("x", "ask", "--yes", "a:Good?", "--questions-json", `[{"name":"b","instructions":"Code","extraction":{"type":"text"}}]`)
		msg := h.stderr.String()
		if code != ExitUsage || !strings.Contains(msg, "configured entries that can: liquid (pass --use)") {
			t.Fatalf("code=%d stderr=%s", code, msg)
		}
	})

	t.Run("explicit provider without the kind", func(t *testing.T) {
		h := newHarness(echoAnswers)
		h.env["OPENAI_API_KEY"] = "sk"
		h.useRealResolve()
		code := h.run("x", "-p", "openai", "choose", "--multi", "--options", "a,b", "Which?")
		if code != ExitUsage || !strings.Contains(h.stderr.String(), `model "gpt-6-luna" (openai) can't do multi-choice questions`) {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
	})

	t.Run("gai UnsupportedError is a usage error", func(t *testing.T) {
		h := newHarness(func(context.Context, classifier.Request) (classifier.Response, error) {
			return classifier.Response{}, &classifier.UnsupportedError{Provider: classifier.ProviderLiquid, Question: "value", Kind: classifier.KindExtraction, Feature: "Extraction.Integer"}
		})
		code := h.run("x", "extract", "--type", "number", "--integer", "Total")
		if code != ExitUsage || !strings.Contains(h.stderr.String(), `liquid can't do Extraction.Integer (question "value")`) {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
	})

	t.Run("4xx from the provider names the model", func(t *testing.T) {
		h := newHarness(func(context.Context, classifier.Request) (classifier.Response, error) {
			return classifier.Response{}, &gai.ApiErr{Provider: "liquid", StatusCode: 422, Message: "model d1 does not support spans questions"}
		})
		withConfig(h)
		h.env["LIQUID_API_KEY"] = "lq"
		h.useRealResolve()
		code := h.run("x", "-u", "liquid", "-m", "d1.9", "spans", "Names")
		want := `model entry "liquid" (liquid d1.9) rejected the request: liquid API error (422): model d1 does not support spans questions`
		if code != ExitError || !strings.Contains(h.stderr.String(), want) {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
	})
}

func TestSupersetCommands(t *testing.T) {
	yes := classifier.StringValue("sports")
	no := classifier.StringValue("politics")
	t.Run("choose --multi", func(t *testing.T) {
		var empty bool
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			q := req.Questions[0]
			if q.MultiChoice == nil || len(q.MultiChoice.Options) != 3 {
				return classifier.Response{}, errors.New("want multi-choice with 3 options")
			}
			ans := &classifier.MultiChoiceAnswer{Values: []classifier.Value{yes, classifier.StringValue("business")}, Probabilities: []classifier.ChoiceProbability{{Value: no, Probability: "0.1"}}}
			if empty {
				ans.Values = nil
			}
			return classifier.Response{Model: "d1.2", Answers: []classifier.Answer{{Name: q.Name, MultiChoice: ans}}}, nil
		})
		if code := h.run("x", "choose", "--multi", "--options", "politics,sports,business", "Topics?"); code != ExitOK || h.stdout.String() != "sports\nbusiness\n" {
			t.Fatalf("code=%d stdout=%q stderr=%s", code, h.stdout.String(), h.stderr.String())
		}
		empty = true
		if code := h.run("x", "choose", "--multi", "--json", "--options", "politics,sports,business", "Topics?"); code != ExitOK || !strings.Contains(h.stdout.String(), `"answers":[]`) {
			t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
		}
		empty = false
		if code := h.run("a\nb\n", "choose", "--multi", "--lines", "--options", "politics,sports,business", "Topics?"); code != ExitOK || h.stdout.String() != "sports\tbusiness\nsports\tbusiness\n" {
			t.Fatalf("code=%d stdout=%q stderr=%s", code, h.stdout.String(), h.stderr.String())
		}
	})

	t.Run("box: not found, --all, --count", func(t *testing.T) {
		var answer classifier.Answer
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			answer.Name = req.Questions[0].Name
			return classifier.Response{Model: "d1.2", Answers: []classifier.Answer{answer}}, nil
		})
		h.files["img.png"] = []byte("\x89PNG\r\n\x1a\nfake")
		h.app.IsTTY = func() bool { return true }

		found := json.Number("0.02")
		answer = classifier.Answer{Box: &classifier.BoxAnswer{Found: &found}}
		if code := h.run("", "box", "--media", "img.png", "Mug"); code != ExitFalse || h.stdout.Len() != 0 || !strings.Contains(h.stderr.String(), "not found") {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, h.stdout.String(), h.stderr.String())
		}
		if code := h.run("", "box", "--json", "--media", "img.png", "Mug"); code != ExitFalse || !strings.Contains(h.stdout.String(), `"box":{"found":0.02}`) {
			t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
		}

		atLeast := true
		two := 2
		answer = classifier.Answer{Boxes: &classifier.BoxesAnswer{
			Boxes: []classifier.BoxAnswer{
				{Region: &classifier.Region{Top: "0.1", Bottom: "0.2", Left: "0.3", Right: "0.4"}},
				{Region: &classifier.Region{Top: "0.5", Bottom: "0.6", Left: "0.7", Right: "0.8"}},
			},
			Count: &two, AtLeast: &atLeast,
		}}
		if code := h.run("", "box", "--all", "--max", "2", "--media", "img.png", "People"); code != ExitOK || h.stdout.String() != "0.1 0.2 0.3 0.4\n0.5 0.6 0.7 0.8\n" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, h.stdout.String(), h.stderr.String())
		}
		if q := h.lastCfg.Questions[0]; q.Boxes == nil || q.Boxes.Max == nil || *q.Boxes.Max != 2 {
			t.Fatalf("question = %+v", q)
		}
		if code := h.run("", "box", "--all", "--count", "--media", "img.png", "People"); code != ExitOK || h.stdout.String() != "2+\n" {
			t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
		}
		answer = classifier.Answer{Boxes: &classifier.BoxesAnswer{}}
		if code := h.run("", "box", "--all", "--count", "--media", "img.png", "Unicorns"); code != ExitFalse || h.stdout.String() != "0\n" {
			t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
		}
		if code := h.run("", "box", "--count", "--media", "img.png", "Unicorns"); code != ExitUsage {
			t.Fatalf("--count without --all: code=%d", code)
		}
	})

	t.Run("spans plain, json, and batch", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			var spans []classifier.SpanMatch
			if req.Input.Data != "nothing" {
				spans = []classifier.SpanMatch{{Text: "Ada\tL", Start: 0, End: 5}, {Text: "ada@example.com", Start: 10, End: 25, Path: ""}}
			}
			return classifier.Response{Model: "d1.2", Answers: []classifier.Answer{{Name: req.Questions[0].Name, Spans: &classifier.SpansAnswer{Spans: spans}}}}, nil
		})
		if code := h.run("Ada\tL at ada@example.com", "spans", "--max", "5", "PII"); code != ExitOK || h.stdout.String() != "0\t5\tAda\\tL\n10\t25\tada@example.com\n" {
			t.Fatalf("code=%d stdout=%q stderr=%s", code, h.stdout.String(), h.stderr.String())
		}
		if m := h.lastCfg.Questions[0].Spans.Max; m == nil || *m != 5 {
			t.Fatalf("max = %v", m)
		}
		if code := h.run("nothing", "spans", "PII"); code != ExitFalse || h.stdout.Len() != 0 {
			t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
		}
		if code := h.run("nothing", "spans", "--json", "PII"); code != ExitFalse || !strings.Contains(h.stdout.String(), `"matches":[],"count":0`) {
			t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
		}
		if code := h.run("x\nnothing\n", "spans", "--lines", "PII"); code != ExitOK || h.stdout.String() != "Ada\\tL\tada@example.com\n\n" {
			t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
		}
	})

	t.Run("ask --multi and --spans", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			if req.Questions[0].MultiChoice == nil || req.Questions[1].Spans == nil {
				return classifier.Response{}, errors.New("unexpected question kinds")
			}
			return classifier.Response{Model: "d1.2", Answers: []classifier.Answer{
				{Name: "topics", MultiChoice: &classifier.MultiChoiceAnswer{Values: []classifier.Value{yes, no}}},
				{Name: "pii", Spans: &classifier.SpansAnswer{Spans: []classifier.SpanMatch{{Text: "Ada", End: 3}}}},
			}}, nil
		})
		if code := h.run("x", "ask", "--multi", "topics:politics,sports:Which topics?", "--spans", "pii:Names"); code != ExitOK || h.stdout.String() != "topics\tsports,politics\npii\tAda\n" {
			t.Fatalf("code=%d stdout=%q stderr=%s", code, h.stdout.String(), h.stderr.String())
		}
		if code := h.run("x", "ask", "--json", "--multi", "topics:politics,sports", "--spans", "pii:Names"); code != ExitOK ||
			!strings.Contains(h.stdout.String(), `"topics":{"type":"multi_choice","answer":["sports","politics"]`) ||
			!strings.Contains(h.stdout.String(), `"pii":{"type":"spans","matches":[{"text":"Ada","start":0,"end":3}],"count":1}`) {
			t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
		}
	})

	t.Run("extract --json includes Liquid text, unit, found", func(t *testing.T) {
		text, unit, found := "€1,200", "EUR", json.Number("0.97")
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			return classifier.Response{Model: "d1.2", Answers: []classifier.Answer{{Name: req.Questions[0].Name, Extraction: &classifier.ExtractionAnswer{
				Value: json.Number("1200"), Text: &text, Unit: &unit, Found: &found,
			}}}}, nil
		})
		if code := h.run("Total €1,200", "extract", "--type", "number", "--json", "Total"); code != ExitOK ||
			!strings.Contains(h.stdout.String(), `"value":1200`) || !strings.Contains(h.stdout.String(), `"text":"€1,200","unit":"EUR","found":0.97`) {
			t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
		}
	})
}

func TestModelsCommand(t *testing.T) {
	h := newHarness(echoAnswers)
	withConfig(h)
	h.env["LIQUID_API_KEY"] = "lq"
	if code := h.run("", "models"); code != ExitOK {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	out := h.stdout.String()
	for _, want := range []string{
		"config: /cfg/decide.toml",
		"jev     openrouter (system-one)  typesafe/jev-1.13   *        predicate, choice, score",
		"liquid  liquid                   d1.2                spans    predicate, choice, multi_choice, score, box, boxes, spans, extraction, estimate",
		"providers with API keys in the environment: liquid",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("models output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "secret") || strings.Contains(out, "printenv") || strings.Contains(out, "op read") {
		t.Fatalf("models output leaks secrets or commands:\n%s", out)
	}

	if code := h.run("", "models", "--json"); code != ExitOK {
		t.Fatalf("code=%d", code)
	}
	if strings.Contains(h.stdout.String(), "printenv") || strings.Contains(h.stdout.String(), "op read") {
		t.Fatalf("models --json prints credential commands: %s", h.stdout.String())
	}
	var doc ModelsOutputJSON
	if err := json.Unmarshal(h.stdout.Bytes(), &doc); err != nil || !doc.ConfigFound || doc.Default != "jev" || len(doc.Entries) != 3 {
		t.Fatalf("doc=%+v err=%v", doc, err)
	}
	if e := doc.Entries[0]; e.Name != "clef" || e.APIKeyFrom != "api_key_command" || strings.Join(e.Can, ",") != "predicate,choice,score,extraction,estimate,forecast" {
		t.Fatalf("clef entry = %+v", e)
	}

	if code := h.run("", "models", "--known"); code != ExitOK || !strings.Contains(h.stdout.String(), "d1.3-ultra") || !strings.Contains(h.stdout.String(), "pplx-decider-v1.3") {
		t.Fatalf("code=%d stdout=%s", code, h.stdout.String())
	}
}

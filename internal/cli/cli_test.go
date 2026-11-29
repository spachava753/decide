package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spachava753/gai"
	"github.com/spachava753/gai/x/classifier"

	"github.com/spachava753/decide/internal/provider"
)

type testHarness struct {
	app        *App
	stdout     *bytes.Buffer
	stderr     *bytes.Buffer
	files      map[string][]byte
	env        map[string]string
	lastCfg    provider.Config
	requests   []classifier.Request
	mu         sync.Mutex
	classifyFn func(context.Context, classifier.Request) (classifier.Response, error)
}

func newHarness(fn func(context.Context, classifier.Request) (classifier.Response, error)) *testHarness {
	h := &testHarness{
		stdout:     &bytes.Buffer{},
		stderr:     &bytes.Buffer{},
		files:      map[string][]byte{},
		env:        map[string]string{},
		classifyFn: fn,
	}
	h.app = &App{
		Stdin:  strings.NewReader(""),
		Stdout: h.stdout,
		Stderr: h.stderr,
		Getenv: func(k string) string { return h.env[k] },
		IsTTY:  func() bool { return false },
		ReadFile: func(path string) ([]byte, error) {
			data, ok := h.files[path]
			if !ok {
				return nil, fmt.Errorf("file not found: %s", path)
			}
			return data, nil
		},
		Resolve: func(cfg provider.Config) (provider.Resolved, error) {
			h.lastCfg = cfg
			model := cfg.Model
			if model == "" {
				model = "fake-model"
			}
			prov := cfg.Provider
			if prov == "" {
				prov = "fake"
			}
			return provider.Resolved{
				Provider: prov,
				Model:    model,
				Classifier: classifier.Func(func(ctx context.Context, req classifier.Request) (classifier.Response, error) {
					h.mu.Lock()
					h.requests = append(h.requests, req)
					h.mu.Unlock()
					return h.classifyFn(ctx, req)
				}),
			}, nil
		},
	}
	return h
}

func (h *testHarness) run(stdin string, args ...string) int {
	h.stdout.Reset()
	h.stderr.Reset()
	h.app.Stdin = strings.NewReader(stdin)
	return h.app.Run(context.Background(), args)
}

func TestYesCommand(t *testing.T) {
	t.Run("yes and no exit codes and plain output", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			prob := json.Number("0.82")
			if req.Input.Data == "plain note" {
				prob = "0.15"
			}
			return classifier.Response{
				Model: "gpt-6-luna",
				Answers: []classifier.Answer{{
					Name:      req.Questions[0].Name,
					Predicate: &classifier.PredicateAnswer{Probability: prob},
				}},
			}, nil
		})

		code := h.run("Unsubscribe from our weekly digest", "yes", "Is this a newsletter?")
		if code != ExitOK {
			t.Fatalf("got exit %d, want 0 (stderr: %s)", code, h.stderr.String())
		}
		if got := h.stdout.String(); got != "yes\n" {
			t.Fatalf("got stdout %q, want %q", got, "yes\n")
		}

		code = h.run("plain note", "yes", "Is this a newsletter?")
		if code != ExitFalse {
			t.Fatalf("got exit %d, want 1", code)
		}
		if got := h.stdout.String(); got != "no\n" {
			t.Fatalf("got stdout %q, want %q", got, "no\n")
		}
	})

	t.Run("exact decimal threshold, quiet, prob, and criteria", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			return classifier.Response{
				Model: "gpt-6-luna",
				Answers: []classifier.Answer{{
					Name:      req.Questions[0].Name,
					Predicate: &classifier.PredicateAnswer{Probability: "0.79999999999999999"},
				}},
			}, nil
		})

		code := h.run("hello", "yes", "-t", "0.8", "--prob", "--true", "Matches", "--false", "Does not match")
		if code != ExitFalse {
			t.Fatalf("got exit %d, want 1", code)
		}
		if got := h.stdout.String(); got != "0.79999999999999999\n" {
			t.Fatalf("got stdout %q", got)
		}
		q := h.requests[0].Questions[0]
		if q.Instructions != nil || q.Predicate.Criteria == nil || q.Predicate.Criteria.True != "Matches" || q.Predicate.Criteria.False != "Does not match" {
			t.Fatalf("unexpected question: %+v", q)
		}

		code = h.run("hello", "yes", "-t", "0.79999999999999999", "-q", "Question?")
		if code != ExitOK {
			t.Fatalf("got exit %d, want 0", code)
		}
		if h.stdout.Len() != 0 {
			t.Fatalf("expected empty stdout with --quiet, got %q", h.stdout.String())
		}
	})

	t.Run("json output preserves numbers and explicit zero tokens", func(t *testing.T) {
		conf := json.Number("0.94")
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			return classifier.Response{
				Model: "gpt-6-luna",
				Answers: []classifier.Answer{{
					Name:       req.Questions[0].Name,
					Predicate:  &classifier.PredicateAnswer{Probability: "0.9750"},
					Confidence: &conf,
				}},
				UsageMetadata: gai.Metadata{
					gai.UsageMetricInputTokens:      32,
					gai.UsageMetricGenerationTokens: 0,
				},
			}, nil
		})

		code := h.run("Buy now", "-p", "openai", "yes", "--json", "Is this spam?")
		if code != ExitOK {
			t.Fatalf("got exit %d, want 0 (stderr: %s)", code, h.stderr.String())
		}
		if h.lastCfg.Provider != "openai" {
			t.Fatalf("root -p flag not preserved, got %q", h.lastCfg.Provider)
		}
		raw := h.stdout.String()
		if !strings.Contains(raw, `"probability":0.9750`) || !strings.Contains(raw, `"output_tokens":0`) || !strings.Contains(raw, `"confidence":0.94`) {
			t.Fatalf("unexpected JSON: %s", raw)
		}
	})

	t.Run("refusal returns exit 4", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			return classifier.Response{
				Model:   "gpt-6-luna",
				Answers: []classifier.Answer{{Name: req.Questions[0].Name, Refused: true}},
			}, nil
		})

		code := h.run("bad input", "yes", "Is this ok?")
		if code != ExitRefused {
			t.Fatalf("got exit %d, want %d", code, ExitRefused)
		}
		if h.stdout.Len() != 0 {
			t.Fatalf("expected empty stdout on plain refusal, got %q", h.stdout.String())
		}
		if !strings.Contains(h.stderr.String(), "refused") {
			t.Fatalf("expected refusal message on stderr, got %q", h.stderr.String())
		}

		code = h.run("bad input", "yes", "--json", "Is this ok?")
		if code != ExitRefused {
			t.Fatalf("got exit %d, want %d", code, ExitRefused)
		}
		if !strings.Contains(h.stdout.String(), `"refused":true`) {
			t.Fatalf("expected refused JSON, got %s", h.stdout.String())
		}
	})
}

func TestChooseCommand(t *testing.T) {
	h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
		opts := req.Questions[0].Choice.Options
		return classifier.Response{
			Model: "gpt-6-luna",
			Answers: []classifier.Answer{{
				Name: req.Questions[0].Name,
				Choice: &classifier.ChoiceAnswer{
					Value: opts[0].Value,
					Probabilities: []classifier.ChoiceProbability{
						{Value: opts[0].Value, Probability: "0.91"},
						{Value: opts[1].Value, Probability: "0.09"},
					},
				},
			}},
		}, nil
	})

	code := h.run("Charge twice", "choose", "Route ticket", "-o", "billing=Refunds", "-o", "support=Help")
	if code != ExitOK {
		t.Fatalf("got exit %d, stderr: %s", code, h.stderr.String())
	}
	if got := h.stdout.String(); got != "billing\n" {
		t.Fatalf("got %q, want billing", got)
	}
	if desc := h.requests[0].Questions[0].Choice.Options[0].Description; desc != "Refunds" {
		t.Fatalf("expected description Refunds, got %v", desc)
	}

	code = h.run("Charge twice", "choose", "Route ticket", "--options", "billing,support", "--json")
	if code != ExitOK {
		t.Fatalf("got exit %d", code)
	}
	if !strings.Contains(h.stdout.String(), `"answer":"billing"`) || !strings.Contains(h.stdout.String(), `"probability":0.91`) {
		t.Fatalf("unexpected JSON: %s", h.stdout.String())
	}

	// Duplicate option rejected.
	code = h.run("x", "choose", "Pick", "--options", "a,a")
	if code != ExitUsage {
		t.Fatalf("got exit %d, want %d", code, ExitUsage)
	}
}

func TestScoreCommand(t *testing.T) {
	h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
		return classifier.Response{
			Model: "gpt-6-luna",
			Answers: []classifier.Answer{{
				Name: req.Questions[0].Name,
				Score: &classifier.ScoreAnswer{
					Score:         "1.730",
					Probabilities: []json.Number{"0.05", "0.17", "0.78"},
				},
			}},
		}, nil
	})

	code := h.run("Great product", "score", "Sentiment", "--levels", "bad,ok,great")
	if code != ExitOK {
		t.Fatalf("got exit %d, stderr: %s", code, h.stderr.String())
	}
	if got := h.stdout.String(); got != "1.730\n" {
		t.Fatalf("got %q, want 1.730", got)
	}

	code = h.run("Great product", "score", "Sentiment", "-l", "bad=Poor", "-l", "ok=Average", "-l", "great=Excellent", "--json")
	if code != ExitOK {
		t.Fatalf("got exit %d", code)
	}
	raw := h.stdout.String()
	if !strings.Contains(raw, `"score":1.730`) || !strings.Contains(raw, `"label":"great"`) {
		t.Fatalf("unexpected JSON: %s", raw)
	}
}

func TestExtractEstimateForecastBoxCommands(t *testing.T) {
	t.Run("extract scalar, list, and null", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			ext := req.Questions[0].Extraction
			var val any = "2026-11-19"
			if ext.Type == "list" {
				val = []any{"alice", "bob"}
			} else if req.Input.Data == "nothing here" {
				val = nil
			}
			return classifier.Response{
				Model: "@cf/cloudflare/clairic",
				Answers: []classifier.Answer{{
					Name: req.Questions[0].Name,
					Extraction: &classifier.ExtractionAnswer{
						Value: val,
						Span:  []int{0, 10},
					},
				}},
			}, nil
		})

		code := h.run("Due 2026-11-19", "extract", "--type", "date", "--name", "due", "Invoice due date")
		if code != ExitOK || h.stdout.String() != "2026-11-19\n" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, h.stdout.String(), h.stderr.String())
		}
		if h.lastCfg.Family != provider.FamilyClairic {
			t.Fatalf("expected FamilyClairic, got %v", h.lastCfg.Family)
		}

		code = h.run("Names: alice, bob", "extract", "--type", "list", "--items", "text", "List names")
		if code != ExitOK || h.stdout.String() != "alice\nbob\n" {
			t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
		}

		code = h.run("nothing here", "extract", "--type", "text", "--json", "Find code")
		if code != ExitOK || !strings.Contains(h.stdout.String(), `"value":null`) {
			t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
		}
	})

	t.Run("estimate passes json.Number bounds and formats stats", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			est := req.Questions[0].Estimate
			if _, ok := est.Min.(json.Number); !ok {
				return classifier.Response{}, fmt.Errorf("Min is %T, want json.Number", est.Min)
			}
			if est.Step != nil {
				if _, ok := est.Step.(json.Number); !ok {
					return classifier.Response{}, fmt.Errorf("Step is %T, want json.Number", est.Step)
				}
			}
			return classifier.Response{
				Model: "@cf/cloudflare/clairic",
				Answers: []classifier.Answer{{
					Name: req.Questions[0].Name,
					Estimate: &classifier.EstimateAnswer{
						Value: json.Number("30"),
						P10:   json.Number("21"),
						P90:   json.Number("38"),
					},
				}},
			}, nil
		})

		code := h.run("Net 30", "estimate", "--min", "0", "--max", "120", "--step", "1", "Days until payment")
		if code != ExitOK || h.stdout.String() != "30\n" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, h.stdout.String(), h.stderr.String())
		}

		code = h.run("Net 30", "estimate", "--min", "0", "--max", "120", "--json", "Days until payment")
		if code != ExitOK || !strings.Contains(h.stdout.String(), `"p10":21`) || !strings.Contains(h.stdout.String(), `"p90":38`) {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, h.stdout.String(), h.stderr.String())
		}
	})

	t.Run("estimate supports ISO date bounds and month step", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			est := req.Questions[0].Estimate
			if est.Min != "2026-01-01" || est.Max != "2026-12-31" || est.Step != "month" {
				return classifier.Response{}, fmt.Errorf("unexpected date grid: %+v", est)
			}
			return classifier.Response{
				Model: "@cf/cloudflare/clairic",
				Answers: []classifier.Answer{{
					Name:     req.Questions[0].Name,
					Estimate: &classifier.EstimateAnswer{Value: "2026-06-15"},
				}},
			}, nil
		})
		code := h.run("Ships mid-year", "estimate", "--min", "2026-01-01", "--max", "2026-12-31", "--step", "month", "Launch date")
		if code != ExitOK || h.stdout.String() != "2026-06-15\n" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, h.stdout.String(), h.stderr.String())
		}
	})

	t.Run("forecast prints steps", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			return classifier.Response{
				Model: "@cf/cloudflare/clairic",
				Answers: []classifier.Answer{{
					Name: req.Questions[0].Name,
					Forecast: &classifier.ForecastAnswer{
						Value: []any{json.Number("10"), json.Number("20")},
						Steps: []classifier.EstimateAnswer{
							{Value: json.Number("10")},
							{Value: json.Number("20")},
						},
					},
				}},
			}, nil
		})

		code := h.run("Traffic", "forecast", "--min", "0", "--max", "100", "--horizon", "2", "--interval", "day", "Daily visits")
		if code != ExitOK || h.stdout.String() != "10\n20\n" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, h.stdout.String(), h.stderr.String())
		}
	})

	t.Run("box requires media and prints coordinates", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			return classifier.Response{
				Model: "jev-1.14.0",
				Answers: []classifier.Answer{{
					Name: req.Questions[0].Name,
					Box:  &classifier.BoxAnswer{Top: "0.25", Bottom: "0.82", Left: "0.44", Right: "0.84"},
				}},
			}, nil
		})
		h.files["kitchen.png"] = []byte("\x89PNG\r\n\x1a\nfake")
		h.app.IsTTY = func() bool { return true }

		code := h.run("", "box", "Find the mug")
		if code != ExitUsage {
			t.Fatalf("expected ExitUsage without --media, got %d", code)
		}

		code = h.run("", "box", "--media", "kitchen.png", "Find the mug")
		if code != ExitOK || h.stdout.String() != "0.25 0.82 0.44 0.84\n" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, h.stdout.String(), h.stderr.String())
		}
		if h.lastCfg.Family != provider.FamilyBox {
			t.Fatalf("expected FamilyBox, got %v", h.lastCfg.Family)
		}
	})
}

func TestAskCommand(t *testing.T) {
	t.Run("inline flags preserve order and handle colons in instructions", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			return classifier.Response{
				Model: "gpt-6-luna",
				Answers: []classifier.Answer{
					{Name: "refund", Predicate: &classifier.PredicateAnswer{Probability: "0.95"}},
					{Name: "team", Choice: &classifier.ChoiceAnswer{
						Value: classifier.StringValue("billing"),
						Probabilities: []classifier.ChoiceProbability{
							{Value: classifier.StringValue("billing"), Probability: "0.9"},
							{Value: classifier.StringValue("support"), Probability: "0.1"},
						},
					}},
					{Name: "urgency", Score: &classifier.ScoreAnswer{
						Score:         "1.8",
						Probabilities: []json.Number{"0.0", "0.2", "0.8"},
					}},
				},
			}, nil
		})

		code := h.run("HTTP: 500 on refund!", "ask",
			"--yes", "refund:Does this mention HTTP: 500 or a refund?",
			"--choose", "team:billing,support:Which team?",
			"--score", "urgency:low,med,high:How urgent?",
		)
		if code != ExitOK {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		want := "refund\tyes\nteam\tbilling\nurgency\t1.8\n"
		if h.stdout.String() != want {
			t.Fatalf("got:\n%s\nwant:\n%s", h.stdout.String(), want)
		}
		if h.requests[0].Questions[0].Instructions != "Does this mention HTTP: 500 or a refund?" {
			t.Fatalf("unexpected instructions: %v", h.requests[0].Questions[0].Instructions)
		}

		// JSON output preserves question order.
		code = h.run("HTTP: 500 on refund!", "ask", "--json",
			"--yes", "refund:Refund?",
			"--choose", "team:billing,support:Which team?",
			"--score", "urgency:low,med,high:How urgent?",
		)
		if code != ExitOK {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		raw := h.stdout.String()
		iRefund := strings.Index(raw, `"refund":`)
		iTeam := strings.Index(raw, `"team":`)
		iUrgency := strings.Index(raw, `"urgency":`)
		if !(iRefund > 0 && iRefund < iTeam && iTeam < iUrgency) {
			t.Fatalf("answers not in request order: %s", raw)
		}
	})

	t.Run("JSON spec decodes Estimate bounds as json.Number and supports null extraction", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			est := req.Questions[1].Estimate
			if _, ok := est.Min.(json.Number); !ok {
				return classifier.Response{}, fmt.Errorf("Estimate.Min is %T, want json.Number", est.Min)
			}
			return classifier.Response{
				Model: "@cf/cloudflare/clairic",
				Answers: []classifier.Answer{
					{Name: "due", Extraction: &classifier.ExtractionAnswer{Value: nil}},
					{Name: "days", Estimate: &classifier.EstimateAnswer{Value: json.Number("30")}},
				},
			}, nil
		})
		h.files["q.json"] = []byte(`{
			"questions": [
				{"name": "due", "instructions": "Due date", "extraction": {"type": "date"}},
				{"name": "days", "instructions": "Days", "estimate": {"min": 0, "max": 90, "step": 1}}
			]
		}`)

		code := h.run("Invoice text", "ask", "-Q", "q.json", "--json")
		if code != ExitOK {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		if !strings.Contains(h.stdout.String(), `"value":null`) {
			t.Fatalf("expected explicit null value in JSON: %s", h.stdout.String())
		}
	})

	t.Run("rejects unknown JSON fields", func(t *testing.T) {
		h := newHarness(nil)
		code := h.run("hello", "ask", "--questions-json", `[{"name":"a","unknown_field":1}]`)
		if code != ExitUsage {
			t.Fatalf("got exit %d, want %d", code, ExitUsage)
		}
	})
}

func TestBatchModesAndConcurrency(t *testing.T) {
	t.Run("lines mode with concurrency preserves order", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			s := req.Input.Data.(string)
			// Delay earlier lines longer so goroutines finish out of order.
			if s == "first" {
				time.Sleep(25 * time.Millisecond)
			} else if s == "second" {
				time.Sleep(10 * time.Millisecond)
			}
			prob := json.Number("0.1")
			if s == "first" || s == "third" {
				prob = "0.9"
			}
			return classifier.Response{
				Model: "gpt-6-luna",
				Answers: []classifier.Answer{{
					Name:      req.Questions[0].Name,
					Predicate: &classifier.PredicateAnswer{Probability: prob},
				}},
			}, nil
		})

		code := h.run("first\nsecond\nthird\n", "yes", "--lines", "-c", "3", "Match?")
		if code != ExitOK {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		if got := h.stdout.String(); got != "yes\nno\nyes\n" {
			t.Fatalf("got %q, want yes/no/yes in order", got)
		}
	})

	t.Run("ndjson with nested --field and --filter emits original JSON lines", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			prob := json.Number("0.2")
			if strings.Contains(req.Input.Data.(string), "refund") {
				prob = "0.95"
			}
			return classifier.Response{
				Model: "gpt-6-luna",
				Answers: []classifier.Answer{{
					Name:      req.Questions[0].Name,
					Predicate: &classifier.PredicateAnswer{Probability: prob},
				}},
			}, nil
		})

		in := `{"id":1,"msg":{"body":"Please refund me"}}` + "\n" +
			`{"id":2,"msg":{"body":"How do I sign in?"}}` + "\n" +
			`{"id":3,"msg":{"body":"Need a refund asap"}}` + "\n"

		code := h.run(in, "yes", "--ndjson", "--field", "msg.body", "--filter", "Asks for refund?")
		if code != ExitOK {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		want := `{"id":1,"msg":{"body":"Please refund me"}}` + "\n" +
			`{"id":3,"msg":{"body":"Need a refund asap"}}` + "\n"
		if h.stdout.String() != want {
			t.Fatalf("got:\n%s\nwant:\n%s", h.stdout.String(), want)
		}
	})

	t.Run("continue-on-error emits error line and keeps going", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			if req.Input.Data == "boom" {
				return classifier.Response{}, &gai.ApiErr{Provider: classifier.ProviderOpenAI, StatusCode: 500, Message: "internal error"}
			}
			return classifier.Response{
				Model: "gpt-6-luna",
				Answers: []classifier.Answer{{
					Name:      req.Questions[0].Name,
					Predicate: &classifier.PredicateAnswer{Probability: "0.9"},
				}},
			}, nil
		})

		code := h.run("ok1\nboom\nok2\n", "yes", "--lines", "--json", "--continue-on-error", "Good?")
		if code != ExitError {
			t.Fatalf("got exit %d, want %d", code, ExitError)
		}
		lines := strings.Split(strings.TrimSpace(h.stdout.String()), "\n")
		if len(lines) != 3 {
			t.Fatalf("expected 3 NDJSON lines, got %d: %s", len(lines), h.stdout.String())
		}
		if !strings.Contains(lines[1], `"error":"openai_decisions API error (500): internal error"`) {
			t.Fatalf("unexpected error line: %s", lines[1])
		}
		if !strings.Contains(lines[2], `"answer":"yes"`) {
			t.Fatalf("expected line 3 to succeed: %s", lines[2])
		}
	})

	t.Run("ask batch mode emits TSV in plain mode and NDJSON in --json mode", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			s := req.Input.Data.(string)
			prob := json.Number("0.1")
			team := "support"
			if strings.Contains(s, "refund") {
				prob = "0.9"
				team = "billing"
			}
			return classifier.Response{
				Model: "gpt-6-luna",
				Answers: []classifier.Answer{
					{Name: "refund", Predicate: &classifier.PredicateAnswer{Probability: prob}},
					{Name: "team", Choice: &classifier.ChoiceAnswer{
						Value: classifier.StringValue(team),
						Probabilities: []classifier.ChoiceProbability{
							{Value: classifier.StringValue("billing"), Probability: prob},
							{Value: classifier.StringValue("support"), Probability: "0.1"},
						},
					}},
				},
			}, nil
		})

		code := h.run("refund please\nlogin bug\n", "ask", "--lines",
			"--yes", "refund:Refund?",
			"--choose", "team:billing,support:Team?",
		)
		if code != ExitOK {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		if got := h.stdout.String(); got != "yes\tbilling\nno\tsupport\n" {
			t.Fatalf("got %q", got)
		}

		code = h.run("refund please\nlogin bug\n", "ask", "--lines", "--json",
			"--yes", "refund:Refund?",
			"--choose", "team:billing,support:Team?",
		)
		if code != ExitOK {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		lines := strings.Split(strings.TrimSpace(h.stdout.String()), "\n")
		if len(lines) != 2 || !strings.Contains(lines[0], `"index":0`) || !strings.Contains(lines[1], `"index":1`) {
			t.Fatalf("unexpected NDJSON: %s", h.stdout.String())
		}
	})
}

func TestInputModesHeadersAndErrors(t *testing.T) {
	t.Run("TTY with no input fails fast without hanging", func(t *testing.T) {
		h := newHarness(nil)
		h.app.IsTTY = func() bool { return true }
		code := h.run("", "yes", "Question?")
		if code != ExitUsage {
			t.Fatalf("got exit %d, want %d", code, ExitUsage)
		}
		if !strings.Contains(h.stderr.String(), "no input provided") {
			t.Fatalf("unexpected stderr: %s", h.stderr.String())
		}
	})

	t.Run("json-input preserves large integer precision, headers, safety-id, and timeout", func(t *testing.T) {
		var hasDeadline bool
		h := newHarness(func(ctx context.Context, req classifier.Request) (classifier.Response, error) {
			_, hasDeadline = ctx.Deadline()
			return classifier.Response{
				Model: "gpt-6-luna",
				Answers: []classifier.Answer{{
					Name:      req.Questions[0].Name,
					Predicate: &classifier.PredicateAnswer{Probability: "0.8"},
				}},
			}, nil
		})

		code := h.run(`{"id":9007199254740993,"msg":"hi"}`, "yes",
			"--json-input",
			"--timeout", "5s",
			"--safety-id", "user-42",
			"-H", "X-Custom: val1",
			"Is this a greeting?",
		)
		if code != ExitOK {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		if !hasDeadline {
			t.Fatalf("expected context deadline from --timeout")
		}
		req := h.requests[0]
		obj := req.Input.Data.(map[string]any)
		if n, ok := obj["id"].(json.Number); !ok || n.String() != "9007199254740993" {
			t.Fatalf("expected exact json.Number, got %T (%v)", obj["id"], obj["id"])
		}
		if req.SafetyIdentifier != "user-42" {
			t.Fatalf("expected safety_identifier user-42, got %q", req.SafetyIdentifier)
		}
		if req.Headers.Get("X-Custom") != "val1" {
			t.Fatalf("expected header X-Custom=val1, got %v", req.Headers)
		}
	})

	t.Run("API error and validation error exit codes", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			return classifier.Response{}, &gai.ApiErr{
				Provider:   classifier.ProviderOpenAI,
				StatusCode: http.StatusUnauthorized,
				Message:    "invalid api key",
			}
		})
		code := h.run("hi", "yes", "Greeting?")
		if code != ExitError {
			t.Fatalf("got %d, want %d", code, ExitError)
		}
		if !strings.Contains(h.stderr.String(), "openai_decisions API error (401): invalid api key") {
			t.Fatalf("unexpected stderr: %s", h.stderr.String())
		}

		h2 := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			return classifier.Response{}, gai.InvalidParameterErr{Parameter: "Model", Reason: "bad model"}
		})
		if code := h2.run("hi", "yes", "Greeting?"); code != ExitUsage {
			t.Fatalf("got %d, want %d", code, ExitUsage)
		}
	})

	t.Run("help and version", func(t *testing.T) {
		h := newHarness(nil)
		if code := h.run("", "--version"); code != ExitOK || !strings.Contains(h.stdout.String(), "decide ") {
			t.Fatalf("version failed: code=%d out=%q", code, h.stdout.String())
		}
		for _, sub := range []string{"yes", "choose", "score", "extract", "estimate", "forecast", "box", "ask", "skills"} {
			if code := h.run("", sub, "--help"); code != ExitOK || !strings.Contains(h.stdout.String(), "Usage:") {
				t.Fatalf("%s --help failed: code=%d out=%q", sub, code, h.stdout.String())
			}
		}
		if code := h.run("", "bogus"); code != ExitUsage {
			t.Fatalf("unknown command expected ExitUsage, got %d", code)
		}
	})

	t.Run("media attaches audio and video blocks cleanly", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			return classifier.Response{
				Model: "@cf/cloudflare/clef-omni",
				Answers: []classifier.Answer{{
					Name:      req.Questions[0].Name,
					Predicate: &classifier.PredicateAnswer{Probability: "0.75"},
				}},
			}, nil
		})
		h.files["clip.mp4"] = []byte("fake-mp4-bytes")
		h.files["voice.mp3"] = []byte("fake-mp3-bytes")
		h.app.IsTTY = func() bool { return true }

		code := h.run("", "yes", "--media", "voice.mp3", "--media", "clip.mp4", "Contains speech?")
		if code != ExitOK {
			t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
		}
		media := h.requests[0].Input.Media
		if len(media) != 2 || media[0].ModalityType != gai.Audio || media[1].ModalityType != gai.Video {
			t.Fatalf("unexpected media blocks: %+v", media)
		}
	})

	t.Run("file input and explicit empty --input", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			return classifier.Response{
				Model: "gpt-6-luna",
				Answers: []classifier.Answer{{
					Name:      req.Questions[0].Name,
					Predicate: &classifier.PredicateAnswer{Probability: "0.6"},
				}},
			}, nil
		})
		h.files["doc.txt"] = []byte("file contents")
		h.app.IsTTY = func() bool { return true }

		if code := h.run("", "yes", "-f", "doc.txt", "Has text?"); code != ExitOK {
			t.Fatalf("file input failed: code=%d stderr=%s", code, h.stderr.String())
		}
		if h.requests[0].Input.Data != "file contents" {
			t.Fatalf("unexpected input data: %v", h.requests[0].Input.Data)
		}

		if code := h.run("", "yes", "-i", "", "Is empty?"); code != ExitOK {
			t.Fatalf("explicit empty -i failed: code=%d stderr=%s", code, h.stderr.String())
		}
		if h.requests[1].Input.Data != "" {
			t.Fatalf("expected empty string, got %#v", h.requests[1].Input.Data)
		}
	})

	t.Run("errors propagate properly", func(t *testing.T) {
		h := newHarness(func(_ context.Context, req classifier.Request) (classifier.Response, error) {
			return classifier.Response{}, errors.New("network down")
		})
		if code := h.run("hi", "yes", "Q?"); code != ExitError {
			t.Fatalf("got %d, want %d", code, ExitError)
		}
	})
}

func TestSkillsCommand(t *testing.T) {
	h := newHarness(nil)

	if code := h.run("", "skills", "list"); code != ExitOK || !strings.Contains(h.stdout.String(), "core") {
		t.Fatalf("skills list failed: code=%d out=%q stderr=%q", code, h.stdout.String(), h.stderr.String())
	}
	if code := h.run("", "skills", "list", "--json"); code != ExitOK || !strings.Contains(h.stdout.String(), `"name":"core"`) {
		t.Fatalf("skills list --json failed: code=%d out=%q", code, h.stdout.String())
	}
	if code := h.run("", "skills", "get", "core"); code != ExitOK || !strings.Contains(h.stdout.String(), "# decide core") {
		t.Fatalf("skills get core failed: code=%d out=%q", code, h.stdout.String())
	}
	if code := h.run("", "skills", "get", "core", "--full"); code != ExitOK || !strings.Contains(h.stdout.String(), "# Reference: Pipeline") {
		t.Fatalf("skills get core --full failed: code=%d", code)
	}
	if code := h.run("", "skills", "get", "core", "--ref", "commands"); code != ExitOK || !strings.Contains(h.stdout.String(), "Exit codes") {
		t.Fatalf("skills get core --ref commands failed: code=%d out=%q", code, h.stdout.String())
	}
	if code := h.run("", "skills", "get", "core", "--ref", "commands", "--json"); code != ExitOK || !strings.Contains(h.stdout.String(), `"ref":"commands"`) {
		t.Fatalf("skills get --json failed: code=%d out=%q", code, h.stdout.String())
	}
	if code := h.run("", "skills", "get", "nonexistent"); code != ExitUsage {
		t.Fatalf("expected ExitUsage for unknown skill, got %d", code)
	}
	if code := h.run("", "skills", "get", "core", "--full", "--ref", "commands"); code != ExitUsage {
		t.Fatalf("expected ExitUsage for --full + --ref, got %d", code)
	}
}

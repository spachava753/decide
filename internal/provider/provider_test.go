package provider

import (
	"errors"
	"strings"
	"testing"

	"github.com/spachava753/gai/x/classifier"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func q(kind classifier.QuestionKind) classifier.Question {
	out := classifier.Question{Name: string(kind), Instructions: "x"}
	switch kind {
	case classifier.KindPredicate:
		out.Predicate = &classifier.Predicate{}
	case classifier.KindChoice:
		out.Choice = &classifier.Choice{}
	case classifier.KindMultiChoice:
		out.MultiChoice = &classifier.MultiChoice{}
	case classifier.KindScore:
		out.Score = &classifier.Score{}
	case classifier.KindBox:
		out.Box = &classifier.Box{}
	case classifier.KindBoxes:
		out.Boxes = &classifier.Boxes{}
	case classifier.KindSpans:
		out.Spans = &classifier.Spans{}
	case classifier.KindExtraction:
		out.Extraction = &classifier.Extraction{Type: "text"}
	case classifier.KindEstimate:
		out.Estimate = &classifier.Estimate{}
	case classifier.KindForecast:
		out.Forecast = &classifier.Forecast{}
	}
	return out
}

func qs(kinds ...classifier.QuestionKind) []classifier.Question {
	var out []classifier.Question
	for _, k := range kinds {
		out = append(out, q(k))
	}
	return out
}

func TestResolveAutoDetectAndDefaults(t *testing.T) {
	all := map[string]string{
		"OPENAI_API_KEY":        "sk-test",
		"CLOUDFLARE_ACCOUNT_ID": "acc",
		"CLOUDFLARE_API_TOKEN":  "tok",
		"TYPESAFE_API_KEY":      "ts",
		"PERPLEXITY_API_KEY":    "pplx",
		"LIQUID_API_KEY":        "lq",
	}
	cases := []struct {
		name          string
		env           map[string]string
		kinds         []classifier.QuestionKind
		provider, mdl string
	}{
		{"standard prefers openai", all, []classifier.QuestionKind{classifier.KindPredicate}, OpenAI, DefaultOpenAIModel},
		{"extraction prefers clairic", all, []classifier.QuestionKind{classifier.KindExtraction}, Cloudflare, DefaultCloudflareClairicModel},
		{"extraction falls back to liquid", map[string]string{"OPENAI_API_KEY": "x", "LIQUID_API_KEY": "lq"}, []classifier.QuestionKind{classifier.KindExtraction}, Liquid, DefaultLiquidModel},
		{"forecast needs clairic", all, []classifier.QuestionKind{classifier.KindForecast}, Cloudflare, DefaultCloudflareClairicModel},
		{"box prefers typesafe jev-1.14", all, []classifier.QuestionKind{classifier.KindBox}, TypeSafe, DefaultTypeSafeBoxModel},
		{"box falls back to liquid", map[string]string{"LIQUID_API_KEY": "lq", "OPENAI_API_KEY": "x"}, []classifier.QuestionKind{classifier.KindBox}, Liquid, DefaultLiquidModel},
		{"boxes needs liquid", all, []classifier.QuestionKind{classifier.KindBoxes}, Liquid, DefaultLiquidModel},
		{"multi-choice needs liquid", all, []classifier.QuestionKind{classifier.KindMultiChoice}, Liquid, DefaultLiquidModel},
		{"spans prefers perplexity v1.3", all, []classifier.QuestionKind{classifier.KindSpans}, Perplexity, DefaultPerplexitySpansModel},
		{"predicate plus extraction needs liquid", all, []classifier.QuestionKind{classifier.KindPredicate, classifier.KindExtraction}, Liquid, DefaultLiquidModel},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Resolve(Config{Questions: qs(tc.kinds...), Getenv: envMap(tc.env)})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if res.Provider != tc.provider || res.Model != tc.mdl {
				t.Fatalf("got (%q, %q), want (%q, %q)", res.Provider, res.Model, tc.provider, tc.mdl)
			}
		})
	}

	t.Run("env DECIDE_PROVIDER and DECIDE_MODEL override defaults", func(t *testing.T) {
		res, err := Resolve(Config{
			Questions: qs(classifier.KindPredicate),
			Getenv: envMap(map[string]string{
				"DECIDE_PROVIDER":    "perplexity",
				"DECIDE_MODEL":       "custom-model",
				"PERPLEXITY_API_KEY": "pplx-test",
			}),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Provider != Perplexity || res.Model != "custom-model" {
			t.Fatalf("got (%q, %q)", res.Provider, res.Model)
		}
	})

	t.Run("openrouter routes by model prefix and api", func(t *testing.T) {
		env := envMap(map[string]string{"OPENROUTER_API_KEY": "or-test"})
		for _, tc := range []struct {
			model, api string
			want       string
		}{
			{"", "", "*classifier.TypeSafe"},
			{"perplexity/pplx-decider-v1.2", "", "*classifier.Perplexity"},
			{"liquid/d1.2", "", "*classifier.Perplexity"},
			{"typesafe/jev-1.13", APIDecisions, "*classifier.Perplexity"},
		} {
			cfg := Config{Questions: qs(classifier.KindPredicate), Getenv: env}
			if tc.api != "" {
				cfg.Entry = &Entry{Name: "or", Provider: OpenRouter, Model: tc.model, API: tc.api}
			} else {
				cfg.Provider, cfg.Model = OpenRouter, tc.model
			}
			res, err := Resolve(cfg)
			if err != nil {
				t.Fatalf("%s: unexpected error: %v", tc.model, err)
			}
			got := "*classifier.TypeSafe"
			if _, ok := res.Classifier.(*classifier.Perplexity); ok {
				got = "*classifier.Perplexity"
			}
			if got != tc.want {
				t.Fatalf("%s/%s: got %s, want %s", tc.model, tc.api, got, tc.want)
			}
		}
	})

	t.Run("liquid builds a liquid client", func(t *testing.T) {
		res, err := Resolve(Config{Provider: Liquid, Questions: qs(classifier.KindSpans), Getenv: envMap(map[string]string{"LIQUID_API_KEY": "lq"})})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, ok := res.Classifier.(*classifier.Liquid); !ok || res.Model != DefaultLiquidModel {
			t.Fatalf("got %T %q", res.Classifier, res.Model)
		}
	})
}

func TestResolveEntries(t *testing.T) {
	t.Run("entry credential commands; flags override model", func(t *testing.T) {
		var ran []string
		res, err := Resolve(Config{
			Entry: &Entry{
				Name: "clef", Provider: Cloudflare, Model: "@cf/cloudflare/clef",
				APIKeyCommand: "fetch-token", AccountIDCommand: "fetch-account",
			},
			Model:     "@cf/cloudflare/clef-flash",
			Questions: qs(classifier.KindPredicate),
			Getenv:    envMap(map[string]string{"DECIDE_MODEL": "ignored"}),
			RunCommand: func(command string) (string, error) {
				ran = append(ran, command)
				return "  value\n", nil
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Entry != "clef" || res.Model != "@cf/cloudflare/clef-flash" || strings.Join(ran, ",") != "fetch-token,fetch-account" {
			t.Fatalf("got %+v ran %v", res, ran)
		}
	})

	t.Run("entry without a command uses the provider's env var", func(t *testing.T) {
		_, err := Resolve(Config{Entry: &Entry{Name: "l", Provider: Liquid}, Questions: qs(classifier.KindPredicate), Getenv: envMap(nil),
			RunCommand: func(string) (string, error) { t.Fatal("no command configured"); return "", nil }})
		if err == nil || !strings.Contains(err.Error(), "LIQUID_API_KEY") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("capability check runs before any command", func(t *testing.T) {
		called := false
		_, err := Resolve(Config{
			Entry:     &Entry{Name: "jev", Provider: OpenRouter, Model: "typesafe/jev-1.13", APIKeyCommand: "fetch"},
			Questions: qs(classifier.KindSpans),
			RunCommand: func(string) (string, error) {
				called = true
				return "k", nil
			},
		})
		var capErr *CapabilityError
		if !errors.As(err, &capErr) || called {
			t.Fatalf("got err %v, command ran %v", err, called)
		}
		msg := err.Error()
		for _, want := range []string{`model entry "jev"`, "can't do spans questions", "liquid d1.2", "perplexity pplx-decider-v1.3"} {
			if !strings.Contains(msg, want) {
				t.Fatalf("message %q missing %q", msg, want)
			}
		}
	})

	t.Run("command errors name the entry and field, not the command", func(t *testing.T) {
		_, err := Resolve(Config{
			Entry:      &Entry{Name: "o", Provider: OpenAI, APIKeyCommand: "curl https://x/?token=hunter2"},
			Questions:  qs(classifier.KindPredicate),
			RunCommand: func(string) (string, error) { return "", errors.New("exited with status 1: not signed in") },
		})
		if err == nil || err.Error() != `model entry "o": api_key_command exited with status 1: not signed in` {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("empty output is an error", func(t *testing.T) {
		_, err := Resolve(Config{
			Entry:      &Entry{Name: "cf", Provider: Cloudflare, APIKeyCommand: "a", AccountIDCommand: "b"},
			Questions:  qs(classifier.KindPredicate),
			RunCommand: func(c string) (string, error) { return map[string]string{"a": "tok", "b": " \n"}[c], nil },
		})
		if err == nil || err.Error() != `model entry "cf": account_id_command printed nothing on standard output` {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestCapability(t *testing.T) {
	cases := []struct {
		provider, api, model string
		kind                 classifier.QuestionKind
		want                 Support
	}{
		{OpenAI, "", "gpt-6-luna", classifier.KindPredicate, SupportYes},
		{OpenAI, "", "gpt-6-luna", classifier.KindSpans, SupportProtocol},
		{OpenAI, "", "future-model", classifier.KindChoice, SupportUnknown},
		{TypeSafe, "", "jev-1.13.0", classifier.KindBox, SupportModel},
		{TypeSafe, "", "jev-1.14.0", classifier.KindBox, SupportYes},
		{TypeSafe, "", "jev-1.14.0", classifier.KindBoxes, SupportProtocol},
		{Perplexity, "", "pplx-decider-v1.3", classifier.KindSpans, SupportYes},
		{Perplexity, "", "pplx-decider-v1.1-27b", classifier.KindSpans, SupportModel},
		{Perplexity, "", "pplx-decider-v9", classifier.KindSpans, SupportUnknown},
		{Cloudflare, "", "@cf/cloudflare/clef", classifier.KindExtraction, SupportModel},
		{Cloudflare, "", "@cf/cloudflare/clairic", classifier.KindPredicate, SupportModel},
		{Cloudflare, "", "@cf/cloudflare/clairic", classifier.KindForecast, SupportYes},
		{Liquid, "", "d1.2", classifier.KindBoxes, SupportYes},
		{Liquid, "", "d1.2", classifier.KindForecast, SupportProtocol},
		{Liquid, "", "d1", classifier.KindSpans, SupportModel},
		{OpenRouter, "", "typesafe/jev-1.13", classifier.KindBox, SupportModel},
		{OpenRouter, "", "typesafe/jev-1.14", classifier.KindBox, SupportUnknown},
		{OpenRouter, "", "perplexity/pplx-decider-v1.3", classifier.KindSpans, SupportModel},
		{OpenRouter, "", "liquid/d1.2", classifier.KindMultiChoice, SupportProtocol},
		{OpenRouter, APIDecisions, "typesafe/jev-1.13", classifier.KindScore, SupportYes},
	}
	for _, tc := range cases {
		if got := Capability(tc.provider, tc.api, tc.model, tc.kind); got != tc.want {
			t.Errorf("Capability(%s, %q, %s, %s) = %v, want %v", tc.provider, tc.api, tc.model, tc.kind, got, tc.want)
		}
	}
}

func TestResolveErrors(t *testing.T) {
	t.Run("missing credentials", func(t *testing.T) {
		_, err := Resolve(Config{Questions: qs(classifier.KindPredicate), Getenv: envMap(nil)})
		if err == nil || !strings.Contains(err.Error(), "no provider configured") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("no configured provider can do the kind", func(t *testing.T) {
		_, err := Resolve(Config{Questions: qs(classifier.KindMultiChoice), Getenv: envMap(map[string]string{"OPENAI_API_KEY": "x"})})
		if err == nil || !strings.Contains(err.Error(), "can do multi-choice") || !strings.Contains(err.Error(), "configured: openai") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("explicit provider that can't do the kind", func(t *testing.T) {
		_, err := Resolve(Config{Provider: OpenAI, Questions: qs(classifier.KindBox), Getenv: envMap(map[string]string{"OPENAI_API_KEY": "x"})})
		var capErr *CapabilityError
		if !errors.As(err, &capErr) || capErr.Support != SupportProtocol || !strings.Contains(err.Error(), `model "gpt-6-luna" (openai) can't do box questions`) {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("missing cloudflare account id", func(t *testing.T) {
		_, err := Resolve(Config{
			Provider:  Cloudflare,
			Questions: qs(classifier.KindPredicate),
			Getenv:    envMap(map[string]string{"CLOUDFLARE_API_TOKEN": "tok"}),
		})
		if err == nil || !strings.Contains(err.Error(), "CLOUDFLARE_ACCOUNT_ID") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("unknown provider", func(t *testing.T) {
		_, err := Resolve(Config{Provider: "bogus", Getenv: envMap(nil)})
		if err == nil || !strings.Contains(err.Error(), "unknown provider") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestModelsThatCanUnique(t *testing.T) {
	for _, k := range AllKinds {
		seen := map[string]bool{}
		for _, m := range ModelsThatCan(k) {
			if seen[m] {
				t.Fatalf("%s: duplicate %q", k, m)
			}
			seen[m] = true
		}
	}
}

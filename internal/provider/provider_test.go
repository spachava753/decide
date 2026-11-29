package provider

import (
	"strings"
	"testing"

	"github.com/spachava753/gai/x/classifier"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestResolveAutoDetectAndDefaults(t *testing.T) {
	t.Run("prefers openai when multiple standard keys set", func(t *testing.T) {
		res, err := Resolve(Config{
			Family: FamilyStandard,
			Getenv: envMap(map[string]string{
				"OPENAI_API_KEY":        "sk-test",
				"CLOUDFLARE_ACCOUNT_ID": "acc",
				"CLOUDFLARE_API_TOKEN":  "tok",
			}),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Provider != OpenAI || res.Model != DefaultOpenAIModel {
			t.Fatalf("got (%q, %q), want (%q, %q)", res.Provider, res.Model, OpenAI, DefaultOpenAIModel)
		}
	})

	t.Run("auto-selects cloudflare clairic for clairic family", func(t *testing.T) {
		res, err := Resolve(Config{
			Family: FamilyClairic,
			Getenv: envMap(map[string]string{
				"OPENAI_API_KEY":        "sk-test",
				"CLOUDFLARE_ACCOUNT_ID": "acc",
				"CLOUDFLARE_API_TOKEN":  "tok",
			}),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Provider != Cloudflare || res.Model != DefaultCloudflareClairicModel {
			t.Fatalf("got (%q, %q), want (%q, %q)", res.Provider, res.Model, Cloudflare, DefaultCloudflareClairicModel)
		}
	})

	t.Run("auto-selects typesafe jev-1.14 for box family", func(t *testing.T) {
		res, err := Resolve(Config{
			Family: FamilyBox,
			Getenv: envMap(map[string]string{
				"OPENAI_API_KEY":   "sk-test",
				"TYPESAFE_API_KEY": "ts-test",
			}),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Provider != TypeSafe || res.Model != DefaultTypeSafeBoxModel {
			t.Fatalf("got (%q, %q), want (%q, %q)", res.Provider, res.Model, TypeSafe, DefaultTypeSafeBoxModel)
		}
	})

	t.Run("explicit cloudflare standard defaults to clef", func(t *testing.T) {
		res, err := Resolve(Config{
			Provider: Cloudflare,
			Family:   FamilyStandard,
			Getenv: envMap(map[string]string{
				"CLOUDFLARE_ACCOUNT_ID": "acc",
				"CLOUDFLARE_API_TOKEN":  "tok",
			}),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Model != DefaultCloudflareClefModel {
			t.Fatalf("got model %q, want %q", res.Model, DefaultCloudflareClefModel)
		}
	})

	t.Run("env DECIDE_PROVIDER and DECIDE_MODEL override defaults", func(t *testing.T) {
		res, err := Resolve(Config{
			Family: FamilyStandard,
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

	t.Run("openrouter selects perplexity client for perplexity models", func(t *testing.T) {
		res, err := Resolve(Config{
			Provider: OpenRouter,
			Model:    "perplexity/pplx-decider-v1.1-27b",
			Getenv:   envMap(map[string]string{"OPENROUTER_API_KEY": "or-test"}),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, ok := res.Classifier.(*classifier.Perplexity); !ok {
			t.Fatalf("expected *classifier.Perplexity, got %T", res.Classifier)
		}
	})

	t.Run("openrouter defaults to typesafe client", func(t *testing.T) {
		res, err := Resolve(Config{
			Provider: OpenRouter,
			Getenv:   envMap(map[string]string{"OPENROUTER_API_KEY": "or-test"}),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, ok := res.Classifier.(*classifier.TypeSafe); !ok {
			t.Fatalf("expected *classifier.TypeSafe, got %T", res.Classifier)
		}
		if res.Model != DefaultOpenRouterTypeSafeModel {
			t.Fatalf("got model %q, want %q", res.Model, DefaultOpenRouterTypeSafeModel)
		}
	})
}

func TestResolveErrors(t *testing.T) {
	t.Run("missing credentials", func(t *testing.T) {
		_, err := Resolve(Config{Getenv: envMap(nil)})
		if err == nil || !strings.Contains(err.Error(), "no provider configured") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("missing cloudflare account id", func(t *testing.T) {
		_, err := Resolve(Config{
			Provider: Cloudflare,
			Getenv:   envMap(map[string]string{"CLOUDFLARE_API_TOKEN": "tok"}),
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

func TestDetectFamily(t *testing.T) {
	if got := DetectFamily([]classifier.Question{{Name: "a", Predicate: &classifier.Predicate{}}}); got != FamilyStandard {
		t.Fatalf("got %v, want FamilyStandard", got)
	}
	if got := DetectFamily([]classifier.Question{{Name: "a", Extraction: &classifier.Extraction{Type: "text"}}}); got != FamilyClairic {
		t.Fatalf("got %v, want FamilyClairic", got)
	}
	if got := DetectFamily([]classifier.Question{{Name: "a", Box: &classifier.Box{}}}); got != FamilyBox {
		t.Fatalf("got %v, want FamilyBox", got)
	}
}

package provider

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/spachava753/gai/x/classifier"
)

// Supported provider identifiers accepted by --provider and DECIDE_PROVIDER.
const (
	OpenAI     = "openai"
	Cloudflare = "cloudflare"
	TypeSafe   = "typesafe"
	Perplexity = "perplexity"
	OpenRouter = "openrouter"
)

// Default models per provider and question family.
const (
	DefaultOpenAIModel              = "gpt-6-luna"
	DefaultCloudflareClefModel      = "@cf/cloudflare/clef"
	DefaultCloudflareClairicModel   = "@cf/cloudflare/clairic"
	DefaultTypeSafeModel            = "jev-1.13.0"
	DefaultTypeSafeBoxModel         = "jev-1.14.0"
	DefaultPerplexityModel          = "pplx-decider-v1.1-27b"
	DefaultOpenRouterTypeSafeModel  = "typesafe/jev-1.13"
	DefaultOpenRouterPerplexityBase = "https://openrouter.ai/api/alpha"
	DefaultOpenRouterSystemOneBase  = "https://openrouter.ai/api/v1"
)

// QuestionFamily classifies the kind of questions in a request so defaults
// (such as Cloudflare Clef vs Clairic or TypeSafe Jev 1.13 vs 1.14) can be
// chosen cleanly when the user omits --provider or --model.
type QuestionFamily int

const (
	FamilyStandard QuestionFamily = iota // predicate, choice, score
	FamilyClairic                        // extraction, estimate, forecast
	FamilyBox                            // box
)

// DetectFamily inspects questions and returns their family.
func DetectFamily(questions []classifier.Question) QuestionFamily {
	for _, q := range questions {
		if q.Extraction != nil || q.Estimate != nil || q.Forecast != nil {
			return FamilyClairic
		}
		if q.Box != nil {
			return FamilyBox
		}
	}
	return FamilyStandard
}

// Config describes how to build a classifier.Classifier and pick a model.
type Config struct {
	Provider string
	Model    string
	BaseURL  string
	Family   QuestionFamily
	Client   *http.Client
	Getenv   func(string) string
}

// Resolved holds the constructed classifier client and resolved identifiers.
type Resolved struct {
	Provider   string
	Model      string
	Classifier classifier.Classifier
}

// Resolve selects a provider and model (from explicit flags, environment
// variables, and sensible defaults) and builds the corresponding gai classifier.
func Resolve(cfg Config) (Resolved, error) {
	getenv := cfg.Getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}

	name := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if name == "" {
		name = strings.ToLower(strings.TrimSpace(getenv("DECIDE_PROVIDER")))
	}
	if name == "" {
		var err error
		name, err = autoDetectProvider(cfg.Family, getenv)
		if err != nil {
			return Resolved{}, err
		}
	}

	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = strings.TrimSpace(getenv("DECIDE_MODEL"))
	}

	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(getenv("DECIDE_BASE_URL"))
	}

	httpClient := cfg.Client
	if httpClient == nil {
		httpClient = &http.Client{}
	}

	switch name {
	case OpenAI:
		if model == "" {
			model = DefaultOpenAIModel
		}
		if baseURL == "" {
			baseURL = strings.TrimSpace(getenv("OPENAI_BASE_URL"))
		}
		apiKey := strings.TrimSpace(getenv("OPENAI_API_KEY"))
		if apiKey == "" {
			return Resolved{}, fmt.Errorf("missing OPENAI_API_KEY for provider %q", name)
		}
		c, err := classifier.NewOpenAI(httpClient, baseURL, apiKey)
		if err != nil {
			return Resolved{}, err
		}
		return Resolved{Provider: name, Model: model, Classifier: c}, nil

	case Cloudflare:
		if model == "" {
			if cfg.Family == FamilyClairic {
				model = DefaultCloudflareClairicModel
			} else {
				model = DefaultCloudflareClefModel
			}
		}
		accountID := strings.TrimSpace(getenv("CLOUDFLARE_ACCOUNT_ID"))
		if accountID == "" {
			return Resolved{}, fmt.Errorf("missing CLOUDFLARE_ACCOUNT_ID for provider %q", name)
		}
		apiToken := strings.TrimSpace(getenv("CLOUDFLARE_API_TOKEN"))
		if apiToken == "" {
			return Resolved{}, fmt.Errorf("missing CLOUDFLARE_API_TOKEN for provider %q", name)
		}
		c, err := classifier.NewCloudflare(httpClient, baseURL, accountID, apiToken)
		if err != nil {
			return Resolved{}, err
		}
		return Resolved{Provider: name, Model: model, Classifier: c}, nil

	case TypeSafe:
		if model == "" {
			if cfg.Family == FamilyBox {
				model = DefaultTypeSafeBoxModel
			} else {
				model = DefaultTypeSafeModel
			}
		}
		apiKey := strings.TrimSpace(getenv("TYPESAFE_API_KEY"))
		if apiKey == "" {
			return Resolved{}, fmt.Errorf("missing TYPESAFE_API_KEY for provider %q", name)
		}
		c, err := classifier.NewTypeSafe(httpClient, baseURL, apiKey)
		if err != nil {
			return Resolved{}, err
		}
		return Resolved{Provider: name, Model: model, Classifier: c}, nil

	case Perplexity:
		if model == "" {
			model = DefaultPerplexityModel
		}
		apiKey := strings.TrimSpace(getenv("PERPLEXITY_API_KEY"))
		if apiKey == "" {
			return Resolved{}, fmt.Errorf("missing PERPLEXITY_API_KEY for provider %q", name)
		}
		c, err := classifier.NewPerplexity(httpClient, baseURL, apiKey)
		if err != nil {
			return Resolved{}, err
		}
		return Resolved{Provider: name, Model: model, Classifier: c}, nil

	case OpenRouter:
		if model == "" {
			model = DefaultOpenRouterTypeSafeModel
		}
		apiKey := strings.TrimSpace(getenv("OPENROUTER_API_KEY"))
		if apiKey == "" {
			return Resolved{}, fmt.Errorf("missing OPENROUTER_API_KEY for provider %q", name)
		}
		if strings.HasPrefix(model, "perplexity/") {
			if baseURL == "" {
				baseURL = DefaultOpenRouterPerplexityBase
			}
			c, err := classifier.NewPerplexity(httpClient, baseURL, apiKey)
			if err != nil {
				return Resolved{}, err
			}
			return Resolved{Provider: name, Model: model, Classifier: c}, nil
		}
		if baseURL == "" {
			baseURL = DefaultOpenRouterSystemOneBase
		}
		c, err := classifier.NewTypeSafe(httpClient, baseURL, apiKey)
		if err != nil {
			return Resolved{}, err
		}
		return Resolved{Provider: name, Model: model, Classifier: c}, nil

	default:
		return Resolved{}, fmt.Errorf("unknown provider %q (supported: openai, cloudflare, typesafe, perplexity, openrouter)", name)
	}
}

func autoDetectProvider(family QuestionFamily, getenv func(string) string) (string, error) {
	hasOpenAI := strings.TrimSpace(getenv("OPENAI_API_KEY")) != ""
	hasCloudflare := strings.TrimSpace(getenv("CLOUDFLARE_API_TOKEN")) != "" && strings.TrimSpace(getenv("CLOUDFLARE_ACCOUNT_ID")) != ""
	hasTypeSafe := strings.TrimSpace(getenv("TYPESAFE_API_KEY")) != ""
	hasPerplexity := strings.TrimSpace(getenv("PERPLEXITY_API_KEY")) != ""
	hasOpenRouter := strings.TrimSpace(getenv("OPENROUTER_API_KEY")) != ""

	switch family {
	case FamilyClairic:
		if hasCloudflare {
			return Cloudflare, nil
		}
		return "", fmt.Errorf("no provider configured for extraction/estimate/forecast (set CLOUDFLARE_ACCOUNT_ID and CLOUDFLARE_API_TOKEN, or pass --provider)")
	case FamilyBox:
		if hasTypeSafe {
			return TypeSafe, nil
		}
		return "", fmt.Errorf("no provider configured for box (set TYPESAFE_API_KEY, or pass --provider)")
	}

	switch {
	case hasOpenAI:
		return OpenAI, nil
	case hasCloudflare:
		return Cloudflare, nil
	case hasTypeSafe:
		return TypeSafe, nil
	case hasPerplexity:
		return Perplexity, nil
	case hasOpenRouter:
		return OpenRouter, nil
	default:
		return "", fmt.Errorf("no provider configured (set OPENAI_API_KEY, CLOUDFLARE_ACCOUNT_ID+CLOUDFLARE_API_TOKEN, TYPESAFE_API_KEY, PERPLEXITY_API_KEY, or OPENROUTER_API_KEY, or pass --provider)")
	}
}

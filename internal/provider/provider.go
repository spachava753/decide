package provider

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/spachava753/gai/x/classifier"
)

// Supported provider identifiers accepted by --provider, DECIDE_PROVIDER, and
// the provider field of config entries.
const (
	OpenAI     = "openai"
	Cloudflare = "cloudflare"
	TypeSafe   = "typesafe"
	Perplexity = "perplexity"
	OpenRouter = "openrouter"
	Liquid     = "liquid"
)

// Names lists supported providers in auto-detection order.
var Names = []string{OpenAI, Cloudflare, TypeSafe, Perplexity, OpenRouter, Liquid}

// Default models per provider and question kind.
const (
	DefaultOpenAIModel              = "gpt-6-luna"
	DefaultCloudflareClefModel      = "@cf/cloudflare/clef"
	DefaultCloudflareClairicModel   = "@cf/cloudflare/clairic"
	DefaultTypeSafeModel            = "jev-1.13.0"
	DefaultTypeSafeBoxModel         = "jev-1.14.0"
	DefaultPerplexityModel          = "pplx-decider-v1.1-27b"
	DefaultPerplexitySpansModel     = "pplx-decider-v1.3"
	DefaultOpenRouterTypeSafeModel  = "typesafe/jev-1.13"
	DefaultLiquidModel              = "d1.2"
	DefaultOpenRouterPerplexityBase = "https://openrouter.ai/api/alpha"
	DefaultOpenRouterSystemOneBase  = "https://openrouter.ai/api/v1"
)

// APIKeyEnv is the environment variable each provider reads its key from when
// no credential reference is configured.
var APIKeyEnv = map[string]string{
	OpenAI:     "OPENAI_API_KEY",
	Cloudflare: "CLOUDFLARE_API_TOKEN",
	TypeSafe:   "TYPESAFE_API_KEY",
	Perplexity: "PERPLEXITY_API_KEY",
	OpenRouter: "OPENROUTER_API_KEY",
	Liquid:     "LIQUID_API_KEY",
}

// CloudflareAccountEnv holds the Cloudflare account ID when no reference is configured.
const CloudflareAccountEnv = "CLOUDFLARE_ACCOUNT_ID"

// Entry is a named model entry from the config file.
type Entry struct {
	Name     string
	Provider string
	Model    string
	BaseURL  string
	// APIKey is a credential reference: "env:NAME" or an op:// reference.
	// Empty means the provider's default environment variable.
	APIKey string
	// AccountID is a Cloudflare account ID: "env:NAME", an op:// reference,
	// or a literal ID. Empty means CLOUDFLARE_ACCOUNT_ID.
	AccountID string
	// API selects OpenRouter's protocol: APISystemOne or APIDecisions.
	API string
}

// DefaultModel returns the model used for kinds when none is configured.
func DefaultModel(providerName, api string, kinds []classifier.QuestionKind) string {
	has := func(ks ...classifier.QuestionKind) bool {
		for _, k := range ks {
			if slices.Contains(kinds, k) {
				return true
			}
		}
		return false
	}
	switch providerName {
	case OpenAI:
		return DefaultOpenAIModel
	case Cloudflare:
		if has(clairicKinds...) {
			return DefaultCloudflareClairicModel
		}
		return DefaultCloudflareClefModel
	case TypeSafe:
		if has(classifier.KindBox) {
			return DefaultTypeSafeBoxModel
		}
		return DefaultTypeSafeModel
	case Perplexity:
		if has(classifier.KindSpans) {
			return DefaultPerplexitySpansModel
		}
		return DefaultPerplexityModel
	case OpenRouter:
		return DefaultOpenRouterTypeSafeModel
	case Liquid:
		return DefaultLiquidModel
	}
	return ""
}

// Config describes how to build a classifier.Classifier and pick a model.
type Config struct {
	// Entry is the selected config entry. When nil, Provider (or
	// DECIDE_PROVIDER, or auto-detection) selects the provider and API keys
	// come from the providers' environment variables.
	Entry *Entry
	// Provider, Model, and BaseURL come from flags. Model and BaseURL
	// override the entry's fields when Entry is set.
	Provider  string
	Model     string
	BaseURL   string
	Questions []classifier.Question
	Client    *http.Client
	Getenv    func(string) string
	// ReadSecret resolves an op:// reference. Nil makes op:// references an error.
	ReadSecret func(ref string) (string, error)
}

// Resolved holds the constructed classifier client and resolved identifiers.
type Resolved struct {
	Entry      string
	Provider   string
	API        string // OpenRouter only
	Model      string
	Classifier classifier.Classifier
}

// Resolve selects a provider and model, checks the model against the
// capability matrix, resolves credentials, and builds the gai classifier.
// It makes no network calls; op:// references run the configured reader.
func Resolve(cfg Config) (Resolved, error) {
	getenv := cfg.Getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	kinds := Kinds(cfg.Questions)

	var (
		name, model, baseURL, api, entryName string
		apiKeyRef, accountRef                string
	)
	if e := cfg.Entry; e != nil {
		entryName = e.Name
		name, model, baseURL, api = e.Provider, e.Model, e.BaseURL, e.API
		apiKeyRef, accountRef = e.APIKey, e.AccountID
		if m := strings.TrimSpace(cfg.Model); m != "" {
			model = m
		}
		if b := strings.TrimSpace(cfg.BaseURL); b != "" {
			baseURL = b
		}
	} else {
		name = strings.ToLower(strings.TrimSpace(cfg.Provider))
		if name == "" {
			name = strings.ToLower(strings.TrimSpace(getenv("DECIDE_PROVIDER")))
		}
		if name == "" {
			var err error
			name, err = autoDetectProvider(kinds, getenv)
			if err != nil {
				return Resolved{}, err
			}
		}
		model = strings.TrimSpace(cfg.Model)
		if model == "" {
			model = strings.TrimSpace(getenv("DECIDE_MODEL"))
		}
		baseURL = strings.TrimSpace(cfg.BaseURL)
		if baseURL == "" {
			baseURL = strings.TrimSpace(getenv("DECIDE_BASE_URL"))
		}
		if name == OpenAI && baseURL == "" {
			baseURL = strings.TrimSpace(getenv("OPENAI_BASE_URL"))
		}
	}
	if !slices.Contains(Names, name) {
		return Resolved{}, fmt.Errorf("unknown provider %q (supported: %s)", name, strings.Join(Names, ", "))
	}
	if model == "" {
		model = DefaultModel(name, api, kinds)
	}
	if name == OpenRouter {
		api = OpenRouterAPI(model, api)
	} else {
		api = ""
	}

	if err := CheckKinds(entryName, name, api, model, cfg.Questions); err != nil {
		return Resolved{}, err
	}

	if apiKeyRef == "" {
		apiKeyRef = "env:" + APIKeyEnv[name]
	}
	apiKey, err := resolveRef(apiKeyRef, getenv, cfg.ReadSecret, name, "API key")
	if err != nil {
		return Resolved{}, err
	}

	httpClient := cfg.Client
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	res := Resolved{Entry: entryName, Provider: name, API: api, Model: model}

	switch name {
	case OpenAI:
		res.Classifier, err = classifier.NewOpenAI(httpClient, baseURL, apiKey)
	case Cloudflare:
		if accountRef == "" {
			accountRef = "env:" + CloudflareAccountEnv
		}
		accountID, aerr := resolveRef(accountRef, getenv, cfg.ReadSecret, name, "account ID")
		if aerr != nil {
			return Resolved{}, aerr
		}
		res.Classifier, err = classifier.NewCloudflare(httpClient, baseURL, accountID, apiKey)
	case TypeSafe:
		res.Classifier, err = classifier.NewTypeSafe(httpClient, baseURL, apiKey)
	case Perplexity:
		res.Classifier, err = classifier.NewPerplexity(httpClient, baseURL, apiKey)
	case Liquid:
		res.Classifier, err = classifier.NewLiquid(httpClient, baseURL, apiKey)
	case OpenRouter:
		if api == APIDecisions {
			if baseURL == "" {
				baseURL = DefaultOpenRouterPerplexityBase
			}
			res.Classifier, err = classifier.NewPerplexity(httpClient, baseURL, apiKey)
		} else {
			if baseURL == "" {
				baseURL = DefaultOpenRouterSystemOneBase
			}
			res.Classifier, err = classifier.NewTypeSafe(httpClient, baseURL, apiKey)
		}
	}
	if err != nil {
		return Resolved{}, err
	}
	return res, nil
}

// resolveRef resolves a credential reference without ever including its value
// in an error. Literal values are accepted only for account IDs.
func resolveRef(ref string, getenv func(string) string, readSecret func(string) (string, error), providerName, what string) (string, error) {
	switch {
	case strings.HasPrefix(ref, "env:"):
		envName := strings.TrimPrefix(ref, "env:")
		v := strings.TrimSpace(getenv(envName))
		if v == "" {
			return "", fmt.Errorf("missing %s for provider %q (environment variable %s is not set)", what, providerName, envName)
		}
		return v, nil
	case strings.HasPrefix(ref, "op://"):
		if readSecret == nil {
			return "", fmt.Errorf("cannot resolve 1Password reference for %s %s", providerName, what)
		}
		v, err := readSecret(ref)
		if err != nil {
			return "", fmt.Errorf("read %s for provider %q from %s: %w", what, providerName, ref, err)
		}
		v = strings.TrimSpace(v)
		if v == "" {
			return "", fmt.Errorf("1Password reference %s for provider %q %s is empty", ref, providerName, what)
		}
		return v, nil
	case what == "account ID" && ref != "":
		return ref, nil
	default:
		return "", fmt.Errorf("invalid %s reference for provider %q (want env:NAME or op://...)", what, providerName)
	}
}

// HasCredentials reports whether the provider's default environment
// variables are set.
func HasCredentials(providerName string, getenv func(string) string) bool {
	if strings.TrimSpace(getenv(APIKeyEnv[providerName])) == "" {
		return false
	}
	if providerName == Cloudflare {
		return strings.TrimSpace(getenv(CloudflareAccountEnv)) != ""
	}
	return true
}

// autoDetectProvider picks the first provider, in Names order, whose
// environment credentials are set and whose default model for kinds is known
// to answer every kind.
func autoDetectProvider(kinds []classifier.QuestionKind, getenv func(string) string) (string, error) {
	var configured []string
	for _, name := range Names {
		if !HasCredentials(name, getenv) {
			continue
		}
		configured = append(configured, name)
		api := ""
		model := DefaultModel(name, api, kinds)
		if name == OpenRouter {
			api = OpenRouterAPI(model, "")
		}
		ok := true
		for _, k := range kinds {
			if Capability(name, api, model, k) != SupportYes {
				ok = false
				break
			}
		}
		if ok {
			return name, nil
		}
	}
	var labels []string
	for _, k := range kinds {
		labels = append(labels, KindLabel(k))
	}
	need := strings.Join(labels, " + ")
	if len(configured) == 0 {
		return "", fmt.Errorf("no provider configured (set a model entry in the config file, or one of OPENAI_API_KEY, CLOUDFLARE_ACCOUNT_ID+CLOUDFLARE_API_TOKEN, TYPESAFE_API_KEY, PERPLEXITY_API_KEY, OPENROUTER_API_KEY, LIQUID_API_KEY, or pass --use/--provider)")
	}
	return "", fmt.Errorf("no configured provider's default model can do %s questions (configured: %s); pass --use or --provider and --model, or set credentials for a provider that can (see 'decide models --known')", need, strings.Join(configured, ", "))
}

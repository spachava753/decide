package cli

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spachava753/gai/x/classifier"
	"github.com/spf13/pflag"

	"github.com/spachava753/decide/internal/provider"
)

// ModelEntryJSON describes one configured model entry in `decide models --json`.
type ModelEntryJSON struct {
	Name       string   `json:"name"`
	Provider   string   `json:"provider"`
	API        string   `json:"api,omitempty"`
	Model      string   `json:"model,omitempty"`
	BaseURL    string   `json:"base_url,omitempty"`
	APIKeyFrom string   `json:"api_key_from"`
	Default    bool     `json:"default,omitempty"`
	DefaultFor []string `json:"default_for,omitempty"`
	Can        []string `json:"can"`
	Unknown    []string `json:"unknown,omitempty"`
}

// KnownModelJSON describes one model in the built-in capability matrix.
type KnownModelJSON struct {
	Provider string   `json:"provider"`
	API      string   `json:"api,omitempty"`
	Model    string   `json:"model"`
	Can      []string `json:"can"`
	Note     string   `json:"note,omitempty"`
}

// ModelsOutputJSON is the `decide models --json` document.
type ModelsOutputJSON struct {
	Config       string           `json:"config,omitempty"`
	ConfigFound  bool             `json:"config_found"`
	Default      string           `json:"default,omitempty"`
	Entries      []ModelEntryJSON `json:"entries,omitempty"`
	EnvProviders []string         `json:"env_providers,omitempty"`
	Known        []KnownModelJSON `json:"known,omitempty"`
}

func (a *App) runModels(opts CommonOpts, args []string) (int, error) {
	var known, showHelp bool
	fs := pflag.NewFlagSet("models", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.Config, "config", opts.Config, "Config file path (env: DECIDE_CONFIG)")
	fs.BoolVarP(&opts.JSON, "json", "j", opts.JSON, "Output JSON")
	fs.BoolVar(&known, "known", false, "Print the built-in capability matrix instead of configured entries")
	fs.BoolVarP(&showHelp, "help", "h", false, "Show help")
	if err := fs.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide models --help' for usage.", err)
	}
	if showHelp {
		fmt.Fprint(a.Stdout, modelsHelp())
		return ExitOK, nil
	}
	if fs.NArg() > 0 {
		return ExitUsage, usageErrorf("models takes no arguments")
	}

	if known {
		rows := knownModels()
		if opts.JSON {
			return a.writeModelsJSON(ModelsOutputJSON{Known: rows})
		}
		tw := tabwriter.NewWriter(a.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "PROVIDER\tMODEL\tCAN DO\tNOTE")
		for _, r := range rows {
			p := r.Provider
			if r.API != "" {
				p += " (" + r.API + ")"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", p, r.Model, strings.Join(r.Can, ", "), r.Note)
		}
		_ = tw.Flush()
		return ExitOK, nil
	}

	f, path, err := a.loadConfig(opts)
	if err != nil {
		return ExitUsage, err
	}
	out := ModelsOutputJSON{Config: path, ConfigFound: f != nil}
	if f != nil {
		out.Default = f.Default
		for _, name := range f.Names() {
			m := f.Models[name]
			e := ModelEntryJSON{
				Name:     name,
				Provider: m.Provider,
				API:      m.API,
				Model:    m.Model,
				BaseURL:  m.BaseURL,
				Default:  f.Default == name,
				Can:      []string{},
			}
			// Describe the source without printing the command, which may embed a token.
			e.APIKeyFrom = "api_key_command"
			if m.APIKeyCommand == "" {
				e.APIKeyFrom = "$" + provider.APIKeyEnv[m.Provider]
			}
			if m.Provider == provider.OpenRouter && e.API == "" {
				model := m.Model
				if model == "" {
					model = provider.DefaultModel(provider.OpenRouter, "", nil)
				}
				e.API = provider.OpenRouterAPI(model, "")
			}
			for kind, entry := range f.Defaults {
				if entry == name {
					e.DefaultFor = append(e.DefaultFor, kind)
				}
			}
			sort.Strings(e.DefaultFor)
			for _, k := range provider.AllKinds {
				model := m.Model
				if model == "" {
					model = provider.DefaultModel(m.Provider, m.API, []classifier.QuestionKind{k})
				}
				switch provider.Capability(m.Provider, m.API, model, k) {
				case provider.SupportYes:
					e.Can = append(e.Can, string(k))
				case provider.SupportUnknown:
					e.Unknown = append(e.Unknown, string(k))
				}
			}
			out.Entries = append(out.Entries, e)
		}
	}
	for _, name := range provider.Names {
		if provider.HasCredentials(name, a.Getenv) {
			out.EnvProviders = append(out.EnvProviders, name)
		}
	}
	if opts.JSON {
		return a.writeModelsJSON(out)
	}

	switch {
	case f != nil:
		fmt.Fprintf(a.Stdout, "config: %s\n", path)
	case path != "":
		fmt.Fprintf(a.Stdout, "config: none (looked for %s)\n", path)
	default:
		fmt.Fprintln(a.Stdout, "config: none")
	}
	if len(out.Entries) > 0 {
		tw := tabwriter.NewWriter(a.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tPROVIDER\tMODEL\tDEFAULT\tCAN DO")
		for _, e := range out.Entries {
			model := e.Model
			if model == "" {
				model = "(provider default)"
			}
			p := e.Provider
			if e.API != "" {
				p += " (" + e.API + ")"
			}
			var def []string
			if e.Default {
				def = append(def, "*")
			}
			def = append(def, e.DefaultFor...)
			can := e.Can
			for _, u := range e.Unknown {
				can = append(can, u+"?")
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.Name, p, model, strings.Join(def, ","), strings.Join(can, ", "))
		}
		_ = tw.Flush()
		fmt.Fprintln(a.Stdout, "('*' is the default entry; 'kind?' means decide can't check it and the provider decides.)")
	}
	if len(out.EnvProviders) > 0 {
		fmt.Fprintf(a.Stdout, "providers with API keys in the environment: %s\n", strings.Join(out.EnvProviders, ", "))
	} else if f == nil {
		fmt.Fprintln(a.Stdout, "no provider API keys in the environment")
	}
	return ExitOK, nil
}

func (a *App) writeModelsJSON(out ModelsOutputJSON) (int, error) {
	if err := writeJSONLine(a.Stdout, out); err != nil {
		return ExitError, runtimeErrorf("write output: %v", err)
	}
	return ExitOK, nil
}

func knownModels() []KnownModelJSON {
	var rows []KnownModelJSON
	for _, row := range provider.KnownModels {
		for _, m := range row.Models {
			if m == "*" {
				continue
			}
			r := KnownModelJSON{Provider: row.Provider, API: row.API, Model: m, Can: []string{}, Note: row.Note}
			for _, k := range provider.AllKinds {
				if provider.Capability(row.Provider, row.API, m, k) == provider.SupportYes {
					r.Can = append(r.Can, string(k))
				}
			}
			rows = append(rows, r)
		}
	}
	return rows
}

// Package config loads decide's TOML config file of named model entries.
//
// The file never holds secrets. An entry names a shell command whose standard
// output is the secret (api_key_command, account_id_command); decide runs it
// only for the entry it uses, at call time.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/spachava753/decide/internal/provider"
)

// EnvConfig names the environment variable that overrides the config path.
const EnvConfig = "DECIDE_CONFIG"

// File is the parsed config file.
type File struct {
	// Path is where the file was read from.
	Path string `toml:"-"`
	// Default names the entry used when --use is omitted.
	Default string `toml:"default"`
	// Defaults maps a question kind (predicate, choice, multi_choice, score,
	// box, boxes, spans, extraction, estimate, forecast) to the entry used for
	// it when --use is omitted. It takes precedence over Default.
	Defaults map[string]string `toml:"defaults"`
	// CommandTimeout limits each credential command, as a Go duration such
	// as "30s". Empty means DefaultCommandTimeout.
	CommandTimeout string `toml:"command_timeout"`
	// Models holds the named model entries.
	Models map[string]Model `toml:"models"`
}

// Model is one named model entry.
type Model struct {
	Provider string `toml:"provider"`
	Model    string `toml:"model"`
	BaseURL  string `toml:"base_url"`
	// APIKeyCommand and AccountIDCommand are shell commands (run with
	// sh -c) whose trimmed standard output is the API key or Cloudflare
	// account ID. Empty means the provider's usual environment variable.
	APIKeyCommand    string `toml:"api_key_command"`
	AccountIDCommand string `toml:"account_id_command"`
	API              string `toml:"api"`
}

// DefaultCommandTimeout limits credential commands when command_timeout is unset.
const DefaultCommandTimeout = 30 * time.Second

// Timeout returns the credential command timeout.
func (f *File) Timeout() time.Duration {
	if f == nil || f.CommandTimeout == "" {
		return DefaultCommandTimeout
	}
	d, _ := time.ParseDuration(f.CommandTimeout) // validated by Parse
	return d
}

// DefaultPath returns the standard config location:
// $XDG_CONFIG_HOME/decide/config.toml, else ~/.config/decide/config.toml
// (%AppData%\decide\config.toml on Windows). It returns "" when neither base
// directory is known.
func DefaultPath(getenv func(string) string) string {
	if dir := strings.TrimSpace(getenv("XDG_CONFIG_HOME")); dir != "" && filepath.IsAbs(dir) {
		return filepath.Join(dir, "decide", "config.toml")
	}
	if runtime.GOOS == "windows" {
		if dir := strings.TrimSpace(getenv("AppData")); dir != "" {
			return filepath.Join(dir, "decide", "config.toml")
		}
		return ""
	}
	if home := strings.TrimSpace(getenv("HOME")); home != "" {
		return filepath.Join(home, ".config", "decide", "config.toml")
	}
	return ""
}

// Locate returns the config path from the --config flag, DECIDE_CONFIG, or
// the default location. explicit is true when the flag or variable chose it,
// in which case the file must exist.
func Locate(flag string, getenv func(string) string) (path string, explicit bool) {
	if p := strings.TrimSpace(flag); p != "" {
		return p, true
	}
	if p := strings.TrimSpace(getenv(EnvConfig)); p != "" {
		return p, true
	}
	return DefaultPath(getenv), false
}

// Load reads and validates the config at path. A missing file returns
// (nil, nil) unless explicit is true.
func Load(path string, explicit bool, readFile func(string) ([]byte, error)) (*File, error) {
	if path == "" {
		return nil, nil
	}
	raw, err := readFile(path)
	if err != nil {
		if !explicit && errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	f, err := Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	f.Path = path
	return f, nil
}

var (
	entryNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	// literalSecretKeys are keys that look like a literal secret or the old
	// reference fields; they get a pointed error instead of "unknown key".
	literalSecretKeys = []string{"api_key", "account_id", "token", "api_token"}
)

// Parse decodes and validates config TOML. Unknown keys are errors.
func Parse(raw []byte) (*File, error) {
	var f File
	md, err := toml.NewDecoder(bytes.NewReader(raw)).Decode(&f)
	if err != nil {
		return nil, err
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, k := range undecoded {
			keys[i] = k.String()
			// Never echo the value: it may be a pasted secret.
			if len(k) == 3 && k[0] == "models" && slices.Contains(literalSecretKeys, k[2]) {
				field := "api_key_command"
				if k[2] == "account_id" {
					field = "account_id_command"
				}
				return nil, fmt.Errorf("%s: secrets can't be stored in the config file; use %s with a command that prints it, e.g. %s = \"printenv MY_VAR\"", keys[i], field, field)
			}
		}
		return nil, fmt.Errorf("unknown keys: %s", strings.Join(keys, ", "))
	}
	if err := f.validate(); err != nil {
		return nil, err
	}
	return &f, nil
}

func (f *File) validate() error {
	for _, name := range f.Names() {
		if !entryNameRE.MatchString(name) {
			return fmt.Errorf("models.%s: entry names may contain letters, digits, '.', '_', and '-'", name)
		}
		m := f.Models[name]
		where := "models." + name
		if !slices.Contains(provider.Names, m.Provider) {
			return fmt.Errorf("%s: provider %q is not one of %s", where, m.Provider, strings.Join(provider.Names, ", "))
		}
		if m.APIKeyCommand != "" && strings.TrimSpace(m.APIKeyCommand) == "" {
			return fmt.Errorf("%s.api_key_command must not be blank", where)
		}
		if m.AccountIDCommand != "" {
			if m.Provider != provider.Cloudflare {
				return fmt.Errorf("%s.account_id_command: only cloudflare entries take an account ID", where)
			}
			if strings.TrimSpace(m.AccountIDCommand) == "" {
				return fmt.Errorf("%s.account_id_command must not be blank", where)
			}
		}
		if m.API != "" {
			if m.Provider != provider.OpenRouter {
				return fmt.Errorf("%s.api: only openrouter entries choose an API", where)
			}
			if m.API != provider.APISystemOne && m.API != provider.APIDecisions {
				return fmt.Errorf("%s.api: want %q or %q", where, provider.APISystemOne, provider.APIDecisions)
			}
		}
	}
	if f.Default != "" {
		if _, ok := f.Models[f.Default]; !ok {
			return fmt.Errorf("default: no entry named %q (entries: %s)", f.Default, f.namesOrNone())
		}
	}
	for kind, name := range f.Defaults {
		if _, ok := provider.ParseKind(kind); !ok {
			var kinds []string
			for _, k := range provider.AllKinds {
				kinds = append(kinds, string(k))
			}
			return fmt.Errorf("defaults.%s: unknown question kind (want one of %s)", kind, strings.Join(kinds, ", "))
		}
		if _, ok := f.Models[name]; !ok {
			return fmt.Errorf("defaults.%s: no entry named %q (entries: %s)", kind, name, f.namesOrNone())
		}
	}
	if f.CommandTimeout != "" {
		d, err := time.ParseDuration(f.CommandTimeout)
		if err != nil || d <= 0 {
			return fmt.Errorf("command_timeout: want a positive duration such as \"30s\"")
		}
	}
	return nil
}

// Names returns entry names in sorted order.
func (f *File) Names() []string {
	names := make([]string, 0, len(f.Models))
	for n := range f.Models {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func (f *File) namesOrNone() string {
	if len(f.Models) == 0 {
		return "none"
	}
	return strings.Join(f.Names(), ", ")
}

// Entry returns the named entry as a provider.Entry.
func (f *File) Entry(name string) (*provider.Entry, error) {
	m, ok := f.Models[name]
	if !ok {
		return nil, fmt.Errorf("no model entry named %q in %s (entries: %s)", name, f.Path, f.namesOrNone())
	}
	return &provider.Entry{
		Name:             name,
		Provider:         m.Provider,
		Model:            m.Model,
		BaseURL:          m.BaseURL,
		APIKeyCommand:    m.APIKeyCommand,
		AccountIDCommand: m.AccountIDCommand,
		API:              m.API,
	}, nil
}

// DefaultFor returns the entry name to use for questions of the given kinds
// when --use is omitted: the [defaults] entry for those kinds, else Default.
// It returns "" when neither applies. If the kinds map to different
// [defaults] entries, it returns an error.
func (f *File) DefaultFor(kinds []string) (string, error) {
	chosen := ""
	var from []string
	for _, k := range kinds {
		name, ok := f.Defaults[k]
		if !ok {
			continue
		}
		if chosen != "" && name != chosen {
			return "", fmt.Errorf("questions map to different default entries (%s, and %s for %s); pass --use", strings.Join(from, ", "), name, k)
		}
		chosen = name
		from = append(from, fmt.Sprintf("%s for %s", name, k))
	}
	if chosen != "" {
		return chosen, nil
	}
	return f.Default, nil
}

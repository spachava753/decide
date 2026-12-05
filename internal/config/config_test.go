package config

import (
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

const example = `
default = "jev"
command_timeout = "5s"

[defaults]
extraction = "clairic"
spans = "liquid"

[models.jev]
provider = "openrouter"
model = "typesafe/jev-1.13"
api_key_command = "op read 'op://Vault/OpenRouter/API Key'"

[models.clef]
provider = "cloudflare"
model = "@cf/cloudflare/clef"
api_key_command = "printenv CF_TOKEN"
account_id_command = "printenv CF_ACCOUNT"

[models.clairic]
provider = "cloudflare"
model = "@cf/cloudflare/clairic"

[models.liquid]
provider = "liquid"
model = "d1.2"
api_key_command = "curl -fsS https://secrets.example/liquid"
`

func TestParseExample(t *testing.T) {
	f, err := Parse([]byte(example))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if f.Default != "jev" || f.Timeout() != 5*time.Second || len(f.Models) != 4 {
		t.Fatalf("unexpected config: %+v", f)
	}
	e, err := f.Entry("clef")
	if err != nil || e.Provider != "cloudflare" || e.AccountIDCommand != "printenv CF_ACCOUNT" || e.Name != "clef" {
		t.Fatalf("Entry: %+v, %v", e, err)
	}
	if got := strings.Join(f.Names(), ","); got != "clairic,clef,jev,liquid" {
		t.Fatalf("Names = %s", got)
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]struct{ toml, want string }{
		"literal api key": {`[models.a]
provider = "openai"
api_key = "sk-live-123"`, "models.a.api_key: secrets can't be stored in the config file; use api_key_command"},
		"literal account id": {`[models.a]
provider = "cloudflare"
account_id = "sk-live-123"`, "use account_id_command"},
		"unknown key": {`[models.a]
provider = "openai"
apikey_command = "x"`, "unknown keys: models.a.apikey_command"},
		"blank command": {`[models.a]
provider = "openai"
api_key_command = "  "`, "api_key_command must not be blank"},
		"bad timeout": {`command_timeout = "soon"
[models.a]
provider = "openai"`, "command_timeout: want a positive duration"},
		"unknown provider": {`[models.a]
provider = "anthropic"`, `provider "anthropic" is not one of`},
		"missing default": {`default = "b"
[models.a]
provider = "openai"`, `default: no entry named "b"`},
		"bad defaults kind": {`[defaults]
yes = "a"
[models.a]
provider = "openai"`, "defaults.yes: unknown question kind"},
		"account id on non-cloudflare": {`[models.a]
provider = "openai"
account_id_command = "x"`, "only cloudflare entries"},
		"api on non-openrouter": {`[models.a]
provider = "liquid"
api = "decisions"`, "only openrouter entries"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tc.toml))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
			if strings.Contains(fmt.Sprint(err), "sk-live-123") {
				t.Fatalf("error echoes the secret: %v", err)
			}
		})
	}
}

func TestDefaultFor(t *testing.T) {
	f, err := Parse([]byte(example))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		kinds []string
		want  string
		err   string
	}{
		{[]string{"predicate"}, "jev", ""},
		{[]string{"extraction"}, "clairic", ""},
		{[]string{"predicate", "spans"}, "liquid", ""},
		{[]string{"extraction", "spans"}, "", "different default entries"},
	} {
		got, err := f.DefaultFor(tc.kinds)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("%v: got %q, %v", tc.kinds, got, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("%v: got %q, %v; want %q", tc.kinds, got, err, tc.want)
		}
	}
}

func TestLocateAndLoad(t *testing.T) {
	env := map[string]string{"HOME": "/home/u"}
	getenv := func(k string) string { return env[k] }
	if p, explicit := Locate("", getenv); p != "/home/u/.config/decide/config.toml" || explicit {
		t.Fatalf("default: %q %v", p, explicit)
	}
	env["XDG_CONFIG_HOME"] = "/xdg"
	if p, _ := Locate("", getenv); p != "/xdg/decide/config.toml" {
		t.Fatalf("xdg: %q", p)
	}
	env[EnvConfig] = "/env.toml"
	if p, explicit := Locate("", getenv); p != "/env.toml" || !explicit {
		t.Fatalf("env: %q %v", p, explicit)
	}
	if p, explicit := Locate("/flag.toml", getenv); p != "/flag.toml" || !explicit {
		t.Fatalf("flag: %q %v", p, explicit)
	}

	missing := func(string) ([]byte, error) { return nil, fs.ErrNotExist }
	if f, err := Load("/x.toml", false, missing); f != nil || err != nil {
		t.Fatalf("implicit missing: %v %v", f, err)
	}
	if _, err := Load("/x.toml", true, missing); err == nil {
		t.Fatal("explicit missing file should be an error")
	}
	f, err := Load("/x.toml", true, func(string) ([]byte, error) { return []byte(example), nil })
	if err != nil || f.Path != "/x.toml" {
		t.Fatalf("load: %v %v", f, err)
	}
}

// TestDocExamplesParse keeps the documented config examples valid.
func TestDocExamplesParse(t *testing.T) {
	for _, path := range []string{"../../README.md", "../skills/data/core/references/config.md"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		blocks := regexp.MustCompile("(?s)```toml\n(.*?)```").FindAllSubmatch(raw, -1)
		if len(blocks) == 0 {
			t.Fatalf("%s: no toml examples", path)
		}
		for _, b := range blocks {
			if _, err := Parse(b[1]); err != nil {
				t.Errorf("%s: example does not parse: %v", path, err)
			}
		}
	}
}

package config

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"
)

const example = `
default = "jev"
op_command = "op-agent"

[defaults]
extraction = "clairic"
spans = "liquid"

[models.jev]
provider = "openrouter"
model = "typesafe/jev-1.13"
api_key = "op://Agent Secrets/OpenRouter/API Key"

[models.clef]
provider = "cloudflare"
model = "@cf/cloudflare/clef"
api_key = "env:CLOUDFLARE_API_TOKEN"
account_id = "env:CLOUDFLARE_ACCOUNT_ID"

[models.clairic]
provider = "cloudflare"
model = "@cf/cloudflare/clairic"
account_id = "0123456789abcdef"

[models.liquid]
provider = "liquid"
model = "d1.2"
api_key = "env:LIQUID_API_KEY"
`

func TestParseExample(t *testing.T) {
	f, err := Parse([]byte(example))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if f.Default != "jev" || f.OpCommand != "op-agent" || len(f.Models) != 4 {
		t.Fatalf("unexpected config: %+v", f)
	}
	e, err := f.Entry("clef")
	if err != nil || e.Provider != "cloudflare" || e.AccountID != "env:CLOUDFLARE_ACCOUNT_ID" || e.Name != "clef" {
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
api_key = "sk-live-123"`, "literal secrets are not allowed"},
		"unknown key": {`[models.a]
provider = "openai"
apikey = "env:X"`, "unknown keys: models.a.apikey"},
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
account_id = "x"`, "only cloudflare entries"},
		"api on non-openrouter": {`[models.a]
provider = "liquid"
api = "decisions"`, "only openrouter entries"},
		"bad env name": {`[models.a]
provider = "openai"
api_key = "env:1BAD"`, "must name an environment variable"},
		"short op ref": {`[models.a]
provider = "openai"
api_key = "op://vault"`, "op://vault/item/field"},
		"empty op segment": {`[models.a]
provider = "openai"
api_key = "op://Vault/Item/"`, "op://vault/item/field"},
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

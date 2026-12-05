//go:build unix

package cli

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunCredentialCommand(t *testing.T) {
	ctx := context.Background()

	t.Run("stdout is returned; stdin is not inherited", func(t *testing.T) {
		out, err := runCredentialCommand(ctx, `printf ' sk-test \n'; cat`, 5*time.Second)
		if err != nil || out != " sk-test \n" {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})

	t.Run("non-zero exit reports status and stderr, not stdout", func(t *testing.T) {
		_, err := runCredentialCommand(ctx, `echo hunter2; echo "not signed in" >&2; exit 3`, 5*time.Second)
		if err == nil || err.Error() != "exited with status 3: not signed in" {
			t.Fatalf("err=%v", err)
		}
	})

	t.Run("killed by a signal", func(t *testing.T) {
		_, err := runCredentialCommand(ctx, `kill -TERM $$`, 5*time.Second)
		if err == nil || err.Error() != "failed (signal: terminated)" {
			t.Fatalf("err=%v", err)
		}
	})

	t.Run("timeout kills the process group", func(t *testing.T) {
		start := time.Now()
		_, err := runCredentialCommand(ctx, `sleep 30; echo late`, 200*time.Millisecond)
		if err == nil || !strings.HasPrefix(err.Error(), "timed out after 200ms") {
			t.Fatalf("err=%v", err)
		}
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Fatalf("took %s; the child was not killed", elapsed)
		}
	})
}

// commandConfig has one entry per credential-command outcome.
const commandConfig = `
default = "ok"
command_timeout = "300ms"

[models.ok]
provider = "openai"
api_key_command = "printf '  sk-from-command  \n'"

[models.fails]
provider = "openai"
api_key_command = "echo sk-leaked; echo 'vault locked' >&2; exit 1"

[models.empty]
provider = "openai"
api_key_command = "printf '\n'"

[models.slow]
provider = "openai"
api_key_command = "sleep 30"

[models.never]
provider = "openai"
api_key_command = "echo should-not-run >&2; exit 1"
`

func TestCredentialCommandsEndToEnd(t *testing.T) {
	h := newHarness(echoAnswers)
	h.env["DECIDE_CONFIG"] = "/cfg/cmd.toml"
	h.files["/cfg/cmd.toml"] = []byte(commandConfig)
	h.useRealResolve()
	h.app.RunCommand = runCredentialCommand // the real sh -c runner

	if code := h.run("hi", "yes", "Greeting?"); code != ExitOK {
		t.Fatalf("ok: code=%d stderr=%s", code, h.stderr.String())
	}

	for _, tc := range []struct {
		entry, want string
	}{
		{"fails", `decide: model entry "fails": api_key_command exited with status 1: vault locked`},
		{"empty", `decide: model entry "empty": api_key_command printed nothing on standard output`},
		{"slow", `decide: model entry "slow": api_key_command timed out after 300ms`},
	} {
		code := h.run("hi", "-u", tc.entry, "yes", "Greeting?")
		got := strings.TrimSpace(h.stderr.String())
		if code != ExitUsage || got != tc.want {
			t.Fatalf("%s: code=%d stderr=%q", tc.entry, code, got)
		}
		if strings.Contains(got, "sk-") || strings.Contains(got, "should-not-run") {
			t.Fatalf("%s: stderr leaks: %q", tc.entry, got)
		}
	}
}

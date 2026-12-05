package skills

import (
	"strings"
	"testing"
)

func TestListAndGet(t *testing.T) {
	list, err := List()
	if err != nil {
		t.Fatalf("List() error: %v", err)
	}
	if len(list) == 0 || list[0].Name != "core" {
		t.Fatalf("expected core skill, got %+v", list)
	}
	if list[0].Description == "" {
		t.Fatalf("expected nonempty description for core")
	}
	if len(list[0].References) < 3 {
		t.Fatalf("expected references for core, got %+v", list[0].References)
	}

	core, err := Get("core", false)
	if err != nil {
		t.Fatalf("Get(core, false) error: %v", err)
	}
	if !strings.Contains(core, "# decide core") {
		t.Fatalf("unexpected core content")
	}

	full, err := Get("core", true)
	if err != nil {
		t.Fatalf("Get(core, true) error: %v", err)
	}
	if len(full) <= len(core) || !strings.Contains(full, "# Reference: Providers") {
		t.Fatalf("expected full content to include references")
	}

	for _, ref := range []string{"commands", "commands.md", "references/commands.md"} {
		body, err := GetRef("core", ref)
		if err != nil || !strings.Contains(body, "Exit codes") {
			t.Fatalf("GetRef(core, %q) failed: err=%v", ref, err)
		}
	}

	if body, err := GetRef("core", "config"); err != nil || !strings.Contains(body, "api_key_command") {
		t.Fatalf("GetRef(core, config) failed: err=%v", err)
	}

	if _, err := Get("../secret", false); err == nil {
		t.Fatalf("expected traversal rejection")
	}
	if _, err := GetRef("core", "../SKILL.md"); err == nil {
		t.Fatalf("expected ref traversal rejection")
	}
}

package skills

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

//go:embed all:data
var contentFS embed.FS

// Skill describes one embedded skill bundled in the decide binary.
type Skill struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	References  []string `json:"references,omitempty"`
}

// List returns metadata for all bundled skills in deterministic order.
func List() ([]Skill, error) {
	entries, err := fs.ReadDir(contentFS, "data")
	if err != nil {
		return nil, err
	}
	var out []Skill
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		body, err := fs.ReadFile(contentFS, path.Join("data", name, "SKILL.md"))
		if err != nil {
			continue
		}
		refs, _ := listRefs(name)
		out = append(out, Skill{
			Name:        name,
			Description: parseFrontmatterField(string(body), "description"),
			References:  refs,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Get returns a skill's main SKILL.md content. If full is true, all references
// for that skill are appended in sorted order.
func Get(name string, full bool) (string, error) {
	if err := validateName(name); err != nil {
		return "", err
	}
	raw, err := fs.ReadFile(contentFS, path.Join("data", name, "SKILL.md"))
	if err != nil {
		return "", fmt.Errorf("unknown skill %q (run 'decide skills list' to see available skills)", name)
	}
	if !full {
		return string(raw), nil
	}
	refs, err := listRefs(name)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.Write(raw)
	for _, ref := range refs {
		refBody, err := GetRef(name, ref)
		if err != nil {
			return "", err
		}
		if !strings.HasSuffix(b.String(), "\n") {
			b.WriteByte('\n')
		}
		b.WriteString("\n---\n\n")
		b.WriteString(refBody)
	}
	return b.String(), nil
}

// GetRef returns one reference file for a skill. Accepts short names ("commands"),
// filenames ("commands.md"), or relative paths ("references/commands.md").
func GetRef(skillName, ref string) (string, error) {
	if err := validateName(skillName); err != nil {
		return "", err
	}
	normalized := strings.TrimSpace(ref)
	normalized = strings.TrimPrefix(normalized, "./")
	normalized = strings.TrimPrefix(normalized, "references/")
	if normalized == "" || strings.Contains(normalized, "..") || strings.Contains(normalized, "/") || strings.Contains(normalized, "\\") {
		return "", fmt.Errorf("invalid reference %q", ref)
	}
	candidates := []string{normalized}
	if !strings.HasSuffix(normalized, ".md") {
		candidates = append(candidates, normalized+".md")
	}
	for _, cand := range candidates {
		raw, err := fs.ReadFile(contentFS, path.Join("data", skillName, "references", cand))
		if err == nil {
			return string(raw), nil
		}
	}
	refs, _ := listRefs(skillName)
	return "", fmt.Errorf("unknown reference %q for skill %q (available: %s)", ref, skillName, strings.Join(refs, ", "))
}

func listRefs(skillName string) ([]string, error) {
	entries, err := fs.ReadDir(contentFS, path.Join("data", skillName, "references"))
	if err != nil {
		if err == fs.ErrNotExist || strings.Contains(err.Error(), "file does not exist") {
			return nil, nil
		}
		return nil, err
	}
	var refs []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		refs = append(refs, path.Join("references", entry.Name()))
	}
	sort.Strings(refs)
	return refs, nil
}

func validateName(name string) error {
	if name == "" || strings.Contains(name, "..") || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return fmt.Errorf("invalid skill name %q", name)
	}
	return nil
}

func parseFrontmatterField(doc, key string) string {
	lines := strings.Split(doc, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	prefix := key + ":"
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			break
		}
		if strings.HasPrefix(line, prefix) {
			val := strings.TrimSpace(strings.TrimPrefix(line, prefix))
			val = strings.Trim(val, `"'`)
			return val
		}
	}
	return ""
}

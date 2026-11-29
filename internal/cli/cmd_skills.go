package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/pflag"

	"github.com/spachava753/decide/internal/skills"
)

func (a *App) runSkills(opts CommonOpts, args []string) (int, error) {
	if len(args) == 0 {
		return a.runSkillsList(opts, nil)
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprint(a.Stdout, skillsHelp())
		return ExitOK, nil
	case "list", "ls":
		return a.runSkillsList(opts, args[1:])
	case "get":
		return a.runSkillsGet(opts, args[1:])
	default:
		// Allow `decide skills --json` as shorthand for `decide skills list --json`.
		if strings.HasPrefix(args[0], "-") {
			return a.runSkillsList(opts, args)
		}
		return ExitUsage, usageErrorf("unknown skills subcommand %q (expected 'list' or 'get')\nRun 'decide skills --help' for usage.", args[0])
	}
}

func (a *App) runSkillsList(opts CommonOpts, args []string) (int, error) {
	var showHelp bool
	fs := pflag.NewFlagSet("skills list", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVarP(&opts.JSON, "json", "j", opts.JSON, "Output as JSON")
	fs.BoolVarP(&showHelp, "help", "h", false, "Show help")

	if err := fs.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide skills --help' for usage.", err)
	}
	if showHelp {
		fmt.Fprint(a.Stdout, skillsHelp())
		return ExitOK, nil
	}
	if len(fs.Args()) > 0 {
		return ExitUsage, usageErrorf("skills list does not accept arguments (got %q)", strings.Join(fs.Args(), " "))
	}

	list, err := skills.List()
	if err != nil {
		return ExitError, runtimeErrorf("list skills: %v", err)
	}
	if opts.JSON {
		if err := writeJSONLine(a.Stdout, map[string]any{"version": resolvedVersion(), "skills": list}); err != nil {
			return ExitError, runtimeErrorf("write output: %v", err)
		}
		return ExitOK, nil
	}

	for _, s := range list {
		fmt.Fprintf(a.Stdout, "  %-12s  %s\n", s.Name, s.Description)
		if len(s.References) > 0 {
			fmt.Fprintf(a.Stdout, "  %-12s  refs: %s\n", "", strings.Join(s.References, ", "))
		}
	}
	return ExitOK, nil
}

func (a *App) runSkillsGet(opts CommonOpts, args []string) (int, error) {
	var (
		full     bool
		all      bool
		refs     []string
		showHelp bool
	)

	fs := pflag.NewFlagSet("skills get", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&full, "full", false, "Include all references for each skill")
	fs.BoolVar(&all, "all", false, "Output every bundled skill")
	fs.StringArrayVar(&refs, "ref", nil, "Output only the named reference (repeatable)")
	fs.BoolVarP(&opts.JSON, "json", "j", opts.JSON, "Output as JSON")
	fs.BoolVarP(&showHelp, "help", "h", false, "Show help")

	if err := fs.Parse(args); err != nil {
		return ExitUsage, usageErrorf("%v\nRun 'decide skills --help' for usage.", err)
	}
	if showHelp {
		fmt.Fprint(a.Stdout, skillsHelp())
		return ExitOK, nil
	}
	if full && len(refs) > 0 {
		return ExitUsage, usageErrorf("cannot combine --full and --ref")
	}

	names := fs.Args()
	if all {
		if len(names) > 0 {
			return ExitUsage, usageErrorf("cannot combine --all with skill names")
		}
		if len(refs) > 0 {
			return ExitUsage, usageErrorf("cannot combine --all with --ref")
		}
		list, err := skills.List()
		if err != nil {
			return ExitError, runtimeErrorf("list skills: %v", err)
		}
		for _, s := range list {
			names = append(names, s.Name)
		}
	}
	if len(names) == 0 {
		return ExitUsage, usageErrorf("skills get requires a skill name (e.g. 'decide skills get core') or --all")
	}
	if len(refs) > 0 && len(names) > 1 {
		return ExitUsage, usageErrorf("--ref can only be used with a single skill name")
	}

	type skillPayload struct {
		Name    string `json:"name"`
		Ref     string `json:"ref,omitempty"`
		Content string `json:"content"`
	}

	var payloads []skillPayload
	if len(refs) > 0 {
		for _, ref := range refs {
			body, err := skills.GetRef(names[0], ref)
			if err != nil {
				return ExitUsage, usageErrorf("%v", err)
			}
			payloads = append(payloads, skillPayload{Name: names[0], Ref: ref, Content: body})
		}
	} else {
		for _, name := range names {
			body, err := skills.Get(name, full)
			if err != nil {
				return ExitUsage, usageErrorf("%v", err)
			}
			payloads = append(payloads, skillPayload{Name: name, Content: body})
		}
	}

	if opts.JSON {
		if len(payloads) == 1 {
			if err := writeJSONLine(a.Stdout, payloads[0]); err != nil {
				return ExitError, runtimeErrorf("write output: %v", err)
			}
		} else {
			if err := writeJSONLine(a.Stdout, map[string]any{"version": resolvedVersion(), "items": payloads}); err != nil {
				return ExitError, runtimeErrorf("write output: %v", err)
			}
		}
		return ExitOK, nil
	}

	for i, p := range payloads {
		if i > 0 {
			fmt.Fprint(a.Stdout, "\n---\n\n")
		}
		fmt.Fprint(a.Stdout, p.Content)
		if !strings.HasSuffix(p.Content, "\n") {
			fmt.Fprintln(a.Stdout)
		}
	}
	return ExitOK, nil
}

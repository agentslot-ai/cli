package cli

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/agentslot-ai/cli/skills"
)

type skillMeta struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Entry       string   `json:"entry"`
	Files       []string `json:"files"`
}

func bundledSkills() ([]skillMeta, error) {
	entries, err := fs.ReadDir(skills.FS, ".")
	if err != nil {
		return nil, err
	}
	var out []skillMeta
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		skillPath := name + "/SKILL.md"
		raw, err := fs.ReadFile(skills.FS, skillPath)
		if err != nil {
			continue
		}
		var files []string
		_ = fs.WalkDir(skills.FS, name, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel := strings.TrimPrefix(p, name+"/")
			files = append(files, rel)
			return nil
		})
		sort.Strings(files)
		out = append(out, skillMeta{
			Name:        name,
			Description: parseFrontmatterField(string(raw), "description"),
			Entry:       "SKILL.md",
			Files:       files,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func parseFrontmatterField(md, key string) string {
	if !strings.HasPrefix(md, "---\n") {
		return ""
	}
	rest := md[4:]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return ""
	}
	prefix := key + ":"
	for _, line := range strings.Split(rest[:end], "\n") {
		if strings.HasPrefix(line, prefix) {
			v := strings.TrimSpace(strings.TrimPrefix(line, prefix))
			return strings.Trim(v, `"'`)
		}
	}
	return ""
}

func (a *App) cmdSkill(args []string) error {
	if len(args) == 0 || hasHelpFlag(args[:1]) {
		fmt.Fprintln(a.IO.Out, `Usage:
  agentslot skill list [--json]
  agentslot skill show [name] [--ref <references/file.md>]
  agentslot skill install [--name agentslot] [--target claude|codex|cursor|opencode|agents|all] [--scope project|user] [--dir <path>] [--force]

Examples:
  agentslot skill show
  agentslot skill install --target all --scope project
  agentslot skill install --target claude --scope user`)
		return nil
	}
	switch args[0] {
	case "list", "ls":
		return a.cmdSkillList()
	case "show", "print", "cat":
		return a.cmdSkillShow(args[1:])
	case "install":
		return a.cmdSkillInstall(args[1:])
	default:
		return usageErr(fmt.Sprintf("unknown skill subcommand %q", args[0]), "Use 'list', 'show', or 'install'.")
	}
}

func (a *App) cmdSkillList() error {
	list, err := bundledSkills()
	if err != nil {
		return err
	}
	if a.Opts.JSON {
		return a.writeJSON(map[string]any{"skills": list})
	}
	tw := a.newTabWriter()
	fmt.Fprintln(tw, "NAME\tFILES\tDESCRIPTION")
	for _, s := range list {
		desc := s.Description
		if len(desc) > 90 {
			desc = desc[:87] + "..."
		}
		fmt.Fprintf(tw, "%s\t%d\t%s\n", s.Name, len(s.Files), desc)
	}
	return tw.Flush()
}

func (a *App) cmdSkillShow(args []string) error {
	fsFlags := flag.NewFlagSet("skill show", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)
	ref := fsFlags.String("ref", "", "Relative file inside the skill (default: SKILL.md)")
	if err := fsFlags.Parse(args); err != nil {
		return usageErr(err.Error(), "Usage: agentslot skill show [agentslot] [--ref references/cli.md]")
	}
	name := "agentslot"
	if fsFlags.NArg() > 0 {
		name = strings.TrimSpace(fsFlags.Arg(0))
	}
	rel := strings.TrimSpace(*ref)
	if rel == "" {
		rel = "SKILL.md"
	}
	if strings.Contains(rel, "..") || strings.HasPrefix(rel, "/") {
		return usageErr("invalid --ref path", "Pass a relative path such as references/cli.md.")
	}
	raw, err := fs.ReadFile(skills.FS, name+"/"+rel)
	if err != nil {
		return &CLIError{
			Code:     "not_found",
			Message:  fmt.Sprintf("Skill file %s/%s not found.", name, rel),
			ExitCode: ExitNotFound,
			Hint:     "Run 'agentslot skill list --json' to see available skills and reference files.",
		}
	}
	if a.Opts.JSON {
		return a.writeJSON(map[string]any{
			"name":    name,
			"file":    rel,
			"content": string(raw),
		})
	}
	_, err = a.IO.Out.Write(raw)
	return err
}

func (a *App) cmdSkillInstall(args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, `Usage: agentslot skill install [flags]

Flags:
  --name <skill>       Skill to install (default: agentslot)
  --target <target>    claude | codex | cursor | opencode | agents | all (default: agents)
  --scope <scope>      project | user (default: project)
  --dir <path>         Explicit destination root directory (overrides --target and --scope)
  --force              Overwrite existing files without error`)
		return nil
	}
	fsFlags := flag.NewFlagSet("skill install", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)
	name := fsFlags.String("name", "agentslot", "Skill name")
	target := fsFlags.String("target", "agents", "Target agent ecosystem")
	scope := fsFlags.String("scope", "project", "Install scope: project or user")
	customDir := fsFlags.String("dir", "", "Explicit install root directory")
	force := fsFlags.Bool("force", true, "Overwrite existing skill files")
	if err := fsFlags.Parse(args); err != nil {
		return usageErr(err.Error(), "Run 'agentslot skill install --help'.")
	}

	if _, err := fs.ReadFile(skills.FS, *name+"/SKILL.md"); err != nil {
		return &CLIError{
			Code:     "not_found",
			Message:  fmt.Sprintf("Bundled skill %q not found.", *name),
			ExitCode: ExitNotFound,
		}
	}

	destRoots, err := a.resolveSkillDestinations(*target, *scope, *customDir)
	if err != nil {
		return err
	}

	type installResult struct {
		Target string   `json:"target"`
		Path   string   `json:"path"`
		Files  []string `json:"files"`
	}
	var results []installResult
	for _, dst := range destRoots {
		skillDir := filepath.Join(dst.Root, *name)
		var written []string
		err := fs.WalkDir(skills.FS, *name, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel := strings.TrimPrefix(p, *name)
			rel = strings.TrimPrefix(rel, "/")
			if rel == "" {
				return os.MkdirAll(skillDir, 0o755)
			}
			outPath := filepath.Join(skillDir, filepath.FromSlash(rel))
			if d.IsDir() {
				return os.MkdirAll(outPath, 0o755)
			}
			if !*force {
				if _, statErr := os.Stat(outPath); statErr == nil {
					return &CLIError{
						Code:     "already_exists",
						Message:  fmt.Sprintf("%s already exists.", outPath),
						ExitCode: ExitConflict,
						Hint:     "Pass --force to overwrite existing skill files.",
					}
				}
			}
			data, err := fs.ReadFile(skills.FS, p)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(outPath, data, 0o644); err != nil {
				return err
			}
			written = append(written, rel)
			return nil
		})
		if err != nil {
			return err
		}
		sort.Strings(written)
		results = append(results, installResult{Target: dst.Target, Path: skillDir, Files: written})
	}

	if a.Opts.JSON {
		return a.writeJSON(map[string]any{
			"skill":        *name,
			"scope":        *scope,
			"installations": results,
		})
	}
	for _, r := range results {
		fmt.Fprintf(a.IO.Out, "Installed skill %q (%d files) -> %s\n", *name, len(r.Files), r.Path)
	}
	return nil
}

type skillDest struct {
	Target string
	Root   string
}

func (a *App) resolveSkillDestinations(target, scope, customDir string) ([]skillDest, error) {
	if strings.TrimSpace(customDir) != "" {
		return []skillDest{{Target: "custom", Root: customDir}}, nil
	}
	if scope != "project" && scope != "user" {
		return nil, usageErr(fmt.Sprintf("invalid --scope %q", scope), "Use --scope project or --scope user.")
	}
	var base string
	var err error
	if scope == "project" {
		base, err = a.workDir()
	} else {
		base, err = a.homeDir()
	}
	if err != nil {
		return nil, err
	}

	dirFor := func(t string) (string, bool) {
		if scope == "project" {
			switch t {
			case "claude":
				return filepath.Join(base, ".claude", "skills"), true
			case "codex", "agents":
				return filepath.Join(base, ".agents", "skills"), true
			case "cursor":
				return filepath.Join(base, ".cursor", "skills"), true
			case "opencode":
				return filepath.Join(base, ".opencode", "skills"), true
			}
		} else {
			switch t {
			case "claude":
				return filepath.Join(base, ".claude", "skills"), true
			case "agents":
				return filepath.Join(base, ".agents", "skills"), true
			case "codex":
				return filepath.Join(base, ".codex", "skills"), true
			case "cursor":
				return filepath.Join(base, ".cursor", "skills"), true
			case "opencode":
				return filepath.Join(base, ".config", "opencode", "skills"), true
			}
		}
		return "", false
	}

	if target == "all" {
		order := []string{"agents", "claude", "cursor", "opencode"}
		if scope == "user" {
			order = []string{"agents", "claude", "codex", "cursor", "opencode"}
		}
		seen := map[string]bool{}
		var out []skillDest
		for _, t := range order {
			p, ok := dirFor(t)
			if ok && !seen[p] {
				seen[p] = true
				out = append(out, skillDest{Target: t, Root: p})
			}
		}
		return out, nil
	}
	p, ok := dirFor(target)
	if !ok {
		return nil, usageErr(fmt.Sprintf("unknown --target %q", target), "Supported targets: claude, codex, cursor, opencode, agents, all.")
	}
	return []skillDest{{Target: target, Root: p}}, nil
}

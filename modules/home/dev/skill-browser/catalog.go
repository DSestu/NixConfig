package main

// The catalog: every skill Claude Code can load, grouped by where it comes
// from. Nix writes the pinned sources to ~/.claude/skill-groups.json
// (dev/agent-sources.nix, skillGroups); hand-written and claude.ai-synced
// skills are found on disk.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

type Skill struct {
	Name, Desc, Path, Invoke, Body string
}

type Group struct {
	Name, Kind, URL, Desc, Root string
	Skills                      []Skill
}

// source is one entry of skill-groups.json.
type source struct {
	Name        string   `json:"name"`
	Kind        string   `json:"kind"` // plugin | repo | local
	URL         string   `json:"url"`
	Description string   `json:"description"`
	Root        string   `json:"root"`
	SkillsDir   string   `json:"skillsDir"`
	Only        []string `json:"only"`
}

func Load(home string) ([]Group, error) {
	b, err := os.ReadFile(filepath.Join(home, ".claude/skill-groups.json"))
	if err != nil {
		return nil, fmt.Errorf("skill index missing (home-manager writes it): %w", err)
	}
	var srcs []source
	if err := json.Unmarshal(b, &srcs); err != nil {
		return nil, fmt.Errorf("skill-groups.json: %w", err)
	}
	var gs []Group
	for _, s := range srcs {
		desc := s.Description
		if desc == "" {
			desc = groupDesc(s.Root)
		}
		prefix := ""
		if s.Kind == "plugin" {
			prefix = s.Name + ":" // Claude Code namespaces plugin skills
		}
		gs = append(gs, Group{Name: s.Name, Kind: s.Kind, URL: s.URL, Desc: desc, Root: s.Root, Skills: scan(s.SkillsDir, s.Only, prefix)})
	}
	dir := filepath.Join(home, ".claude/skills")
	gs = append(gs, Group{Name: "local", Kind: "local", Root: dir,
		Desc: "Hand-written in ~/.claude/skills, outside Nix.", Skills: unmanaged(dir)})
	var synced []Skill
	accounts, _ := filepath.Glob(filepath.Join(dir, "synced", "*"))
	for _, d := range accounts {
		synced = append(synced, scan(d, nil, "anthropic-skills:")...)
	}
	gs = append(gs, Group{Name: "claude.ai", Kind: "synced", Root: filepath.Join(dir, "synced"),
		Desc: "Synced from your claude.ai account; Claude Code lists them as anthropic-skills:<name>.", Skills: synced})
	return slices.DeleteFunc(gs, func(g Group) bool { return len(g.Skills) == 0 }), nil
}

// scan reads the skills in dir: dir itself when it holds a SKILL.md,
// otherwise each <name>/SKILL.md below it (only those in only, if set).
func scan(dir string, only []string, prefix string) []Skill {
	if dir == "" {
		return nil
	}
	if s, ok := parse(filepath.Join(dir, "SKILL.md"), prefix); ok {
		return []Skill{s}
	}
	ents, _ := os.ReadDir(dir)
	var out []Skill
	for _, e := range ents {
		if len(only) > 0 && !slices.Contains(only, e.Name()) {
			continue
		}
		if s, ok := parse(filepath.Join(dir, e.Name(), "SKILL.md"), prefix); ok {
			out = append(out, s)
		}
	}
	return out
}

// unmanaged reads the skills in dir whose SKILL.md is a real file: Nix
// links its own in as symlinks, and those are listed under their source.
func unmanaged(dir string) []Skill {
	ents, _ := os.ReadDir(dir)
	var out []Skill
	for _, e := range ents {
		p := filepath.Join(dir, e.Name(), "SKILL.md")
		if fi, err := os.Lstat(p); err != nil || fi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if s, ok := parse(p, ""); ok {
			out = append(out, s)
		}
	}
	return out
}

func parse(path, prefix string) (Skill, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Skill{}, false
	}
	fm, body := splitFrontmatter(string(b))
	name := fm["name"]
	if name == "" {
		name = filepath.Base(filepath.Dir(path))
	}
	return Skill{Name: name, Desc: oneLine(fm["description"]), Path: path, Invoke: "/" + prefix + name, Body: body}, true
}

// splitFrontmatter returns the string fields of the leading YAML block and
// the markdown after it.
func splitFrontmatter(s string) (map[string]string, string) {
	s = strings.ReplaceAll(strings.TrimPrefix(s, "\ufeff"), "\r\n", "\n")
	if !strings.HasPrefix(s, "---\n") {
		return map[string]string{}, s
	}
	rest := s[4:]
	end := strings.Index("\n"+rest, "\n---")
	if end < 0 {
		return map[string]string{}, s
	}
	head, body := rest[:max(0, end-1)], rest[end:]
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[i+1:]
	} else {
		body = ""
	}
	fm := map[string]string{}
	var raw map[string]any
	if yaml.Unmarshal([]byte(head), &raw) == nil {
		for k, v := range raw {
			if str, ok := v.(string); ok {
				fm[k] = strings.TrimSpace(str)
			}
		}
		return fm, body
	}
	// invalid YAML, usually an unquoted ": " in a description: keep the
	// top-level one-line keys
	for _, l := range strings.Split(head, "\n") {
		if k, v, ok := strings.Cut(l, ":"); ok && !strings.HasPrefix(l, " ") {
			fm[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return fm, body
}

// groupDesc is a source's own description: its plugin.json, else the first
// paragraph of its README.
func groupDesc(root string) string {
	if root == "" {
		return ""
	}
	var p struct {
		Description string `json:"description"`
	}
	if b, err := os.ReadFile(filepath.Join(root, ".claude-plugin/plugin.json")); err == nil && json.Unmarshal(b, &p) == nil && p.Description != "" {
		return oneLine(p.Description)
	}
	b, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		return ""
	}
	return firstParagraph(string(b))
}

// firstParagraph is the first run of prose lines, skipping headings, badges,
// HTML, rules and code fences.
func firstParagraph(md string) string {
	var para []string
	for _, l := range strings.Split(md, "\n") {
		t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), ">"))
		noise := t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "<") ||
			strings.HasPrefix(t, "[![") || strings.HasPrefix(t, "![") ||
			strings.HasPrefix(t, "---") || strings.HasPrefix(t, "```") ||
			strings.Count(t, "](") >= 3 // a nav bar of links, e.g. README languages
		if noise {
			if len(para) > 0 {
				break
			}
			continue
		}
		para = append(para, t)
	}
	return strings.Join(para, " ")
}

// oneLine collapses whitespace: a description is one tree row.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

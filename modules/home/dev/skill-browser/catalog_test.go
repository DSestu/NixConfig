package main

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSplitFrontmatter(t *testing.T) {
	cases := []struct{ in, name, desc, body string }{
		{"---\nname: a\ndescription: does a\n---\n# A\n", "a", "does a", "# A\n"},
		{"---\nname: b\ndescription: >\n  folded\n  text\n---\nbody", "b", "folded text", "body"},
		// unquoted ": " is invalid YAML; the line fallback still reads it
		{"---\nname: c\ndescription: Use when: things break\n---\nx", "c", "Use when: things break", "x"},
		{"# no frontmatter", "", "", "# no frontmatter"},
	}
	for _, c := range cases {
		fm, body := splitFrontmatter(c.in)
		if fm["name"] != c.name || fm["description"] != c.desc || body != c.body {
			t.Errorf("%q: got name=%q desc=%q body=%q", c.in, fm["name"], fm["description"], body)
		}
	}
}

func TestLoad(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "store/repo")
	write(t, filepath.Join(repo, "README.md"), "# Repo\n\n[![badge](x)](y)\n\n[en](a) · [fr](b) · [de](c)\n\nGood skills\nfor you.\n\nMore.\n")
	write(t, filepath.Join(repo, "skills/one/SKILL.md"), "---\nname: one\ndescription: first\n---\n")
	write(t, filepath.Join(repo, "skills/dev/SKILL.md"), "---\nname: dev\n---\n")
	plug := filepath.Join(home, "store/plug")
	write(t, filepath.Join(plug, ".claude-plugin/plugin.json"), `{"description":"A plugin"}`)
	write(t, filepath.Join(plug, "SKILL.md"), "---\nname: solo\ndescription: root skill\n---\n")
	write(t, filepath.Join(home, ".claude/skill-groups.json"), `[
		{"name":"repo","kind":"repo","root":"`+repo+`","skillsDir":"`+repo+`/skills","only":["one"]},
		{"name":"plug","kind":"plugin","root":"`+plug+`","skillsDir":"`+plug+`"}]`)
	skills := filepath.Join(home, ".claude/skills")
	write(t, filepath.Join(skills, "mine/SKILL.md"), "---\nname: mine\ndescription: hand-written\n---\n")
	if err := os.MkdirAll(filepath.Join(skills, "linked"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "skills/one/SKILL.md"), filepath.Join(skills, "linked/SKILL.md")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(skills, "synced/acct/docx/SKILL.md"), "---\nname: docx\ndescription: Word\n---\n")

	gs, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"repo": "/one", "plug": "/plug:solo", "local": "/mine", "claude.ai": "/anthropic-skills:docx"}
	if len(gs) != len(want) {
		t.Fatalf("got %d groups, want %d: %+v", len(gs), len(want), gs)
	}
	for _, g := range gs {
		if len(g.Skills) != 1 || g.Skills[0].Invoke != want[g.Name] {
			t.Errorf("group %s: %+v", g.Name, g.Skills)
		}
	}
	if gs[0].Desc != "Good skills for you." || gs[1].Desc != "A plugin" {
		t.Errorf("descs: %q, %q", gs[0].Desc, gs[1].Desc)
	}
}

func TestFilter(t *testing.T) {
	m := NewModel([]Group{
		{Name: "alpha", Skills: []Skill{{Name: "review"}, {Name: "deploy"}}},
		{Name: "beta", Skills: []Skill{{Name: "other", Desc: "Code review helper"}}},
	})
	if len(m.rows) != 2 { // folded: group headers only
		t.Fatalf("folded rows: %v", m.rows)
	}
	m.query = "review"
	m.rebuild()
	if want := []row{{0, -1}, {0, 0}, {1, -1}, {1, 0}}; !equal(m.rows, want) {
		t.Errorf("review: %v, want %v", m.rows, want)
	}
	m.query = "beta" // group name shows the whole group
	m.rebuild()
	if want := []row{{1, -1}, {1, 0}}; !equal(m.rows, want) {
		t.Errorf("beta: %v, want %v", m.rows, want)
	}
}

func equal(a, b []row) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestClick(t *testing.T) {
	m := NewModel([]Group{{Name: "a", Skills: []Skill{{Name: "x"}}}, {Name: "b", Skills: []Skill{{Name: "y"}}}})
	m.w, m.h = 120, 30
	n, _ := m.click(5, 3) // second tree row: group b
	m = n.(Model)
	if m.cur != 1 || len(m.rows) != 2 {
		t.Fatalf("select: cur=%d rows=%v", m.cur, m.rows)
	}
	n, _ = m.click(5, 3) // again: unfold it
	m = n.(Model)
	if len(m.rows) != 3 {
		t.Fatalf("unfold: rows=%v", m.rows)
	}
	n, _ = m.click(5, 0)
	if !n.(Model).searching {
		t.Fatal("header click should start a search")
	}
}

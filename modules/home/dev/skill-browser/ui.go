package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// row is a line of the tree: a group header (s == -1) or one of its skills.
type row struct{ g, s int }

type Model struct {
	groups    []Group
	open      map[int]bool
	query     string
	searching bool
	rows      []row
	shown     map[int]int // matching skills per group, for the header count
	cur, top  int         // cursor and first visible tree row
	scroll    int         // preview scroll
	w, h      int
	status    string
}

type editedMsg struct{ err error }

func NewModel(gs []Group) Model {
	m := Model{groups: gs, open: map[int]bool{}}
	m.rebuild()
	return m
}

func (m Model) Init() tea.Cmd { return nil }

// rebuild recomputes the visible rows from the query, keeping the cursor on
// the same row when it is still visible.
func (m *Model) rebuild() {
	var keep row
	if m.cur < len(m.rows) {
		keep = m.rows[m.cur]
	}
	terms := strings.Fields(strings.ToLower(m.query))
	m.rows, m.shown = nil, map[int]int{}
	for gi, g := range m.groups {
		whole := hasAll(strings.ToLower(g.Name), terms) // a group-name match shows all of it
		var ss []int
		for si, s := range g.Skills {
			if whole || hasAll(strings.ToLower(g.Name+" "+s.Name+" "+s.Desc), terms) {
				ss = append(ss, si)
			}
		}
		if len(terms) > 0 && len(ss) == 0 {
			continue
		}
		m.shown[gi] = len(ss)
		m.rows = append(m.rows, row{gi, -1})
		if m.open[gi] || len(terms) > 0 {
			for _, si := range ss {
				m.rows = append(m.rows, row{gi, si})
			}
		}
	}
	m.cur = 0
	for i, r := range m.rows {
		if r == keep {
			m.cur = i
		}
	}
	m.scroll = 0
}

func hasAll(s string, terms []string) bool {
	for _, t := range terms {
		if !strings.Contains(s, t) {
			return false
		}
	}
	return true
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	n := next.(Model)
	n.clamp()
	return n, cmd
}

// clamp keeps the cursor on screen and the preview scroll inside its text.
func (m *Model) clamp() {
	bh := m.bodyH()
	m.top = min(m.top, m.cur)
	if m.cur >= m.top+bh {
		m.top = m.cur - bh + 1
	}
	m.scroll = min(m.scroll, max(0, len(m.rendered())-bh))
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case editedMsg:
		if msg.err != nil {
			m.status = "editor: " + msg.err.Error()
		}
	case tea.MouseWheelMsg:
		d := 3
		if msg.Button == tea.MouseWheelUp {
			d = -3
		}
		if msg.X < m.treeW() {
			m.move(d / 3)
		} else {
			m.scroll = max(0, m.scroll+d)
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			return m.click(msg.X, msg.Y)
		}
	case tea.KeyPressMsg:
		m.status = ""
		if m.searching {
			return m.searchKey(msg)
		}
		return m.key(msg.String())
	}
	return m, nil
}

func (m Model) searchKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k := msg.String(); k {
	case "esc":
		m.searching, m.query = false, ""
	case "enter":
		m.searching = false
	case "up", "down", "pgup", "pgdown":
		return m.key(k)
	case "ctrl+c":
		return m, tea.Quit
	case "backspace":
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
		}
	case "ctrl+u":
		m.query = ""
	default:
		m.query += msg.Text
	}
	m.rebuild()
	return m, nil
}

func (m Model) key(k string) (tea.Model, tea.Cmd) {
	if len(m.rows) == 0 && k != "q" && k != "/" && k != "esc" && k != "ctrl+c" {
		return m, nil
	}
	half := max(1, m.bodyH()/2)
	switch k {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "/":
		m.searching = true
	case "esc":
		m.query = ""
		m.rebuild()
	case "j", "down":
		m.move(1)
	case "k", "up":
		m.move(-1)
	case "g", "home":
		m.move(-len(m.rows))
	case "G", "end":
		m.move(len(m.rows))
	case "pgdown", "ctrl+d", "J":
		m.scroll += half
	case "pgup", "ctrl+u", "K":
		m.scroll = max(0, m.scroll-half)
	case "l", "right":
		m.setOpen(true)
	case "h", "left":
		m.setOpen(false)
	case "space":
		r := m.rows[m.cur]
		m.open[r.g] = !m.open[r.g]
		m.rebuild()
	case "enter":
		if r := m.rows[m.cur]; r.s < 0 {
			m.open[r.g] = !m.open[r.g]
			m.rebuild()
		} else {
			return m, edit(m.groups[r.g].Skills[r.s].Path)
		}
	case "e":
		if r := m.rows[m.cur]; r.s >= 0 {
			return m, edit(m.groups[r.g].Skills[r.s].Path)
		}
	}
	return m, nil
}

// click: the header starts a search; a tree row is selected, and clicking
// the selected row again does what enter does (fold a group, edit a skill).
func (m Model) click(x, y int) (tea.Model, tea.Cmd) {
	if y == 0 {
		m.searching = true
		return m, nil
	}
	m.searching = false
	i := m.top + y - 2 // header and the box's top border sit above row 0
	if x == 0 || x >= m.treeW()-1 || y < 2 || i >= len(m.rows) {
		return m, nil
	}
	if i == m.cur {
		return m.key("enter")
	}
	m.cur, m.scroll = i, 0
	return m, nil
}

func (m *Model) move(d int) {
	m.cur = min(max(0, m.cur+d), len(m.rows)-1)
	m.scroll = 0
}

// setOpen folds or unfolds the selected group; on a skill, left jumps to
// its group.
func (m *Model) setOpen(open bool) {
	r := m.rows[m.cur]
	if r.s >= 0 {
		if !open {
			for m.rows[m.cur].s >= 0 {
				m.cur--
			}
			m.scroll = 0
		}
		return
	}
	m.open[r.g] = open
	m.rebuild()
}

// edit opens path in $VISUAL / $EDITOR; Nix-managed skills are read-only
// store files, so for those this is a pager.
func edit(path string) tea.Cmd {
	ed := os.Getenv("VISUAL")
	if ed == "" {
		ed = os.Getenv("EDITOR")
	}
	if ed == "" {
		ed = "vi"
	}
	f := strings.Fields(ed)
	return tea.ExecProcess(exec.Command(f[0], append(f[1:], path)...), func(err error) tea.Msg { return editedMsg{err} })
}

// ── view ─────────────────────────────────────────────────────────────────

func (m Model) treeW() int { return min(max(m.w*2/5, 30), 60) }
func (m Model) bodyH() int { return max(1, m.h-4) } // header, footer, two borders

func (m Model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	// bubbletea already drops cell colours under NO_COLOR (colorprofile);
	// the terminal background it would still repaint, so skip that too.
	if os.Getenv("NO_COLOR") == "" {
		v.BackgroundColor = cBg
	}
	v.WindowTitle = "skills"
	if m.w == 0 {
		return v
	}
	tw := m.treeW()
	pw := m.w - tw
	title := "Preview"
	if len(m.rows) > 0 {
		r := m.rows[m.cur]
		title = m.groups[r.g].Name
		if r.s >= 0 {
			title += " › " + m.groups[r.g].Skills[r.s].Name
		}
	}
	tree := frame(fmt.Sprintf("Sources %d", len(m.shown)), !m.searching, tw, m.h-2, m.treeLines(tw-2))
	prev := frame(title, false, pw, m.h-2, m.previewLines())
	var b strings.Builder
	b.WriteString(fit(m.header(), m.w) + "\n")
	for i := range tree {
		b.WriteString(tree[i] + prev[i] + "\n")
	}
	b.WriteString(fit(m.footer(), m.w))
	v.SetContent(b.String())
	return v
}

func (m Model) header() string {
	n := 0
	for _, c := range m.shown {
		n += c
	}
	h := sPill.Render(" skills ") + sSub.Render(fmt.Sprintf("  %d skills · %d sources   ", n, len(m.shown)))
	switch {
	case m.searching:
		h += sViolet.Render("/ ") + sText.Render(m.query) + sViolet.Render("▌")
	case m.query != "":
		h += sViolet.Render("/ ") + sText.Render(m.query) + sDim.Render("  (esc clears)")
	default:
		h += sDim.Render("/ search")
	}
	return h
}

func (m Model) footer() string {
	if m.status != "" {
		return sCoral.Render(m.status)
	}
	if m.searching {
		return sDim.Render("type to filter · ↑↓ move · enter keep · esc clear")
	}
	return sDim.Render("↑↓/jk move · ←→/hl fold · enter or click twice: fold/edit · / search · wheel/pgup/pgdn scroll · q quit")
}

func (m Model) treeLines(w int) []string {
	bh := m.bodyH()
	var out []string
	for i := m.top; i < len(m.rows) && i < m.top+bh; i++ {
		r := m.rows[i]
		g := m.groups[r.g]
		var plain, styled string
		if r.s < 0 {
			arrow := "▸ "
			if m.open[r.g] || m.query != "" {
				arrow = "▾ "
			}
			count := fmt.Sprintf(" %d", m.shown[r.g])
			plain = arrow + "● " + g.Name + count
			styled = sDim.Render(arrow) + fg(kindColor[g.Kind]).Render("● ") + sText.Bold(true).Render(g.Name) + sDim.Render(count)
		} else {
			s := g.Skills[r.s]
			plain = "    " + s.Name + "  " + s.Desc
			desc := sDim.Render(s.Desc)
			if s.Desc == "" {
				desc = sCoral.Render("no description")
			}
			styled = "    " + sText.Render(s.Name) + "  " + desc
		}
		if i == m.cur {
			out = append(out, sSel.Render(fit(plain, w)))
		} else {
			out = append(out, styled)
		}
	}
	if len(m.rows) == 0 {
		out = append(out, sDim.Render("no skill matches "+fmt.Sprintf("%q", m.query)))
	}
	return out
}

func (m Model) previewW() int { return m.w - m.treeW() - 4 }

// rendered is the selected row's preview, rendered at the preview width.
func (m Model) rendered() []string {
	if len(m.rows) == 0 || m.previewW() < 10 {
		return nil
	}
	return strings.Split(strings.TrimRight(renderMarkdown(m.previewMD(), m.previewW()), "\n"), "\n")
}

func (m Model) previewLines() []string {
	lines := m.rendered()
	lines = lines[min(m.scroll, len(lines)):]
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = " " + l
	}
	return out
}

func (m Model) previewMD() string {
	r := m.rows[m.cur]
	g := m.groups[r.g]
	var b strings.Builder
	if r.s < 0 {
		fmt.Fprintf(&b, "# %s\n\n", g.Name)
		if g.Desc != "" {
			fmt.Fprintf(&b, "%s\n\n", g.Desc)
		} else {
			b.WriteString("*No description.*\n\n")
		}
		fmt.Fprintf(&b, "**%s** · %d skills", kindLabel[g.Kind], len(g.Skills))
		if g.URL != "" {
			fmt.Fprintf(&b, " · %s", g.URL)
		}
		b.WriteString("\n\n## Skills\n\n")
		for _, s := range g.Skills {
			fmt.Fprintf(&b, "- **%s** — %s\n", s.Name, firstSentence(s.Desc))
		}
		return b.String()
	}
	s := g.Skills[r.s]
	fmt.Fprintf(&b, "# %s\n\n", s.Name)
	if s.Desc != "" {
		fmt.Fprintf(&b, "> %s\n\n", s.Desc)
	} else {
		b.WriteString("> *No description: Claude has nothing to match this skill against.*\n\n")
	}
	fmt.Fprintf(&b, "`%s` · %s\n\n`%s`\n\n---\n\n%s", s.Invoke, g.Name, s.Path, s.Body)
	return b.String()
}

// firstSentence keeps skill lists to one line each.
func firstSentence(s string) string {
	if s == "" {
		return "*no description*"
	}
	if i := strings.Index(s, ". "); i > 0 {
		s = s[:i+1]
	}
	if r := []rune(s); len(r) > 160 {
		s = string(r[:159]) + "…"
	}
	return s
}

func fit(s string, w int) string {
	s = ansi.Truncate(s, w, "…")
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

// frame draws a rounded box with a title tab; the focused one is violet.
func frame(title string, focused bool, w, h int, body []string) []string {
	bc, tt := sBorder, sSub.Bold(true)
	if focused {
		bc, tt = sViolet, sTabOn
	}
	inner := w - 2
	t := ansi.Truncate(" "+title+" ", max(0, inner-2), "…")
	out := []string{bc.Render("╭─") + tt.Render(t) + bc.Render(strings.Repeat("─", max(0, inner-1-ansi.StringWidth(t)))+"╮")}
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(body) {
			l = body[i]
		}
		out = append(out, bc.Render("│")+fit(l, inner)+bc.Render("│"))
	}
	return append(out, bc.Render("╰"+strings.Repeat("─", max(0, inner))+"╯"))
}

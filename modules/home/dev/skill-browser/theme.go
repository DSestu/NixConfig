package main

// Charm Glow, pr-dash's palette (dev/pr-dash/internal/ui/theme.go), so the
// two TUIs look alike.

import (
	"fmt"
	"image/color"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"charm.land/lipgloss/v2"
)

var (
	cBg     = lipgloss.Color("#16121f")
	cText   = lipgloss.Color("#e8e3f5")
	cSub    = lipgloss.Color("#a49dbb")
	cDim    = lipgloss.Color("#9189a6")
	cBorder = lipgloss.Color("#3a3350")
	cPink   = lipgloss.Color("#ff5fd2")
	cViolet = lipgloss.Color("#9d7cff")
	cMint   = lipgloss.Color("#5fe3b0")
	cCoral  = lipgloss.Color("#ff6b81")
	cAmber  = lipgloss.Color("#ffcf5c")
	cSel    = lipgloss.Color("#2a2140")
)

func fg(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

var (
	sText   = fg(cText)
	sSub    = fg(cSub)
	sDim    = fg(cDim)
	sBorder = fg(cBorder)
	sViolet = fg(cViolet)
	sCoral  = fg(cCoral)
	sPill   = fg(cBg).Background(cPink).Bold(true)
	sTabOn  = fg(cBg).Background(cViolet).Bold(true)
	sSel    = lipgloss.NewStyle().Background(cSel).Foreground(cText).Bold(true)
)

// kindColor tells the sources apart in the tree.
var kindColor = map[string]color.Color{"plugin": cPink, "repo": cViolet, "local": cMint, "synced": cAmber}

var kindLabel = map[string]string{
	"plugin": "Claude Code plugin",
	"repo":   "pinned skill repo",
	"local":  "local skills",
	"synced": "claude.ai sync",
}

func glamourStyle() ansi.StyleConfig {
	s := styles.DarkStyleConfig
	str := func(v string) *string { return &v }
	zero := uint(0)
	s.Document.Margin = &zero
	s.Document.BlockPrefix, s.Document.BlockSuffix = "", ""
	s.Document.Color = str("#e8e3f5")
	s.Heading.Color = str("#ff5fd2")
	s.H1.Color, s.H1.BackgroundColor = str("#16121f"), str("#9d7cff")
	s.H2.Prefix, s.H3.Prefix, s.H4.Prefix, s.H5.Prefix, s.H6.Prefix = "", "", "", "", ""
	s.H3.Color, s.H4.Color, s.H5.Color, s.H6.Color = str("#9d7cff"), str("#a49dbb"), str("#a49dbb"), str("#9189a6")
	s.Link.Color = str("#9189a6")
	s.LinkText.Color = str("#9d7cff")
	s.Code.Color, s.Code.BackgroundColor = str("#ff5fd2"), str("#2a2140")
	s.CodeBlock.Margin = &zero
	s.CodeBlock.Color = str("#a49dbb")
	s.HorizontalRule.Color = str("#3a3350")
	s.BlockQuote.Color = str("#a49dbb")
	s.Item.Color = str("#ff5fd2")
	s.Enumeration.Color = str("#ff5fd2")
	return s
}

// mdCache holds rendered markdown by width and source; glamour is too slow
// to run on every frame.
var mdCache = map[string]string{}

func renderMarkdown(md string, w int) string {
	key := fmt.Sprintf("%d\x00%s", w, md)
	if s, ok := mdCache[key]; ok {
		return s
	}
	out := md
	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(glamourStyle()),
		glamour.WithWordWrap(w),
		glamour.WithEmoji(),
		glamour.WithChromaFormatter("terminal16m"),
	)
	if err == nil {
		if s, err := r.Render(md); err == nil {
			out = s
		}
	}
	mdCache[key] = out
	return out
}

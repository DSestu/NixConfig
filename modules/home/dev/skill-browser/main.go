// skills: browse every Claude Code skill, grouped by the plugin or repo it
// comes from, with SKILL.md rendered as markdown.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
)

func main() {
	list := flag.Bool("list", false, "print the catalog as text and exit")
	flag.Parse()
	home, _ := os.UserHomeDir()
	gs, err := Load(home)
	if err != nil {
		fmt.Fprintln(os.Stderr, "skills:", err)
		os.Exit(1)
	}
	if *list {
		for _, g := range gs {
			fmt.Printf("%s (%s, %d) %s\n", g.Name, g.Kind, len(g.Skills), g.Desc)
			for _, s := range g.Skills {
				fmt.Printf("  %-40s %s\n", s.Invoke, firstSentence(s.Desc))
			}
		}
		return
	}
	if _, err := tea.NewProgram(NewModel(gs)).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

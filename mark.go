package main

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// mark is Rexie, Rex's own mascot, drawn in cells: '#' ink, 'o' the terracotta
// eye, '.' empty. It was traced from the Rex app icon and then tidied by hand:
// four round nubs of crest, the domed snout, a tall eye and the mouth slit.
// design/build_icons.py reads this grid for the SVG and PNG icons, so this is
// the one copy. The eye must sit on whole characters (even row pairs);
// mark_test.go checks that.
var mark = []string{
	".....#...####...",
	"....###.#######.",
	"..#.############",
	".###############",
	".###############",
	"################",
	"#####oo#########",
	"#####oo#########",
	"#####oo#########",
	".####oo########.",
	".#############..",
	"############....",
	"######..........",
	".#########......",
	"..########......",
	"....#####.......",
}

// markLines draws the mark in half blocks, two cells to a character. A sleepy
// mark has its eye nearly shut: every eye row but the last is lid, in ink. It
// shows where there is nothing to read, with a z drifting off its head.
func markLines(sleepy bool) []string {
	lid := -1
	if sleepy {
		for y, row := range mark {
			if strings.Contains(row, "o") {
				lid = y
			}
		}
	}
	color := func(y, x int) lipgloss.TerminalColor {
		switch c := mark[y][x]; {
		case c == 'o' && y >= lid:
			return cAccent
		case c == '.':
			return nil
		}
		return cText
	}
	var out []string
	for y := 0; y < len(mark); y += 2 {
		var b strings.Builder
		for x := range mark[y] {
			top, bot := color(y, x), color(y+1, x)
			switch {
			case top == nil && bot == nil:
				b.WriteByte(' ')
			case top == nil:
				b.WriteString(paint(bot, "▄"))
			case bot == nil:
				b.WriteString(paint(top, "▀"))
			case top == bot:
				b.WriteString(paint(top, "█"))
			default:
				b.WriteString(fg(top, bot).Render("▀"))
			}
		}
		out = append(out, b.String())
	}
	if sleepy {
		out[0] += spaces(2) + paint(cDim, "z")
		for i := 1; i < len(out); i++ {
			out[i] += spaces(3)
		}
	}
	return out
}

// signature is the mark with the name and version beside it, for the help card
// and --version.
func signature() string {
	name := bold(cText, appName) + "\n" + paint(cMuted, version)
	return lipgloss.JoinHorizontal(lipgloss.Center, strings.Join(markLines(false), "\n"), "   ", name)
}

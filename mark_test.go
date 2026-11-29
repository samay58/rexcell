package main

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// A half-block character holds one color, so the eye must fill whole characters
// and the grid must have an even number of equal rows.
func TestMarkShape(t *testing.T) {
	if len(mark)%2 != 0 {
		t.Fatalf("mark has %d rows, want an even count", len(mark))
	}
	for y, row := range mark {
		if len(row) != len(mark[0]) {
			t.Fatalf("row %d is %d wide, want %d", y, len(row), len(mark[0]))
		}
		for x := range row {
			if row[x] != 'o' {
				continue
			}
			pair := mark[y^1][x]
			if pair != 'o' {
				t.Errorf("eye at %d,%d shares a character with %q", x, y, pair)
			}
		}
	}
}

// Empty states center the art by its first line, so every line must be one width.
func TestMarkLinesShareAWidth(t *testing.T) {
	for _, sleepy := range []bool{false, true} {
		lines := markLines(sleepy)
		for i, l := range lines {
			if lipgloss.Width(l) != lipgloss.Width(lines[0]) {
				t.Errorf("sleepy %v: line %d is %d wide, line 0 is %d", sleepy, i, lipgloss.Width(l), lipgloss.Width(lines[0]))
			}
		}
	}
}

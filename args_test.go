package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestParseArgs(t *testing.T) {
	good := map[string]options{
		"data.csv":          {path: "data.csv"},
		"+120 data.csv":     {path: "data.csv", row: 120},
		"data.csv +":        {path: "data.csv", row: -1},
		"-c price data.csv": {path: "data.csv", col: "price"},
		"data.csv -cprice":  {path: "data.csv", col: "price"},
		"-d ; data.csv":     {path: "data.csv", sep: ';'},
		"-d=| data.csv":     {path: "data.csv", sep: '|'},
		"-d tab -":          {path: "-", sep: '\t'},
		"--help":            {help: true},
		"-v":                {version: true},
		"":                  {},
	}
	for in, want := range good {
		got, err := parseArgs(strings.Fields(in))
		if err != nil || got != want {
			t.Errorf("parseArgs(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"-x data.csv", "a.csv b.csv", "+0 a.csv", "+ten a.csv", "-d", "-d ab a.csv", `-d " a.csv`, "-c"} {
		if _, err := parseArgs(strings.Fields(in)); err == nil {
			t.Errorf("parseArgs(%q) should fail", in)
		}
	}
}

func TestForcedSeparatorBeatsTheGuess(t *testing.T) {
	// Semicolons with comma decimals: the guess sees commas too, -d settles it.
	p := filepath.Join(t.TempDir(), "eu.csv")
	os.WriteFile(p, []byte("name;price\nkaas;3,50\nbrood;2,10\n"), 0o644)
	forcedSep = ';'
	defer func() { forcedSep = 0 }()
	tb, err := load(p)
	if err != nil || len(tb.cols) != 2 || tb.rows[0][1] != "3,50" {
		t.Fatalf("load with -d ; = %v, %v", tb, err)
	}
}

func colModel() *model {
	tb := &table{cols: []column{{name: "id"}, {name: "Order Date"}, {name: "customer"}, {name: "customer_id"}, {name: "total"}}}
	for i := 0; i < 50; i++ {
		tb.rows = append(tb.rows, []string{"x", "", "", "", ""})
	}
	m := &model{w: 80, h: 20}
	m.setTable(tb)
	return m
}

func TestFindColPrefersExactThenPrefixThenContains(t *testing.T) {
	cols := colModel().t.cols
	for q, want := range map[string]int{"customer": 2, "CUSTOMER_": 3, "order": 1, "date": 1, "tot": 4, "2": 1, "nope": -1, "": -1} {
		if got := findCol(cols, q); got != want {
			t.Errorf("findCol(%q) = %d, want %d", q, got, want)
		}
	}
}

func keys(m *model, s string) {
	for _, r := range s {
		k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
		switch r {
		case '\r':
			k = tea.KeyMsg{Type: tea.KeyEnter}
		case '\x1b':
			k = tea.KeyMsg{Type: tea.KeyEsc}
		case '\t':
			k = tea.KeyMsg{Type: tea.KeyTab}
		}
		m.update(k)
	}
}

func TestJumpPromptMovesLiveAndEscGoesBack(t *testing.T) {
	m := colModel()
	keys(m, ":tot")
	if m.col != 4 || !m.jumping {
		t.Fatalf("live column jump: col %d, jumping %v", m.col, m.jumping)
	}
	keys(m, "\x1b")
	if m.col != 0 || m.jumping {
		t.Fatalf("esc should go back: col %d", m.col)
	}
	keys(m, ":40\r")
	if m.view[m.row] != 39 || m.jumping {
		t.Fatalf(":40 landed on file row %d", m.view[m.row]+1)
	}
	keys(m, ":zzz\r")
	if m.view[m.row] != 39 || m.flash != "No column called zzz" {
		t.Fatalf("a miss should stay put and say so: row %d, flash %q", m.view[m.row]+1, m.flash)
	}
}

func TestGotoRowFollowsSortAndFilter(t *testing.T) {
	m := testModel("a,10", "b,", "c,2", "d,1")
	m.sortCol, m.sortDir = 1, 1
	m.refresh(false)
	if msg := m.gotoRow(3); msg != "" || m.t.rows[m.view[m.row]][0] != "c" {
		t.Errorf("row 3 in a sorted view: %q, on %s", msg, m.t.rows[m.view[m.row]][0])
	}
	m.query = "a"
	m.refresh(false)
	if msg := m.gotoRow(3); msg != "Row 3 is hidden by the filter" {
		t.Errorf("filtered out: %q", msg)
	}
	if msg := m.gotoRow(9); msg != "The file has 4 rows" {
		t.Errorf("past the end: %q", msg)
	}
}

// Several names can hold what you typed. The prompt starts on the best one and
// tab steps through the rest, so the median is reachable from :h100e.
func TestJumpTabCyclesMatchingColumns(t *testing.T) {
	m := colModel()
	m.t.cols = []column{{name: "Name"}, {name: "Compute estimate in H100e (median)"}, {name: "H100e (5th percentile)"}, {name: "H100e (95th percentile)"}}
	if got := colMatches(m.t.cols, "h100e"); len(got) != 3 || got[0] != 2 || got[1] != 3 || got[2] != 1 {
		t.Fatalf("colMatches = %v, want [2 3 1]", got)
	}
	keys(m, ":h100e")
	if m.col != 2 {
		t.Fatalf("first match: col %d", m.col)
	}
	keys(m, "\t\t")
	if m.col != 1 {
		t.Fatalf("two tabs should reach the median: col %d", m.col)
	}
	keys(m, "\t")
	if m.col != 2 {
		t.Fatalf("tab wraps to the first: col %d", m.col)
	}
	keys(m, "\t\t\r")
	if m.col != 1 || m.jumping {
		t.Fatalf("enter keeps the pick: col %d, jumping %v", m.col, m.jumping)
	}
}

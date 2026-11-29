package main

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestCleanStopsEscapeCodes(t *testing.T) {
	cases := map[string]string{
		"plain":          "plain",
		"a\nb":           "a ↵ b",
		"a\r\nb":         "a ↵ b",
		"a\tb":           "a b",
		"x\x1b[31mred":   "x�[31mred",
		"bell\x07":       "bell�",
		"c1\u009bq":      "c1�q",
		"£12 and © kept": "£12 and © kept",
	}
	for in, want := range cases {
		if got := clean(in); got != want {
			t.Errorf("clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func testModel(rows ...string) *model {
	tb := &table{header: []string{"name", "n"}, cols: []column{{name: "name"}, {name: "n", typ: tNumber}}}
	for _, r := range rows {
		tb.rows = append(tb.rows, strings.Split(r, ","))
	}
	m := &model{w: 80, h: 30}
	m.setTable(tb)
	return m
}

func names(m *model) []string {
	var out []string
	for _, ri := range m.view {
		out = append(out, m.t.rows[ri][0])
	}
	return out
}

func TestSortKeepsBlanksLastAndNumbersInOrder(t *testing.T) {
	m := testModel("a,10", "b,", "c,2", "d,1", "e,x")
	m.sortCol, m.sortDir = 1, 1
	m.refresh(false)
	// Numbers first in order, then text, and the blank last either way.
	if got, want := names(m), []string{"d", "c", "a", "e", "b"}; !slices.Equal(got, want) {
		t.Errorf("ascending: got %v, want %v", got, want)
	}
	m.sortDir = 2
	m.refresh(false)
	if got, want := names(m), []string{"a", "c", "d", "e", "b"}; !slices.Equal(got, want) {
		t.Errorf("descending: got %v, want %v", got, want)
	}
}

func TestNarrowingMatchesAFullScan(t *testing.T) {
	m := testModel("brooklyn,3", "bronx,1", "boston,2", "Brno,4", "queens,5")
	m.sortCol, m.sortDir = 1, 2
	m.refresh(false) // as pressing s does
	// Each step either types a letter (narrowing the view in place) or deletes
	// one (filtering the cached sort again); both must match a fresh scan.
	prev := ""
	for _, q := range []string{"b", "br", "bro", "broo", "bro", "brO", "", "Br", "Brn", "b"} {
		m.query = q
		m.refresh(len(q) > len(prev) && strings.HasPrefix(q, prev))
		prev = q
		got := names(m)
		fresh := testModel("brooklyn,3", "bronx,1", "boston,2", "Brno,4", "queens,5")
		fresh.sortCol, fresh.sortDir, fresh.query = 1, 2, q
		fresh.refresh(false)
		if want := names(fresh); !slices.Equal(got, want) {
			t.Errorf("query %q: typed %v, fresh %v", q, got, want)
		}
	}
}

// Each word of the filter can match a different cell, and all must match.
func TestFilterNeedsEveryWord(t *testing.T) {
	rows := []string{"nvidia q3 2025,1", "nvidia q4 2025,2", "amd q3 2025,3", "nvidia,2025"}
	m := testModel(rows...)
	prev := ""
	for _, c := range []struct {
		q    string
		want []string
	}{
		{"nvidia", []string{"nvidia q3 2025", "nvidia q4 2025", "nvidia"}},
		{"nvidia ", []string{"nvidia q3 2025", "nvidia q4 2025", "nvidia"}},
		{"nvidia q3 2025", []string{"nvidia q3 2025"}},
		{"nvidia 2025", []string{"nvidia q3 2025", "nvidia q4 2025", "nvidia"}}, // 2025 from the n column
		{"q3 nvidia", []string{"nvidia q3 2025"}},
		{"intel q3", nil},
	} {
		m.query = c.q
		m.refresh(len(c.q) > len(prev) && strings.HasPrefix(c.q, prev))
		prev = c.q
		if got := names(m); !slices.Equal(got, c.want) {
			t.Errorf("%q: got %v, want %v", c.q, got, c.want)
		}
	}
}

// Twin names keep the end that tells them apart.
func TestCutNameKeepsTheEnd(t *testing.T) {
	for _, c := range []struct {
		in   string
		w    int
		want string
	}{
		{"Number of Units", 24, "Number of Units"},
		{"Number of Units (5th percentile)", 24, "Number…(5th percentile)"},
		{"Number of Units (95th percentile)", 24, "Number…(95th percentile)"},
		{"Compute estimate in H100e (median)", 24, "Compute…H100e (median)"},
		{"Total TDP (W) (95th percentile)", 24, "Total…(95th percentile)"},
		{"https://example.com/a/very/long/path", 16, "https://…ng/path"},
		{"abcdefghij", 6, "abcde…"},
	} {
		got := cutName(c.in, c.w)
		if got != c.want || textWidth(got) > c.w {
			t.Errorf("cutName(%q, %d) = %q, want %q", c.in, c.w, got, c.want)
		}
	}
}

func TestTypedDropsControlCharacters(t *testing.T) {
	if got := typed([]rune("a\tb\nc\x1b[2Jd")); got != "a b c[2Jd" {
		t.Errorf("typed = %q", got)
	}
}

func TestMostCommonKeepsTheTopK(t *testing.T) {
	counts := map[string]int{"a": 5, "b": 3, "c": 3, "d": 1, "e": 1, "f\x1b": 4}
	got, once := mostCommon(counts, 3, 1)
	want := []kv{{"a", 5}, {"f�", 4}, {"b", 3}}
	if !slices.Equal(got, want) || once != 0 {
		t.Errorf("mostCommon = %v, %d, want %v, 0", got, once, want)
	}
}

// A wide column hides values seen once and counts them instead.
func TestMostCommonSkipsSinglesOnWideColumns(t *testing.T) {
	tb := &table{header: []string{"n"}, cols: []column{{name: "n", typ: tNumber}}}
	for i := range topK + 10 {
		tb.rows = append(tb.rows, []string{strconv.Itoa(i)})
	}
	tb.rows = append(tb.rows, []string{"7"})
	view := make([]int, len(tb.rows))
	for i := range view {
		view[i] = i
	}
	s := computeStats(tb, view, 0)
	if !slices.Equal(s.top, []kv{{"7", 2}}) || s.once != topK+9 {
		t.Errorf("top = %v, once = %d", s.top, s.once)
	}
	got, once := mostCommon(map[string]int{"x": 1, "y": 1}, 5, 2)
	if got != nil || once != 2 {
		t.Errorf("all singles: %v, %d", got, once)
	}
}

func TestOutlierCutUsesSpread(t *testing.T) {
	tb := &table{header: []string{"n"}, cols: []column{{name: "n", typ: tNumber}}}
	add := func(vs ...string) {
		tb.rows = nil
		for _, v := range vs {
			tb.rows = append(tb.rows, []string{v})
		}
	}
	all := func() []int {
		v := make([]int, len(tb.rows))
		for i := range v {
			v[i] = i
		}
		return v
	}
	add("-19", "-18", "-15", "-12", "-10")
	if s := computeStats(tb, all(), 0); s.clipped || s.hi != -10 {
		t.Errorf("negatives: clipped %v hi %v, want no cut at -10", s.clipped, s.hi)
	}
	var vs []string
	for i := range 200 {
		vs = append(vs, strconv.Itoa(i%10))
	}
	add(append(vs, "100000")...)
	if s := computeStats(tb, all(), 0); !s.clipped || s.hi != 9 {
		t.Errorf("outlier: clipped %v hi %v, want a cut at 9", s.clipped, s.hi)
	}
}

func TestColumnViewInATinyPane(t *testing.T) {
	m := testModel("a,1", "b,2", "c,3")
	m.col = 1
	m.openStats()
	for _, w := range []int{1, 2, 3, 6} {
		m.w, m.h = w, 8
		_ = m.View() // must not panic
	}
}

// Evenly spread values fill every bin equally, the last one included.
func TestHistogramIsEvenForUniformValues(t *testing.T) {
	s := colStats{}
	for i := range 1000 {
		s.nums = append(s.nums, float64(i))
	}
	s.hi = 999
	bins := s.histogram(10)
	for i, n := range bins {
		if n < 99 || n > 101 {
			t.Errorf("bin %d holds %d, want about 100: %v", i, n, bins)
			break
		}
	}
}

// wideModel is 30 columns of 9-digit numbers after a name column, in a pane w wide.
func wideModel(w int) *model {
	tb := &table{}
	tb.cols = append(tb.cols, column{name: "name", width: 14})
	rec := []string{"Q3 2026 - B300"}
	for i := range 30 {
		tb.cols = append(tb.cols, column{name: "n" + strconv.Itoa(i), typ: tNumber, width: 9})
		rec = append(rec, "123456789")
	}
	tb.rows = [][]string{rec, rec}
	m := &model{}
	m.setTable(tb)
	m.update(tea.WindowSizeMsg{Width: w, Height: 20})
	return m
}

// A pane that widens while scrolled to the far right fills the new room from the left.
func TestWiderPaneFillsFromTheLeft(t *testing.T) {
	m := wideModel(100)
	m.tableKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'$'}})
	m.update(tea.WindowSizeMsg{Width: 200, Height: 20})
	vc := m.visibleCols()
	if last := vc[len(vc)-1]; last.c != len(m.t.cols)-1 || last.partial {
		t.Fatalf("the last column should still show whole, got %+v", vc)
	}
	used := 0
	for _, sp := range vc {
		used += sp.w + m.gap()
	}
	if free := m.tableWidth() - used; free > 9+m.gap() {
		t.Errorf("%d cells left empty, room for another column", free)
	}
}

// Past the first column, the first column stays pinned at the left, with every
// other column still reachable and the cursor's column whole.
func TestFirstColumnStaysPinned(t *testing.T) {
	m := wideModel(100)
	for range 25 {
		m.tableKey(tea.KeyMsg{Type: tea.KeyRight})
		vc := m.visibleCols()
		if m.left > 0 && (!vc[0].pinned || vc[0].c != 0 || !strings.Contains(m.rowLine(0, vc), "Q3 2026 - B300")) {
			t.Fatalf("col %d: first span %+v, want column 0 pinned", m.col, vc[0])
		}
		if !slices.ContainsFunc(vc, func(s span) bool { return s.c == m.col && !s.partial }) {
			t.Fatalf("col %d isn't whole on screen: %+v", m.col, vc)
		}
		if c := m.colAt(m.margin() + m.gutterW() + m.gap()); c != 0 {
			t.Fatalf("a click on the pinned column picked %d", c)
		}
	}
	if m.left == 0 {
		t.Fatal("never scrolled, so the pin was never tested")
	}
	m.tableKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'0'}})
	if vc := m.visibleCols(); vc[0].pinned || m.left != 0 {
		t.Errorf("back at column 0 nothing is pinned: left %d, %+v", m.left, vc)
	}
	// A narrow pane has no room to pin and shows only the scrolled columns.
	n := wideModel(50)
	n.tableKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'$'}})
	if vc := n.visibleCols(); vc[0].pinned {
		t.Errorf("pinned in a 50-wide pane: %+v", vc)
	}
}

// A number with separators drops them while a filter word sits inside it.
func TestFilterMatchShowsInGroupedNumbers(t *testing.T) {
	m := testModel("a,2545512000")
	m.t.cols[1].group = true
	if got := ansi.Strip(m.cell("2545512000", 1, 14, false, none)); strings.TrimSpace(got) != "2,545,512,000" {
		t.Errorf("no filter: %q", got)
	}
	m.query = "2545"
	if got := ansi.Strip(m.cell("2545512000", 1, 14, false, none)); strings.TrimSpace(got) != "2545512000" {
		t.Errorf("filtered on 2545: %q", got)
	}
}

// The first s puts the biggest number on top; text starts from A.
func TestFirstSortIsBiggestFirstForNumbers(t *testing.T) {
	m := testModel("a,10", "c,2", "b,30")
	press := func() { m.tableKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}}) }
	m.col = 1
	for _, want := range [][]string{{"b", "a", "c"}, {"c", "a", "b"}, {"a", "c", "b"}} {
		press()
		if got := names(m); !slices.Equal(got, want) {
			t.Errorf("number column, sort %d: got %v, want %v", m.sortDir, got, want)
		}
	}
	m.col = 0
	press()
	if got := names(m); !slices.Equal(got, []string{"a", "b", "c"}) || m.sortLabel() != "Sorted by name, A to Z" {
		t.Errorf("text column: got %v, %q", got, m.sortLabel())
	}
}

// The status line gives the file's row, matching the gutter, and the column's name.
func TestStatusNamesRowAndColumn(t *testing.T) {
	m := testModel("a,10", "c,2", "b,30")
	m.col = 1
	if got := ansi.Strip(m.where(m.col, "")); got != "row 1 of 3  ·  n" {
		t.Errorf("file order: %q", got)
	}
	m.tableKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	m.row = 1
	if got := ansi.Strip(m.where(m.col, "")); got != "row 1  ·  2 of 3  ·  n" {
		t.Errorf("sorted: %q", got)
	}
}

// A web address links to its whole self, in a cut cell and on every wrapped line.
func TestURLsLinkWhole(t *testing.T) {
	url := "https://docs.google.com/document/d/1LmVwqNAxL33wipBo7boVf5TRJusubmiLmACy2m0E2ew/edit?usp=sharing"
	m := testModel("a,1")
	m.t.rows[0][0] = url
	if got := m.cell(url, 0, 16, false, none); !strings.Contains(got, ansi.SetHyperlink(url)) {
		t.Errorf("cut cell lost its link: %q", got)
	}
	m.w, m.h, m.mode = 80, 20, mRecord
	if n := strings.Count(m.View(), ansi.SetHyperlink(url)); n < 2 {
		t.Errorf("wrapped address has %d linked lines, want 2 or more", n)
	}
	// An address inside a note links too, without the full stop after it.
	note := "Cambricon methodology: " + url + "."
	m.t.rows[0][0] = note
	if n := strings.Count(m.View(), ansi.SetHyperlink(url)); n < 2 {
		t.Errorf("wrapped address in a note has %d linked lines, want 2 or more", n)
	}
	for _, v := range []string{"see methodology", "https://a b", "https://x\x1b]8;;evil\x07"} {
		if got := link(v, "t"); got != "t" {
			t.Errorf("link(%q) = %q, want plain text", v, got)
		}
	}
}

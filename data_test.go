package main

import (
	"math"
	"slices"
	"strconv"
	"testing"

	"github.com/lucasb-eyer/go-colorful"
)

func TestSniff(t *testing.T) {
	cases := []struct {
		name, path, data string
		want             rune
	}{
		{"comma", "a.csv", "a,b,c\n1,2,3\n4,5,6\n", ','},
		{"tab by extension", "a.tsv", "a,b\tc\n", '\t'},
		{"tab by content", "a.txt", "a\tb\tc\n1\t2\t3\n", '\t'},
		{"semicolon", "a.csv", "a;b;c\n1;2;3\n", ';'},
		{"pipe", "a.txt", "a|b\n1|2\n", '|'},
		{"commas inside quotes don't count", "a.csv", "\"x, y\";b\n\"1, 2\";3\n", ';'},
	}
	for _, c := range cases {
		if got := sniff([]byte(c.data), c.path); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestParseNum(t *testing.T) {
	ok := map[string]float64{
		"42": 42, "-3.5": -3.5, "1,234,567": 1234567, "$1,200": 1200,
		"(250)": -250, "12%": 12, " 7 ": 7, "1e3": 1000, "€9": 9,
	}
	for in, want := range ok {
		if got, good := parseNum(in); !good || got != want {
			t.Errorf("parseNum(%q) = %v, %v; want %v", in, got, good, want)
		}
	}
	for _, in := range []string{"", "abc", "NaN", "Inf", "12abc", "2026-01-05"} {
		if _, good := parseNum(in); good {
			t.Errorf("parseNum(%q) should fail", in)
		}
	}
}

func TestClassify(t *testing.T) {
	tb := &table{
		header: []string{"n", "d", "b", "t", "e", "a-very-long-header-name-indeed"},
		rows: [][]string{
			{"1", "2026-01-05", "yes", "apple", "", "x"},
			{"2,000", "2026-02-01T10:00:00Z", "no", "pear", " ", "y"},
			{"n/a", "1/2/26", "true", "3", "", "z"},
		},
	}
	tb.cols = make([]column, len(tb.header))
	want := []colType{tNumber, tDate, tBool, tText, tBlank, tText}
	for c := range tb.cols {
		classify(tb, c)
		if tb.cols[c].typ != want[c] {
			t.Errorf("column %s: got %v, want %v", tb.header[c], tb.cols[c].typ, want[c])
		}
	}
	// A long header shortens to its floor, not to its one-letter data.
	if w := tb.cols[5].width; w != maxHeaderWidth {
		t.Errorf("long header width %d, want %d", w, maxHeaderWidth)
	}
}

func TestFormatNum(t *testing.T) {
	cases := map[float64]string{
		0: "0", 7: "7", 1234: "1,234", -1234567.5: "-1,234,567.5", 3.14159: "3.14",
		0.5: "0.5", 0.12345: "0.1235", 1e16: "1e+16", 0.00001: "1e-05", 999.999: "1,000",
	}
	for in, want := range cases {
		if got := formatNum(in); got != want {
			t.Errorf("formatNum(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestSkipNotes(t *testing.T) {
	cases := map[string]string{
		"# note\n## more\na,b\n1,2\n": "a,b\n1,2\n",
		"#,name\n1,x\n":               "#,name\n1,x\n", // a column called "#" stays
		"a,b\n# not a note\n":         "a,b\n# not a note\n",
	}
	for in, want := range cases {
		if got := string(skipNotes([]byte(in))); got != want {
			t.Errorf("skipNotes(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestKeepTail(t *testing.T) {
	cases := []struct {
		in   string
		w    int
		want string
	}{
		{"short", 10, "short"},
		{"a/b/c/file.csv", 9, "…file.csv"},
		{"~/日本/表.csv", 8, "…/表.csv"},
		{"~/日本/表.csv", 6, "… .csv"}, // half a wide character leaves a space
		{"abc", 1, ""},
	}
	for _, c := range cases {
		if got := keepTail(c.in, c.w); got != c.want {
			t.Errorf("keepTail(%q, %d) = %q, want %q", c.in, c.w, got, c.want)
		}
	}
}

func TestReachMeetsContrast(t *testing.T) {
	themes := [][2]string{{"#1d1f21", "#c5c8c6"}, {"#fafafa", "#383a42"}, {"#002b36", "#839496"}}
	for _, th := range themes {
		bg, _ := colorful.Hex(th[0])
		fg, _ := colorful.Hex(th[1])
		for _, target := range []float64{3, 4.5} {
			mix := bg.BlendLab(fg, reach(bg, fg, 0.3, target)).Clamped()
			// The text itself may be below target on a low-contrast theme; then the grey is the text.
			if got := contrast(mix, bg); got < min(target, contrast(fg, bg))-0.01 {
				t.Errorf("%s on %s: %.2f:1, want %.1f:1", th[1], th[0], got, target)
			}
		}
	}
}

func TestVisibleColsFillsLeftoverWithText(t *testing.T) {
	m := &model{w: 60, h: 20, t: &table{
		rows: make([][]string, 9),
		cols: []column{{name: "a", typ: tText, width: 20}, {name: "b", typ: tText, width: 30}, {name: "n", typ: tNumber, width: 30}},
	}}
	vc := m.visibleCols()
	if len(vc) != 2 || !vc[1].partial || vc[1].w < minPartial {
		t.Fatalf("want a full column then a cut-short text column, got %+v", vc)
	}
	m.left = 1
	if vc := m.visibleCols(); len(vc) != 1 {
		t.Fatalf("a number column must never be cut short, got %+v", vc)
	}
}

func TestGroupDigits(t *testing.T) {
	cases := map[string]string{
		"2545512000": "2,545,512,000", "66885.0": "66,885.0", "-1234567.25": "-1,234,567.25",
		"999": "999", "1234": "1,234", "00412": "00412", "$1200": "$1200", "1,200": "1,200",
		"1.2.3": "1.2.3", "12e5": "12e5", "": "",
	}
	for in, want := range cases {
		if got := groupDigits(in); got != want {
			t.Errorf("groupDigits(%q) = %q, want %q", in, got, want)
		}
		if got := textWidth(in) + commas(in); got != textWidth(groupDigits(in)) {
			t.Errorf("commas(%q) is off: %d", in, got)
		}
	}
}

// Years, zips and IDs keep their digits; amounts get separators and room for them.
func TestWhichNumbersGetSeparators(t *testing.T) {
	tb := &table{
		header: []string{"Cost Estimate (USD)", "Year", "zip", "userId", "Width", "Founded", "ZIP_CODE"},
		rows: [][]string{
			{"2545512000", "2024", "11211", "123456", "1920", "1998", "11211"},
			{"0", "2025", "10001", "123457", "2560", "2011", "10001"},
		},
	}
	tb.cols = make([]column, len(tb.header))
	want := []bool{true, false, false, false, true, false, false}
	for c := range tb.cols {
		tb.cols[c].name = tb.header[c]
		classify(tb, c)
		if tb.cols[c].group != want[c] {
			t.Errorf("%s: group %v, want %v", tb.header[c], tb.cols[c].group, want[c])
		}
	}
	if w := tb.cols[0].width; w != len("Cost Estimate (USD)") {
		t.Errorf("cost width %d", w)
	}
	tb.header[0], tb.rows[0][0] = "Cost", "61262143000"
	classify(tb, 0)
	if w := tb.cols[0].width; w != len("61,262,143,000") {
		t.Errorf("cost width %d, want room for the separators", w)
	}
}

// A text column filled in on few rows takes about its name's width, not its longest value's.
func TestSparseTextColumnStaysNarrow(t *testing.T) {
	tb := &table{header: []string{"Source / Link", "Notes"}}
	for i := range 20 {
		link, note := "", "short"
		if i == 3 {
			link = "https://docs.google.com/spreadsheets/d/1a2b3c4d5e6f7g8h9i0j"
		}
		if i == 4 {
			note = "a note that runs well past the widest a column may be"
		}
		tb.rows = append(tb.rows, []string{link, note})
	}
	tb.cols = make([]column, 2)
	for c := range tb.cols {
		classify(tb, c)
	}
	if w := tb.cols[0].width; w != sparseWidth {
		t.Errorf("sparse link column width %d, want %d", w, sparseWidth)
	}
	if w := tb.cols[1].width; w != maxColWidth {
		t.Errorf("full notes column width %d, want %d", w, maxColWidth)
	}
}

func statsOf(vals ...string) colStats {
	tb := &table{header: []string{"n"}, cols: []column{{name: "n", typ: tNumber}}}
	view := make([]int, len(vals))
	for i, v := range vals {
		tb.rows = append(tb.rows, []string{v})
		view[i] = i
	}
	return computeStats(tb, view, 0)
}

// Ties of a few rows each say nothing; a value that fills much of the column does.
func TestMostlyDistinct(t *testing.T) {
	var vals []string
	for i := range 170 {
		vals = append(vals, strconv.Itoa(i))
	}
	if s := statsOf(append(vals, "1", "2", "3", "1", "2", "3")...); !s.mostlyDistinct() {
		t.Errorf("170 distinct values with a few repeats should skip the list, top %v", s.top[:3])
	}
	zeros := append(vals[:150:150], slices.Repeat([]string{"0"}, 16)...)
	if s := statsOf(zeros...); s.mostlyDistinct() {
		t.Error("16 zeros in 166 rows is worth listing")
	}
	if s := statsOf("a", "b", "c", "a"); s.mostlyDistinct() {
		t.Error("a small column keeps its list")
	}
}

// A spread over three orders of magnitude, bunched at the bottom, gets a log scale.
func TestLogScaleForWideSpreads(t *testing.T) {
	var vals []string
	for i := range 200 {
		vals = append(vals, strconv.Itoa(int(100*math.Pow(1.06, float64(i))))) // 100 to about 10 million
	}
	s := statsOf(vals...)
	if !s.log {
		t.Fatal("want a log scale")
	}
	bins := s.histogram(40)
	busy := 0
	for _, n := range bins {
		if n > 0 {
			busy++
		}
	}
	if busy < 20 {
		t.Errorf("log bars should spread out, only %d of 40 hold values: %v", busy, bins)
	}
	if statsOf("0", "5", "50000").log || statsOf("10", "20", "30").log {
		t.Error("zeros, or a narrow range, keep even bars")
	}
}

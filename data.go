package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/mattn/go-runewidth"
)

type colType int

const (
	tText colType = iota
	tNumber
	tDate
	tBool
	tBlank
)

func (c colType) String() string {
	switch c {
	case tNumber:
		return "number"
	case tDate:
		return "date"
	case tBool:
		return "yes / no"
	case tBlank:
		return "empty"
	}
	return "text"
}

type column struct {
	name  string
	typ   colType
	width int
	group bool // show big numbers with thousands separators
}

type table struct {
	path    string
	name    string
	size    int64
	header  []string
	rows    [][]string
	cols    []column
	skipped int
}

// forcedSep is the separator from -d. When set it replaces the guess for every
// file opened, the picker's included.
var forcedSep rune

const (
	maxColWidth = 32
	// 24 holds "Number…(95th percentile)": the start of a name and the end that
	// tells its twin apart. 18 cut both twins to the same thing.
	maxHeaderWidth = 24
	// sparseWidth is the most a mostly empty text column takes, unless its name is longer.
	sparseWidth = 16
)

func load(path string) (*table, error) {
	var data []byte
	var err error
	t := &table{path: path, name: clean(filepath.Base(path))}
	if path == "-" {
		t.name = "stdin"
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	t.size = int64(len(data))
	data = skipNotes(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("%s is empty", t.name)
	}

	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = forcedSep
	if r.Comma == 0 {
		r.Comma = sniff(data, path)
	}
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	var records [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) && rec == nil {
				t.skipped++
				continue
			}
			if rec == nil {
				return nil, err
			}
		}
		records = append(records, rec)
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("%s has no rows", t.name)
	}

	n := 0
	for _, rec := range records {
		n = max(n, len(rec))
	}
	for i, rec := range records {
		for len(rec) < n {
			rec = append(rec, "")
		}
		records[i] = rec
	}
	t.header = records[0]
	for i, h := range t.header {
		if strings.TrimSpace(h) == "" {
			t.header[i] = fmt.Sprintf("column %d", i+1)
		}
	}
	t.rows = records[1:]
	t.cols = make([]column, n)
	// Columns are typed independently, so a big file uses every core.
	var wg sync.WaitGroup
	for c := range t.cols {
		t.cols[c].name = clean(t.header[c])
		wg.Go(func() { classify(t, c) })
	}
	wg.Wait()
	return t, nil
}

// skipNotes drops "#" comment lines at the top of a file. A line that holds a
// comma or tab is kept, since a first column named "#" is a real header.
func skipNotes(data []byte) []byte {
	for bytes.HasPrefix(data, []byte("#")) {
		line, rest, _ := bytes.Cut(data, []byte("\n"))
		if bytes.ContainsAny(line, ",\t") {
			break
		}
		data = rest
	}
	return data
}

// sniff picks the delimiter that splits the first lines most consistently.
func sniff(data []byte, path string) rune {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".tsv", ".tab":
		return '\t'
	case ".psv":
		return '|'
	}
	lines := strings.SplitN(string(data[:min(len(data), 64*1024)]), "\n", 12)
	if len(lines) > 10 {
		lines = lines[:10]
	}
	best, bestScore := ',', -1
	for _, d := range []rune{',', '\t', ';', '|'} {
		first := -1
		score := 0
		for _, ln := range lines {
			if strings.TrimSpace(ln) == "" {
				continue
			}
			k := countOutsideQuotes(ln, d)
			if first < 0 {
				first = k
			}
			if k > 0 && k == first {
				score += 2 + k
			}
		}
		if score > bestScore {
			best, bestScore = d, score
		}
	}
	return best
}

func countOutsideQuotes(s string, d rune) int {
	n, in := 0, false
	for _, r := range s {
		if r == '"' {
			in = !in
		} else if r == d && !in {
			n++
		}
	}
	return n
}

var (
	dateRe   = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}([ T]\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:?\d{2})?)?|\d{1,2}/\d{1,2}/\d{2,4})$`)
	numStrip = strings.NewReplacer(",", "", "$", "", "€", "", "£", "", "%", "", " ", "")
)

func parseNum(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	// Most numbers are plain, so try them as they are before stripping symbols.
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f, !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	neg := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg, s = true, s[1:len(s)-1]
	}
	f, err := strconv.ParseFloat(numStrip.Replace(s), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	if neg {
		f = -f
	}
	return f, true
}

func isNum(s string) bool {
	_, ok := parseNum(s)
	return ok
}

func isBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "false", "yes", "no":
		return true
	}
	return false
}

// classify sets a column's type and display width from its values.
func classify(t *table, c int) {
	filled, nums, dates, bools := 0, 0, 0, 0
	w, gw := 0, 0 // widest value as written, and with separators
	years := true // every number is a whole one between 1000 and 2100
	for _, rec := range t.rows {
		v := strings.TrimSpace(rec[c])
		vw := textWidth(clean(v))
		w, gw = max(w, vw), max(gw, vw+commas(v))
		if v == "" || isMissing(v) {
			continue
		}
		filled++
		// Numbers and dates start with a digit or a sign, so a text value skips both
		// parsers, which are most of the cost of opening a wide text column.
		b := v[0]
		digit := b >= '0' && b <= '9'
		if (digit || strings.IndexByte("+-.($", b) >= 0 || b >= 0x80) && isNum(v) {
			nums++
			if years {
				f, _ := parseNum(v)
				years = f >= 1000 && f <= 2100 && f == math.Trunc(f)
			}
		} else if digit && dateRe.MatchString(v) {
			dates++
		} else if isBool(v) {
			bools++
		}
	}
	col := &t.cols[c]
	// A long header may shorten to fit its data, but never below a readable floor.
	hw := textWidth(clean(t.header[c]))
	col.width = min(max(w, min(hw, maxHeaderWidth), 1), maxColWidth)
	switch {
	case filled == 0:
		col.typ = tBlank
	case float64(nums) >= 0.95*float64(filled):
		col.typ = tNumber
	case float64(dates) >= 0.95*float64(filled):
		col.typ = tDate
	case bools == filled:
		col.typ = tBool
	default:
		col.typ = tText
	}
	// Separators make big numbers readable, but a year, zip code or ID with commas
	// in it reads wrong, so those keep their digits as written.
	if col.typ == tNumber && !years && !codeName(t.header[c]) {
		col.group = true
		col.width = min(max(gw, min(hw, maxHeaderWidth), 1), maxColWidth)
	}
	// A text column filled in on fewer than a quarter of the rows is mostly dots,
	// so it gets no more room than its name needs.
	if col.typ == tText && filled*4 < len(t.rows) {
		col.width = min(col.width, max(min(hw, maxHeaderWidth), sparseWidth))
	}
}

// codeName is true for a column whose name says its numbers are labels, not
// amounts: an id, a zip, a code, a year, a phone number. It reads whole words,
// so "userId" counts and "Width" doesn't.
func codeName(name string) bool {
	var words []string
	start := 0
	rs := []rune(name)
	for i, r := range rs {
		if !unicode.IsLetter(r) {
			words = append(words, string(rs[start:i]))
			start = i + 1
		} else if i > start && unicode.IsUpper(r) && unicode.IsLower(rs[i-1]) {
			words = append(words, string(rs[start:i]))
			start = i
		}
	}
	words = append(words, string(rs[start:]))
	for _, w := range words {
		switch strings.ToLower(w) {
		case "id", "ids", "zip", "zipcode", "postcode", "postal", "code", "year", "yr", "phone", "fips", "ein", "ssn", "isbn", "sku":
			return true
		}
	}
	return false
}

// commas is how many separators groupDigits would add to v. Only plain numbers
// get them: digits with an optional sign and decimals, no leading zero, so
// "$1,200" and "00412" stay as written.
func commas(v string) int {
	ip, frac, _ := strings.Cut(strings.TrimPrefix(v, "-"), ".")
	if len(ip) < 4 || ip[0] == '0' {
		return 0
	}
	for _, s := range [2]string{ip, frac} {
		for i := 0; i < len(s); i++ {
			if s[i] < '0' || s[i] > '9' {
				return 0
			}
		}
	}
	return (len(ip) - 1) / 3
}

// groupDigits puts thousands separators into a plain number for display.
// The decimals stay exactly as the file wrote them.
func groupDigits(v string) string {
	n := commas(v)
	if n == 0 {
		return v
	}
	sign := ""
	if v[0] == '-' {
		sign, v = "-", v[1:]
	}
	ip, rest := v, ""
	if i := strings.IndexByte(v, '.'); i >= 0 {
		ip, rest = v[:i], v[i:]
	}
	var b strings.Builder
	for i := 0; i < len(ip); i++ {
		if i > 0 && (len(ip)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(ip[i])
	}
	return sign + b.String() + rest
}

func isMissing(v string) bool {
	switch strings.ToLower(v) {
	case "na", "n/a", "nan", "null", "none", "-", "—":
		return true
	}
	return false
}

var lineBreaks = strings.NewReplacer("\r\n", " ↵ ", "\r", " ↵ ", "\n", " ↵ ")

// clean makes a cell safe to draw on one line. Line breaks show as ↵, tabs as
// spaces, and any other control character as �, so a file can't send escape
// codes to the terminal.
func clean(s string) string {
	ok := true
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f || s[i] == 0xc2 {
			ok = false
			break
		}
	}
	if ok {
		return s
	}
	s = lineBreaks.Replace(s)
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case unicode.IsControl(r):
			return '\ufffd'
		}
		return r
	}, s)
}

// textWidth is runewidth.StringWidth with a shortcut for plain ASCII, which is
// most cells and is otherwise the slowest part of opening a big file.
func textWidth(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return runewidth.StringWidth(s)
		}
	}
	return len(s)
}

type kv struct {
	value string
	count int
}

// topK is how many of the most common values a column keeps, enough for a tall pane.
const topK = 64

// colStats is one column's shape. Every string in it is cleaned, ready to draw.
type colStats struct {
	rows, filled, unique int
	nums                 []float64 // sorted
	sum, mean, median    float64
	hi                   float64 // where the histogram's last bar ends
	clipped              bool    // values above hi exist and share the last bar
	log                  bool    // the bars are spaced on a log scale
	top                  []kv    // most common first; empty when every value is distinct
	once                 int     // values seen once and left out of top
	first, last          string
	longest              int

	binW int // the width the bins were last drawn at
	bins []int
}

func computeStats(t *table, view []int, c int) colStats {
	s := colStats{rows: len(view)}
	counts := map[string]int{}
	numeric := t.cols[c].typ == tNumber
	for _, ri := range view {
		v := strings.TrimSpace(t.rows[ri][c])
		if v == "" {
			continue
		}
		s.filled++
		counts[v]++
		s.longest = max(s.longest, textWidth(clean(v)))
		if numeric {
			if f, ok := parseNum(v); ok {
				s.nums = append(s.nums, f)
				s.sum += f
			}
		} else {
			if s.first == "" || v < s.first {
				s.first = v
			}
			if v > s.last {
				s.last = v
			}
		}
	}
	s.first, s.last = clean(s.first), clean(s.last)
	s.unique = len(counts)
	if n := len(s.nums); n > 0 {
		slices.Sort(s.nums)
		s.mean = s.sum / float64(n)
		if n%2 == 0 {
			s.median = (s.nums[n/2-1] + s.nums[n/2]) / 2
		} else {
			s.median = s.nums[n/2]
		}
		// One huge outlier would squash every other value into the first bar, so
		// the bars stop at the 99th percentile and the rest share the last one.
		s.hi = s.nums[n-1]
		// Spreads, not raw values, so negative columns are judged the same way.
		lo := s.nums[0]
		if p99 := s.nums[(n-1)*99/100]; p99 > lo && s.hi-lo > (p99-lo)*4 {
			s.hi, s.clipped = p99, true
		}
		// When the values span three orders of magnitude and half of them sit in the
		// bottom 2% of the range, even bars put nearly everything in the first one.
		// A log scale shows the shape instead.
		if lo > 0 && s.hi >= lo*1000 {
			low, _ := slices.BinarySearch(s.nums, lo+(s.hi-lo)*0.02)
			s.log = low*2 > n
		}
	}
	if s.unique < s.filled {
		// When the column has more values than the list holds, a value seen once
		// says nothing; a small column keeps them, since a rare one is often a typo.
		least := 1
		if s.unique > topK {
			least = 2
		}
		s.top, s.once = mostCommon(counts, topK, least)
	}
	return s
}

// mostlyDistinct is true when a list of the most common values would only be
// ties of a few rows each: most values are different and even the top one
// covers under 3% of the column.
func (s *colStats) mostlyDistinct() bool {
	return len(s.top) > 0 && s.unique*2 >= s.filled && s.top[0].count*100 < s.filled*3
}

// mostCommon returns the k most frequent values seen at least least times, ties in
// alphabetical order, and how many values it skipped for being seen once.
// It finds the cutoff count first, so only the few values above it get sorted.
func mostCommon(counts map[string]int, k, least int) ([]kv, int) {
	freq := map[int]int{}
	for _, n := range counts {
		freq[n]++
	}
	once := 0
	if least > 1 {
		once = freq[1]
		for n := range freq {
			if n < least {
				delete(freq, n)
			}
		}
	}
	levels := make([]int, 0, len(freq))
	for n := range freq {
		levels = append(levels, n)
	}
	slices.Sort(levels)
	cut, seen := 0, 0
	for i := len(levels) - 1; i >= 0 && seen < k; i-- {
		cut, seen = levels[i], seen+freq[levels[i]]
	}
	if len(levels) == 0 {
		return nil, once
	}
	var top []kv
	for v, n := range counts {
		if n >= cut {
			top = append(top, kv{v, n})
		}
	}
	slices.SortFunc(top, func(a, b kv) int {
		if a.count != b.count {
			return b.count - a.count
		}
		return strings.Compare(a.value, b.value)
	})
	top = top[:min(len(top), k)]
	for i := range top {
		top[i].value = clean(top[i].value)
	}
	return top, once
}

// histogram counts the numbers into width bins from the smallest value to hi,
// once per width. Values above hi land in the last bin.
func (s *colStats) histogram(width int) []int {
	width = max(width, 1)
	if s.binW == width && s.bins != nil {
		return s.bins
	}
	bins := make([]int, width)
	lo, hi := s.nums[0], s.hi
	scale := func(f float64) float64 { return f }
	if s.log {
		scale = math.Log
	}
	for _, f := range s.nums {
		i := 0
		if hi > lo {
			// Scaling by width, not width-1, gives the last bin a full share of the
			// range; the max and anything above hi clamp into it.
			i = min(int((scale(f)-scale(lo))/(scale(hi)-scale(lo))*float64(width)), width-1)
		}
		bins[i]++
	}
	s.binW, s.bins = width, bins
	return bins
}

// formatNum prints a number with thousands separators and at most a few decimals.
func formatNum(f float64) string {
	a := math.Abs(f)
	if a >= 1e15 || (a != 0 && a < 1e-4) {
		return strconv.FormatFloat(f, 'g', 4, 64)
	}
	dec := 2
	if a < 1 {
		dec = 4
	}
	s := strconv.FormatFloat(f, 'f', dec, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	intPart, frac := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, frac = s[:i], s[i:]
	}
	var b strings.Builder
	for i, r := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return sign + b.String() + frac
}

func humanBytes(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 1000*1000:
		return fmt.Sprintf("%.0f KB", float64(n)/1000)
	case n < 1000*1000*1000:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return formatNum(float64(n)) + " " + many
}

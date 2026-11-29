package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// Spacing tightens in narrow splits so a 40-column pane still shows two columns.
func (m *model) margin() int {
	if m.w < 60 {
		return 1
	}
	return 2
}

func (m *model) gap() int {
	if m.w < 60 {
		return 2
	}
	return 3
}

func fg(c lipgloss.TerminalColor, bg lipgloss.TerminalColor) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(c).Background(bg)
}

// paint colors text on the terminal's own background.
func paint(c lipgloss.TerminalColor, s string) string { return fg(c, none).Render(s) }

// bold sets text in c and bold, for names and titles.
func bold(c lipgloss.TerminalColor, s string) string {
	return lipgloss.NewStyle().Foreground(c).Bold(true).Render(s)
}

func spaces(n int) string { return strings.Repeat(" ", max(n, 0)) }

// fill pads a styled line out to the full width so a background reaches the edge.
func (m *model) fill(line string, bg lipgloss.TerminalColor) string {
	return line + fg(none, bg).Render(spaces(m.w-lipgloss.Width(line)))
}

func (m *model) View() string {
	if m.w == 0 || m.h == 0 {
		return ""
	}
	var s string
	switch m.mode {
	case mPicker:
		s = m.viewPicker()
	case mRecord:
		s = m.viewRecord()
	case mColumn:
		s = m.viewColumn()
	case mHelp:
		s = m.viewHelp()
	default:
		s = m.viewTable()
	}
	return m.fit(s)
}

// fit makes a view exactly the pane's size, whatever the split did to it. Lines
// are cut at the right edge; when the view is too tall, the bottom line (the
// status bar) survives and the body gives way.
func (m *model) fit(s string) string {
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) > m.h {
		lines = append(lines[:m.h-1], lines[len(lines)-1])
	}
	for len(lines) < m.h {
		lines = append(lines, "")
	}
	for i, l := range lines {
		if lipgloss.Width(l) > m.w {
			lines[i] = ansi.Truncate(l, m.w, "")
		}
	}
	return strings.Join(lines, "\n")
}

// headTop is the number of lines above the first table row. Short panes lose
// the breathing line under the title.
func (m *model) headTop() int {
	if m.h < 12 {
		return 3
	}
	return 4
}

func (m *model) gutterW() int { return len(strconv.Itoa(len(m.t.rows))) }

func (m *model) tableWidth() int { return m.w - m.margin()*2 - m.gutterW() - m.gap() }

// span is one column as drawn: its index, its width on screen, and whether it was cut short.
type span struct {
	c, w            int
	partial, pinned bool
}

const (
	// minPartial is the narrowest a cut-short text column may get; below it the room stays empty.
	minPartial = 8
	// pinWidth caps the first column when it stays pinned at the left.
	pinWidth = 20
)

func (m *model) visibleCols() []span {
	avail := m.tableWidth()
	used := 0
	var cols []span
	// Once the first column scrolls off it stays pinned at the left, so every row
	// keeps its name. Only in a pane wide enough to show any other column whole beside it.
	if pw := min(m.t.cols[0].width, pinWidth); m.left > 0 && avail-pw-m.gap() >= maxColWidth {
		cols, used = append(cols, span{c: 0, w: pw, pinned: true}), pw
	}
	pinned := len(cols)
	for c := m.left; c < len(m.t.cols); c++ {
		w := m.t.cols[c].width
		if c == m.sortCol && m.sortDir != 0 {
			// Room for the sort arrow, so it doesn't eat the name.
			w = max(w, min(textWidth(m.t.cols[c].name), maxHeaderWidth)+2)
		}
		gap := 0
		if len(cols) > 0 {
			gap = m.gap()
		}
		if left := avail - used - gap; w > left {
			left -= 2 // room for the " ›" that says more columns follow
			// Text can be cut with an ellipsis, so leftover room shows the start of the next
			// column instead of sitting empty. Numbers are never cut.
			if len(cols) == pinned || (m.t.cols[c].typ == tText && left >= minPartial) {
				cols = append(cols, span{c: c, w: max(left, 1), partial: true})
			}
			break
		}
		used += gap + w
		cols = append(cols, span{c: c, w: w})
	}
	return cols
}

// between is the space before column k of vc: a faint rule after the pinned column, else blank.
func (m *model) between(vc []span, k int, bg lipgloss.TerminalColor) string {
	if k == 0 {
		return ""
	}
	if vc[k-1].pinned {
		g := m.gap() - 1
		return fg(none, bg).Render(spaces(g-g/2)) + fg(cFaint, bg).Render("│") + fg(none, bg).Render(spaces(g/2))
	}
	return fg(none, bg).Render(spaces(m.gap()))
}

func (m *model) colAt(x int) int {
	pos := m.margin() + m.gutterW() + m.gap()
	for _, sp := range m.visibleCols() {
		if x >= pos && x < pos+sp.w+m.gap() {
			return sp.c
		}
		pos += sp.w + m.gap()
	}
	return -1
}

// emptyState centers a quiet message a third of the way down h lines, wrapped to
// the pane. Art, already painted and all one width, sits above the message when
// there's room for both.
func (m *model) emptyState(msg string, h int, art ...string) string {
	var lines []string
	for _, l := range strings.Split(lipgloss.NewStyle().Width(max(m.w-m.margin()*2, 1)).Render(msg), "\n") {
		lines = append(lines, paint(cMuted, strings.TrimSpace(l)))
	}
	if len(art) > 0 && h > len(art)+len(lines)+1 && m.w > lipgloss.Width(art[0])+m.margin()*2 {
		lines = append(append(art, ""), lines...)
	}
	start := max(min(h/3, h-len(lines)), 0)
	var b strings.Builder
	for i := 0; i < h; i++ {
		if j := i - start; j >= 0 && j < len(lines) {
			b.WriteString(lipgloss.PlaceHorizontal(m.w, lipgloss.Center, lines[j]))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// titleBar: the file's name, then its shape in a quieter voice.
func (m *model) titleBar(extra string) string {
	meta := []string{plural(len(m.t.rows), "row", "rows"), plural(len(m.t.cols), "column", "columns")}
	if m.t.size > 0 {
		meta = append(meta, humanBytes(m.t.size))
	}
	if m.t.skipped > 0 {
		meta = append(meta, plural(m.t.skipped, "unreadable line", "unreadable lines"))
	}
	// In a narrow pane the shape drops out from the right first, then the name shortens.
	room := m.w - m.margin()*2
	if extra != "" {
		extra = "  ·  " + extra
	}
	minName := min(runewidth.StringWidth(m.t.name), max(room/2, 14))
	for len(meta) > 0 && minName+runewidth.StringWidth(extra)+3+runewidth.StringWidth(strings.Join(meta, "  ·  ")) > room {
		meta = meta[:len(meta)-1]
	}
	if minName+runewidth.StringWidth(extra) > room {
		extra = ""
	}
	right := strings.Join(meta, "  ·  ")
	nameRoom := room - runewidth.StringWidth(extra)
	if right != "" {
		nameRoom -= runewidth.StringWidth(right) + 3
	}
	name := bold(cText, runewidth.Truncate(m.t.name, max(nameRoom, 1), "…"))
	left := spaces(m.margin()) + name + paint(cMuted, extra)
	return left + spaces(m.w-lipgloss.Width(left)-runewidth.StringWidth(right)-m.margin()) + paint(cMuted, right)
}

// statusBar: where you are on the left, the next few keys on the right.
func (m *model) statusBar(left string, keys [][2]string) string {
	if m.flash != "" {
		left = paint(cAccent, "✓ ") + paint(cText, m.flash)
	}
	var hint []string
	for _, k := range keys {
		hint = append(hint, paint(cText, k[0])+" "+paint(cMuted, k[1]))
	}
	if lipgloss.Width(left) > m.w-m.margin()*2 {
		left = ansi.Truncate(left, m.w-m.margin()*2, "…")
	}
	room := m.w - m.margin()*2 - lipgloss.Width(left) - 4
	for len(hint) > 0 && lipgloss.Width(strings.Join(hint, "   ")) > room {
		hint = hint[:len(hint)-1]
	}
	right := strings.Join(hint, "   ")
	return spaces(m.margin()) + left + spaces(m.w-m.margin()*2-lipgloss.Width(left)-lipgloss.Width(right)) + right
}

func (m *model) viewTable() string {
	var b strings.Builder
	extra := ""
	if m.query != "" {
		extra = fmt.Sprintf("%s of %s match", formatNum(float64(len(m.view))), formatNum(float64(len(m.t.rows))))
	}
	b.WriteString(m.titleBar(extra) + "\n")
	if m.headTop() == 4 {
		b.WriteString("\n")
	}
	vc := m.visibleCols()
	b.WriteString(m.headerLine(vc) + "\n")
	b.WriteString(spaces(m.margin()) + paint(cFaint, strings.Repeat("─", max(m.w-m.margin()*2, 0))) + "\n")

	h := m.bodyH()
	if len(m.view) == 0 {
		if m.query != "" {
			msg := "No rows contain “%s”. Esc clears the filter."
			if len(filterWords(m.query)) > 1 {
				msg = "No row contains all of “%s”. Esc clears the filter."
			}
			b.WriteString(m.emptyState(fmt.Sprintf(msg, m.query), h))
		} else {
			b.WriteString(m.emptyState("This file has a header and no rows.", h, markLines(true)...))
		}
	} else {
		for i := 0; i < h; i++ {
			if vi := m.top + i; vi < len(m.view) {
				b.WriteString(m.rowLine(vi, vc))
			}
			b.WriteString("\n")
		}
	}

	if m.filtering {
		left := paint(cAccent, "/ ") + paint(cText, m.query) + paint(cAccent, "▏")
		b.WriteString(m.statusBar(left, [][2]string{{"⏎", "keep"}, {"esc", "clear"}}))
		return b.String()
	}
	if m.jumping {
		left := paint(cAccent, ": ") + paint(cText, m.jump) + paint(cAccent, "▏")
		keys := [][2]string{{"⏎", "go"}, {"esc", "back"}}
		if m.jump == "" {
			left += paint(cDim, " row number or column name")
		} else if m.jumpMiss != "" {
			left += paint(cMuted, "  "+m.jumpMiss)
		} else if _, err := strconv.Atoi(strings.TrimSpace(m.jump)); err != nil {
			// Name the column it landed on, since the header may be cut.
			left += paint(cMuted, "  → ") + paint(cText, m.t.cols[m.col].name)
			if n := len(colMatches(m.t.cols, m.jump)); n > 1 {
				left += paint(cMuted, fmt.Sprintf("   %d of %d", m.jumpPick%n+1, n))
				keys = [][2]string{{"tab", "next"}, {"⏎", "go"}, {"esc", "back"}}
			}
		}
		b.WriteString(m.statusBar(left, keys))
		return b.String()
	}
	tail := ""
	if m.query != "" {
		tail = paint(cMuted, "   filter ") + paint(cAccent, m.query)
	}
	left := paint(cMuted, "no rows") + tail
	if len(m.view) > 0 {
		left = m.where(m.col, tail)
	}
	b.WriteString(m.statusBar(left, [][2]string{{"/", "filter"}, {"s", "sort"}, {"⏎", "record"}, {"i", "column"}, {"?", "keys"}}))
	return b.String()
}

// where says where the cursor is, in the same words in the table and the record:
// the file's row as numbered on the left, its place in a sorted or filtered view,
// then the column's whole name, cut in the middle only when the pane is too narrow.
func (m *model) where(c int, tail string) string {
	n := func(i int) string { return formatNum(float64(i)) }
	ri := m.view[m.row]
	s := paint(cMuted, "row ") + paint(cText, n(ri+1))
	if m.query == "" && m.sortDir == 0 {
		s += paint(cMuted, " of "+n(len(m.view)))
	} else {
		s += paint(cMuted, "  ·  "+n(m.row+1)+" of "+n(len(m.view)))
	}
	s += paint(cMuted, "  ·  ")
	room := m.w - m.margin()*2 - lipgloss.Width(s) - lipgloss.Width(tail)
	return s + paint(cText, cutName(m.t.cols[c].name, max(room, 1))) + tail
}

func (m *model) headerLine(vc []span) string {
	var b strings.Builder
	edge := " "
	if m.left > 0 {
		edge = "‹"
	}
	b.WriteString(spaces(m.margin()) + paint(cDim, fmt.Sprintf("%*s", m.gutterW(), edge)) + spaces(m.gap()))
	for k, sp := range vc {
		b.WriteString(m.between(vc, k, none))
		c, w := sp.c, sp.w
		col := m.t.cols[c]
		arrow := ""
		if c == m.sortCol && m.sortDir == 1 {
			arrow = " ↑"
		} else if c == m.sortCol && m.sortDir == 2 {
			arrow = " ↓"
		}
		name := cutName(col.name, w-runewidth.StringWidth(arrow))
		st := fg(cMuted, none)
		if c == m.col {
			st = st.Foreground(cAccent).Bold(true)
		}
		label := st.Render(name) + paint(cAccent, arrow)
		pad := spaces(w - runewidth.StringWidth(name) - runewidth.StringWidth(arrow))
		if col.typ == tNumber {
			b.WriteString(pad + label)
		} else {
			b.WriteString(label + pad)
		}
	}
	if last := vc[len(vc)-1]; last.partial || last.c < len(m.t.cols)-1 {
		line := b.String()
		return line + spaces(m.w-m.margin()-lipgloss.Width(line)-1) + paint(cDim, "›")
	}
	return b.String()
}

func (m *model) rowLine(vi int, vc []span) string {
	ri := m.view[vi]
	rec := m.t.rows[ri]
	cur := vi == m.row
	var bg lipgloss.TerminalColor = none
	if cur {
		bg = cRowBg
	}
	num := fg(cDim, bg)
	if cur {
		num = fg(cMuted, bg)
	}
	var b strings.Builder
	b.WriteString(fg(none, bg).Render(spaces(m.margin())) + num.Render(fmt.Sprintf("%*d", m.gutterW(), ri+1)) + fg(none, bg).Render(spaces(m.gap())))
	for k, sp := range vc {
		b.WriteString(m.between(vc, k, bg))
		b.WriteString(m.cell(rec[sp.c], sp.c, sp.w, cur && sp.c == m.col, bg))
	}
	return m.fill(b.String(), bg)
}

func (m *model) cell(v string, c, w int, focus bool, bg lipgloss.TerminalColor) string {
	right := m.t.cols[c].typ == tNumber
	s := clean(strings.TrimSpace(v))
	if m.t.cols[c].group && !m.filterHits(s) { // a match shows in the digits as written
		s = groupDigits(s)
	}
	if s == "" {
		dot := fg(cDim, bg).Render("·")
		if right {
			return fg(none, bg).Render(spaces(w-1)) + dot
		}
		return dot + fg(none, bg).Render(spaces(w-1))
	}
	sw := textWidth(s)
	if sw > w {
		if right {
			// A cut-off number is a wrong number. Show the spreadsheet's "too wide" mark instead.
			return fg(cDim, bg).Render(strings.Repeat("#", w))
		}
		s = runewidth.Truncate(s, w, "…")
		sw = textWidth(s)
	}
	base := fg(cText, bg)
	if focus {
		base = base.Foreground(cAccent).Bold(true)
	}
	body := link(v, m.highlight(s, base))
	pad := fg(none, bg).Render(spaces(w - sw))
	if right {
		return pad + body
	}
	return body + pad
}

// link makes text open the web address v when v is one, so cmd-click opens the
// whole address even when the cell shows only its start.
func link(v, text string) string {
	if v = clean(strings.TrimSpace(v)); urlRe.FindString(v) != v || v == "" {
		return text
	}
	return ansi.SetHyperlink(v) + text + ansi.ResetHyperlink()
}

// urlRe finds a web address and leaves off punctuation that ends a sentence
// around it. A cleaned control character (�) ends it too.
var urlRe = regexp.MustCompile(`https?://[^\s"<>\x{fffd}]*[^\s"<>\x{fffd}.,;:)\]]`)

// linkPieces draws line l, which starts at byte at of para, with every piece of
// a web address in it linked to the whole address. A wrapped address then opens
// in full from either line.
func linkPieces(para, l string, at int, urls [][]int, st lipgloss.Style) string {
	var b strings.Builder
	pos := 0 // in l
	for _, u := range urls {
		from, to := max(u[0]-at, pos), min(u[1]-at, len(l))
		if from >= to {
			continue
		}
		b.WriteString(st.Render(l[pos:from]))
		b.WriteString(ansi.SetHyperlink(para[u[0]:u[1]]) + st.Render(l[from:to]) + ansi.ResetHyperlink())
		pos = to
	}
	b.WriteString(st.Render(l[pos:]))
	return b.String()
}

// cutName fits a name into w cells by cutting the middle. Names that differ
// only at the end, like "Units (5th percentile)" and "Units (95th percentile)",
// stay apart: it keeps the first word and as many whole words from the end as fit.
func cutName(s string, w int) string {
	if textWidth(s) <= w {
		return s
	}
	if w < 8 {
		return runewidth.Truncate(s, w, "…")
	}
	first := s
	if i := strings.IndexByte(s, ' '); i > 0 {
		first = s[:i]
	}
	room := w - 1 - min(textWidth(first), w/3)
	tail := ""
	for i := len(s) - 1; i > 0; i-- {
		if s[i-1] != ' ' {
			continue
		}
		if textWidth(s[i:]) > room {
			break
		}
		tail = s[i:]
	}
	if tail == "" { // the last word alone is too long: split the room
		tail = runewidth.TruncateLeft(s, textWidth(s)-(w-1)/2, "")
	}
	head := runewidth.Truncate(s, w-1-textWidth(tail), "")
	if rest := s[len(head):]; !strings.HasPrefix(rest, " ") {
		if i := strings.LastIndexByte(head, ' '); i > 0 {
			head = head[:i] // end on a whole word
		}
	}
	return strings.TrimRight(head, " ") + "…" + tail
}

func (m *model) filterHits(s string) bool {
	for _, w := range filterWords(m.query) {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// highlight underlines every place a filter word shows up inside a cell.
func (m *model) highlight(s string, base lipgloss.Style) string {
	words := filterWords(m.query)
	if len(words) == 0 {
		return base.Render(s)
	}
	hay := s
	if m.query == strings.ToLower(m.query) {
		hay = strings.ToLower(s)
	}
	if len(hay) != len(s) {
		return base.Render(s)
	}
	marked := make([]bool, len(s))
	hit := false
	for _, w := range words {
		for i := 0; ; {
			j := strings.Index(hay[i:], w)
			if j < 0 {
				break
			}
			for k := i + j; k < i+j+len(w); k++ {
				marked[k] = true
			}
			hit, i = true, i+j+len(w)
		}
	}
	if !hit {
		return base.Render(s)
	}
	mark := base.Foreground(cAccent).Underline(true)
	var b strings.Builder
	for i := 0; i < len(s); {
		j := i
		for j < len(s) && marked[j] == marked[i] {
			j++
		}
		if marked[i] {
			b.WriteString(mark.Render(s[i:j]))
		} else {
			b.WriteString(base.Render(s[i:j]))
		}
		i = j
	}
	return b.String()
}

// viewRecord turns one row on its side: every column a line, long values wrapped.
func (m *model) viewRecord() string {
	var b strings.Builder
	ri := m.view[m.row]
	rec := m.t.rows[ri]
	b.WriteString(m.titleBar("") + "\n\n")

	labelW := 0
	for _, c := range m.t.cols {
		labelW = max(labelW, textWidth(c.name))
	}
	labelW = min(labelW, max(m.w*2/5, 6))
	valW := max(m.w-m.margin()*2-labelW-m.gap(), 4)

	type line struct {
		text  string
		field int
	}
	var lines []line
	start := make([]int, len(m.t.cols))
	for c, col := range m.t.cols {
		start[c] = len(lines)
		cur := c == m.field
		var bg lipgloss.TerminalColor = none
		if cur {
			bg = cRowBg
		}
		lab := fg(cMuted, bg)
		if cur {
			lab = fg(cAccent, bg).Bold(true)
		}
		v := strings.TrimSpace(rec[c])
		if col.group {
			v = groupDigits(v)
		}
		var wrapped []string
		if v == "" {
			wrapped = []string{fg(cDim, bg).Render("·")}
		} else {
			for _, para := range strings.Split(strings.ReplaceAll(v, "\r\n", "\n"), "\n") {
				para = clean(para)
				urls := urlRe.FindAllStringIndex(para, -1)
				off := 0
				for _, l := range strings.Split(lipgloss.NewStyle().Width(valW).Render(para), "\n") {
					l = strings.TrimRight(l, " ")
					at := strings.Index(para[off:], l)
					if at < 0 { // the wrap changed the text, so draw it without links
						wrapped = append(wrapped, fg(cText, bg).Render(l))
						continue
					}
					at += off
					off = at + len(l)
					wrapped = append(wrapped, linkPieces(para, l, at, urls, fg(cText, bg)))
				}
			}
		}
		for i, w := range wrapped {
			name := ""
			if i == 0 {
				name = cutName(col.name, labelW)
			}
			text := fg(none, bg).Render(spaces(m.margin())) + lab.Render(name) +
				fg(none, bg).Render(spaces(labelW-textWidth(name)+m.gap())) + w
			lines = append(lines, line{m.fill(text, bg), c})
		}
	}

	h := m.bodyH() + 1
	// Keep the highlighted field on screen.
	end := len(lines)
	if m.field+1 < len(start) {
		end = start[m.field+1]
	}
	if start[m.field] < m.recTop {
		m.recTop = start[m.field]
	}
	if end > m.recTop+h {
		m.recTop = end - h
	}
	m.recTop = max(0, min(m.recTop, max(len(lines)-h, 0)))
	for i := 0; i < h; i++ {
		if j := m.recTop + i; j < len(lines) {
			b.WriteString(lines[j].text)
		}
		b.WriteString("\n")
	}

	b.WriteString(m.statusBar(m.where(m.field, ""), [][2]string{{"↑↓", "field"}, {"←→", "record"}, {"y", "copy"}, {"esc", "table"}}))
	return b.String()
}

// viewColumn: one column's shape at a glance.
func (m *model) viewColumn() string {
	var b strings.Builder
	s := m.stats
	col := m.t.cols[m.statsCol]
	b.WriteString(m.titleBar(fmt.Sprintf("column %d of %d", m.statsCol+1, len(m.t.cols))) + "\n\n")

	pad := spaces(m.margin())
	b.WriteString(pad + bold(cAccent, col.name) + paint(cMuted, "   "+col.typ.String()) + "\n\n")

	pair := func(label, value string) string {
		return paint(cMuted, label) + "  " + paint(cText, value)
	}
	facts := []string{
		pair("rows", formatNum(float64(s.rows))),
		pair("filled", formatNum(float64(s.filled))),
		pair("empty", formatNum(float64(s.rows-s.filled))),
		pair("distinct", formatNum(float64(s.unique))),
	}
	used := 5 // title, blank, name, blank, and the blank after the facts
	for _, l := range m.flow(facts) {
		b.WriteString(pad + l + "\n")
		used++
	}
	b.WriteString("\n")

	width := min(m.w-m.margin()*2, 72)
	if len(s.nums) > 0 {
		nums := []string{
			pair("min", formatNum(s.nums[0])),
			pair("median", formatNum(s.median)),
			pair("mean", formatNum(s.mean)),
			pair("max", formatNum(s.nums[len(s.nums)-1])),
			pair("sum", formatNum(s.sum)),
		}
		for _, l := range m.flow(nums) {
			b.WriteString(pad + l + "\n")
			used++
		}
		b.WriteString("\n" + pad + histogramLine(s.histogram(width)) + "\n")
		lo, hi := formatNum(s.nums[0]), formatNum(s.hi)
		if s.clipped {
			hi += "+" // the last bar holds the outliers too
		}
		mid := ""
		if s.log {
			mid = "log scale"
		}
		gap := width - runewidth.StringWidth(lo) - runewidth.StringWidth(hi) - len(mid)
		if gap < 2 {
			mid, gap = "", gap+len(mid)
		}
		b.WriteString(pad + paint(cDim, lo+spaces(gap/2)+mid+spaces(gap-gap/2)+hi) + "\n\n")
		used += 4
	} else if s.first != "" && col.typ == tDate {
		b.WriteString(pad + pair("earliest", s.first) + "      " + pair("latest", s.last) + "\n\n")
		used += 2
	}

	if s.mostlyDistinct() {
		b.WriteString(pad + paint(cMuted, "Nearly every value is distinct. The most common one shows up "+plural(s.top[0].count, "time", "times")+".") + "\n")
		used++
	} else if len(s.top) > 0 {
		b.WriteString(pad + paint(cMuted, "Most common") + "\n")
		used++
		room := max(m.h-used-3, 1)
		if s.once > 0 {
			room = max(room-1, 1) // keep a line for the count of values seen once
		}
		top := s.top[:min(len(s.top), room)]
		shown := make([]string, len(top))
		valW := 0
		for i, t := range top {
			shown[i] = t.value
			if col.group {
				shown[i] = groupDigits(t.value)
			}
			valW = max(valW, textWidth(shown[i]))
		}
		valW = min(valW, 30)
		barW := max(min(width-valW-17, 30), 6)
		for i, t := range top {
			v := cutName(shown[i], valW)
			share := float64(t.count) / float64(max(s.filled, 1))
			fillN := int(math.Round(share * float64(barW)))
			if fillN == 0 {
				fillN = 1
			}
			bar := paint(cAccent, strings.Repeat("━", fillN)) + paint(cFaint, strings.Repeat("━", barW-fillN))
			pct := fmt.Sprintf("%3.0f%%", share*100)
			if share < 0.005 {
				pct = " <1%"
			}
			count := fmt.Sprintf("  %7s  %s", formatNum(float64(t.count)), pct)
			b.WriteString(pad + paint(cText, v) + spaces(valW-textWidth(v)+2) + bar + paint(cMuted, count) + "\n")
			used++
		}
		if s.once > 0 {
			b.WriteString(pad + paint(cMuted, formatNum(float64(s.once))+" other values appear once") + "\n")
			used++
		}
	} else if s.filled > 1 {
		b.WriteString(pad + paint(cMuted, "Every value is distinct.") + "\n")
		used++
	}

	for i := used; i < m.h-1; i++ {
		b.WriteString("\n")
	}
	left := paint(cMuted, "longest value ") + paint(cText, strconv.Itoa(s.longest)) + paint(cMuted, " characters")
	if m.query != "" {
		left += paint(cMuted, "   filtered rows only")
	}
	b.WriteString(m.statusBar(left, [][2]string{{"←→", "column"}, {"esc", "table"}}))
	return b.String()
}

// flow lays label-value pairs out in rows that fit the pane.
func (m *model) flow(items []string) []string {
	const sep = "      "
	var lines []string
	cur := ""
	for _, it := range items {
		switch {
		case cur == "":
			cur = it
		case lipgloss.Width(cur+sep+it) <= m.w-m.margin()*2:
			cur += sep + it
		default:
			lines = append(lines, cur)
			cur = it
		}
	}
	return append(lines, cur)
}

// histogramLine draws bin counts as one line of block heights.
func histogramLine(bins []int) string {
	peak := 0
	for _, n := range bins {
		peak = max(peak, n)
	}
	ramp := []rune("▁▂▃▄▅▆▇█")
	var b strings.Builder
	for _, n := range bins {
		if n == 0 {
			b.WriteString(paint(cFaint, "▁"))
			continue
		}
		idx := int(math.Ceil(float64(n)/float64(peak)*float64(len(ramp)))) - 1
		b.WriteString(paint(cAccent, string(ramp[max(idx, 0)])))
	}
	return b.String()
}

func (m *model) viewHelp() string {
	groups := []struct {
		title string
		keys  [][2]string
	}{
		{"Move", [][2]string{{"↑ ↓  j k", "row"}, {"← →  h l", "column"}, {"g  G", "first and last row"}, {"0  $", "first and last column"}, {"ctrl+d  ctrl+u", "half a page"}, {":", "go to a row number or a column by name"}}},
		{"Look", [][2]string{{"⏎", "open the row as a record, then ← → to step through"}, {"i", "inspect the column"}, {"s", "sort, biggest or newest on top; again flips, again clears"}}},
		{"Find", [][2]string{{"/", "filter rows by every word you type, esc clears"}}},
		{"Take", [][2]string{{"y", "copy the cell"}, {"Y", "copy the row, tab separated"}}},
		{"Leave", [][2]string{{"o", "open another file"}, {"q", "quit"}}},
	}
	list := func(spaced bool) string {
		var b strings.Builder
		for gi, g := range groups {
			if gi > 0 && spaced {
				b.WriteString("\n")
			}
			b.WriteString(bold(cText, g.title) + "\n")
			for _, k := range g.keys {
				b.WriteString(paint(cText, fmt.Sprintf("%-16s", k[0])) + paint(cMuted, k[1]) + "\n")
			}
		}
		return strings.TrimRight(b.String(), "\n")
	}
	foot := paint(cDim, "any key to close")
	sig := signature()
	// The roomiest card that fits wins: padding goes first, then the mark on top,
	// then the gaps between groups. The footer only shows when it fits too.
	for _, try := range []struct {
		v, h        int
		sig, spaced bool
	}{{1, 3, true, true}, {0, 2, true, true}, {0, 2, false, true}, {0, 2, false, false}} {
		body := list(try.spaced)
		if try.sig {
			body = sig + "\n\n" + body
		}
		card := lipgloss.NewStyle().Padding(try.v, try.h).Border(lipgloss.RoundedBorder()).BorderForeground(cFaint).Render(body)
		if lipgloss.Width(card) > m.w || lipgloss.Height(card) > m.h {
			continue
		}
		if lipgloss.Height(card)+2 <= m.h {
			card += "\n\n" + lipgloss.PlaceHorizontal(lipgloss.Width(card), lipgloss.Center, foot)
		}
		return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, card)
	}
	// Too small for any card: the same list, flush left, and fit() trims the rest.
	return lipgloss.NewStyle().PaddingLeft(m.margin()).Render(list(false))
}

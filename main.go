package main

import (
	"cmp"
	"encoding/csv"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
)

// appName is the one place the name lives, so a rename is one edit here plus
// the module line, the build output and the Rex action.
const (
	appName = "rexcell"
	version = "0.2.3"
)

type mode int

const (
	mTable mode = iota
	mRecord
	mColumn
	mHelp
	mPicker
)

type model struct {
	w, h int
	t    *table
	view []int // indices into t.rows, after filter and sort

	row, col  int // cursor: position in view, column index
	top, left int // first visible row and column

	query     string
	filtering bool

	// The : prompt jumps as you type; esc puts the cursor back where it was.
	jumping  bool
	jump     string
	jumpFrom [4]int // row, top, col, left
	jumpMiss string // why the prompt's text goes nowhere, shown beside it
	jumpPick int    // which of the matching columns, stepped with tab

	sortCol int
	sortDir int // 0 none, 1 ascending, 2 descending

	// order is the whole file in the current sort, kept so that clearing or
	// shortening the filter only filters again and never sorts again.
	order    []int
	orderFor [2]int

	mode, back mode
	field      int // record view: highlighted column
	recTop     int // record view: first visible line

	stats    *colStats
	statsCol int
	statsFor map[int]*colStats // per column, for the current view

	flash     string
	flashID   int
	retheming bool
	titled    string // the pane title last sent

	pick *picker
}

type flashDone int

type themeChanged struct{}

// prog is the running program, kept so a theme change can pause its input long
// enough to ask the terminal for the new colors.
var prog *tea.Program

func main() {
	o, err := parseArgs(os.Args[1:])
	switch {
	case err != nil:
		fmt.Fprintf(os.Stderr, "%s: %s\nTry %s --help\n", appName, err, appName)
		os.Exit(2)
	case o.help:
		fmt.Print(strings.ReplaceAll(usage, "APP", appName))
		return
	case o.version:
		if term.IsTerminal(os.Stdout.Fd()) {
			adoptTerminalTheme()
			fmt.Println("\n" + lipgloss.NewStyle().MarginLeft(2).Render(signature()) + "\n")
		} else {
			fmt.Println(appName, version)
		}
		return
	}
	forcedSep = o.sep
	path := o.path
	m := &model{}
	opts := []tea.ProgramOption{tea.WithAltScreen(), tea.WithMouseCellMotion()}
	if path == "-" {
		opts = append(opts, tea.WithInputTTY())
	}
	if path == "" {
		path = "."
	}
	if path != "-" && isDir(path) {
		m.openPicker(path, "", "")
	} else if t, err := load(path); err == nil {
		m.setTable(t)
		m.flash = m.startAt(o.row, o.col)
	} else if dir := filepath.Dir(path); path != "-" && isDir(dir) {
		// A file that won't open lands in the picker for its folder, already
		// narrowed to the name typed, with the reason at the bottom. A typo or a
		// moved file is then one keystroke from the right table. This covers every
		// load error, not only a missing file: under Rex the split runs rexcell
		// directly, so a message printed to stderr would close with the pane.
		base := filepath.Base(path)
		m.openPicker(dir, strings.TrimSuffix(base, filepath.Ext(base)), friendly(err, base))
	} else {
		fmt.Fprintln(os.Stderr, appName+":", friendly(err, path))
		os.Exit(1)
	}
	adoptTerminalTheme()
	prog = tea.NewProgram(m, opts...)
	// Ask the terminal to say when it flips between light and dark (mode 2031),
	// and save the tab title so quitting can hand it back.
	fmt.Print("\x1b[?2031h\x1b[22;2t")
	_, err = prog.Run()
	// Rex has no title stack, so the title is cleared first and the tab falls back
	// to its own label; terminals that do keep a stack then restore the saved one.
	fmt.Print("\x1b[?2031l\x1b]2;\x07\x1b[23;2t")
	if err != nil {
		fmt.Fprintln(os.Stderr, appName+":", err)
		os.Exit(1)
	}
}

const usage = `APP: a CSV and TSV viewer for Rex

  APP FILE            open a file (csv, tsv, or other delimited text)
  APP DIR             choose a file under DIR
  APP                 choose a file under the current folder
  cat x.csv | APP -   read from stdin

Options, before or after the file:
  +N        open at row N, as numbered on the left; + alone opens at the last row
  -c COL    open on a column, by name (or the start of one) or by number
  -d SEP    split on SEP instead of guessing: a character such as ; or |, or tab
  -v        print the version
  -h        print this

Inside, press ? for every key, and : to jump to a row or a column.
`

type options struct {
	path, col     string
	row           int // 1-based; -1 is the last row, 0 is no jump
	sep           rune
	help, version bool
}

// parseArgs reads the command line by hand, since +N and options after the file
// don't fit the flag package. Anything it doesn't know is an error, not a path,
// so a mistyped option never turns into "file not found".
func parseArgs(args []string) (options, error) {
	var o options
	for i := 0; i < len(args); i++ {
		a := args[i]
		// value takes an option's argument, attached (-d;) or as the next word (-d ';').
		value := func(flag string) (string, error) {
			if len(a) > len(flag) {
				return strings.TrimPrefix(a[len(flag):], "="), nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", flag)
			}
			i++
			return args[i], nil
		}
		switch {
		case a == "-h" || a == "--help":
			o.help = true
		case a == "-v" || a == "--version":
			o.version = true
		case a == "+":
			o.row = -1
		case strings.HasPrefix(a, "+"):
			n, err := strconv.Atoi(a[1:])
			if err != nil || n < 1 {
				return o, fmt.Errorf("%s isn't a row number; use +N, such as +120", a)
			}
			o.row = n
		case strings.HasPrefix(a, "-c"):
			v, err := value("-c")
			if err != nil {
				return o, err
			}
			o.col = v
		case strings.HasPrefix(a, "-d"):
			v, err := value("-d")
			if err != nil {
				return o, err
			}
			if o.sep, err = parseSep(v); err != nil {
				return o, err
			}
		case a != "-" && strings.HasPrefix(a, "-"):
			return o, fmt.Errorf("%s isn't an option", a)
		case o.path != "":
			return o, fmt.Errorf("one file at a time; got %s and %s", o.path, a)
		default:
			o.path = a
		}
	}
	return o, nil
}

// parseSep reads -d's value: one character, or a name for one that is awkward to type.
func parseSep(v string) (rune, error) {
	switch strings.ToLower(v) {
	case "tab", `\t`:
		return '\t', nil
	case "comma":
		return ',', nil
	case "semicolon":
		return ';', nil
	case "pipe":
		return '|', nil
	case "space":
		return ' ', nil
	}
	r := []rune(v)
	if len(r) != 1 || r[0] == '"' || r[0] == '\n' || r[0] == '\r' || r[0] == utf8.RuneError {
		return 0, fmt.Errorf("-d takes one character, such as ; or |, or the word tab")
	}
	return r[0], nil
}

func (m *model) Init() tea.Cmd {
	m.titled = m.wantTitle()
	cmd := tea.SetWindowTitle(m.titled)
	if m.flash != "" { // a note from the command line, such as a column that isn't there
		cmd = tea.Batch(cmd, m.say(m.flash))
	}
	return cmd
}

// wantTitle names the pane after what it shows: the file, or the app while picking.
func (m *model) wantTitle() string {
	if m.mode == mPicker || m.t == nil {
		return appName
	}
	return filepath.Base(m.t.name)
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// friendly says in plain words why the file called name didn't open.
func friendly(err error, name string) string {
	name = clean(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return name + " doesn't exist"
	case errors.Is(err, fs.ErrPermission):
		return name + " isn't readable with your permissions"
	}
	var pe *csv.ParseError
	if errors.As(err, &pe) {
		return fmt.Sprintf("%s has a broken line %d", name, pe.Line)
	}
	return clean(err.Error())
}

func (m *model) setTable(t *table) {
	m.t = t
	m.view = make([]int, len(t.rows))
	for i := range m.view {
		m.view[i] = i
	}
	m.row, m.col, m.top, m.left = 0, 0, 0, 0
	m.query, m.filtering, m.sortCol, m.sortDir = "", false, -1, 0
	m.order, m.statsFor = nil, nil
	m.mode = mTable
}

// typed keeps what a key or a paste adds to a text box printable: tabs and line
// breaks become spaces and other control characters are dropped, so a pasted
// escape code can't reach the terminal through the prompt.
func typed(r []rune) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, string(r))
}

// typing is true while keys go into a text box rather than to commands.
func (m *model) typing() bool {
	return m.mode == mPicker || (m.mode == mTable && (m.filtering || m.jumping))
}

func (m *model) bodyH() int { return max(m.h-m.headTop()-1, 1) }

// refresh rebuilds the view after the filter or sort changes, keeping the
// cursor on the same record. narrow says the query only grew, so the current
// view, already in order, holds every row that can still match.
func (m *model) refresh(narrow bool) {
	keep := -1
	if m.row < len(m.view) {
		keep = m.view[m.row]
	}
	q := m.query
	fold := q == strings.ToLower(q)
	words := filterWords(q)
	var view []int
	if narrow {
		view = m.view[:0] // the view is ours, never the cached order, so filter it in place
		for _, i := range m.view {
			if rowMatches(m.t.rows[i], words, fold) {
				view = append(view, i)
			}
		}
	} else {
		for _, i := range m.sorted() {
			if q == "" || rowMatches(m.t.rows[i], words, fold) {
				view = append(view, i)
			}
		}
	}
	m.view, m.statsFor = view, nil
	m.row = 0
	for i, ri := range m.view {
		if ri == keep {
			m.row = i
			break
		}
	}
	m.clampRow()
}

// sorted is every row in the current sort order, worked out once per sort.
func (m *model) sorted() []int {
	if m.order != nil && m.orderFor == [2]int{m.sortCol, m.sortDir} {
		return m.order
	}
	m.order, m.orderFor = m.sortRows(), [2]int{m.sortCol, m.sortDir}
	return m.order
}

// sortRows orders the whole file by the sort column. Each value's key is worked
// out once up front, which keeps a sort of half a million rows well under a second.
func (m *model) sortRows() []int {
	n := len(m.t.rows)
	if m.sortDir == 0 || m.sortCol < 0 {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	}
	c, desc := m.sortCol, m.sortDir == 2
	type key struct {
		ri           int
		blank, isNum bool
		num          float64
		text         string
	}
	numeric := m.t.cols[c].typ == tNumber
	keys := make([]key, n)
	for ri := range keys {
		v := strings.TrimSpace(m.t.rows[ri][c])
		k := key{ri: ri, blank: v == ""}
		if numeric {
			k.num, k.isNum = parseNum(v)
		}
		if !k.isNum {
			k.text = strings.ToLower(v)
		}
		keys[ri] = k
	}
	flip := func(x int) int {
		if desc {
			return -x
		}
		return x
	}
	slices.SortFunc(keys, func(a, b key) int {
		switch {
		case a.blank != b.blank: // blanks sink to the bottom in either direction
			if a.blank {
				return 1
			}
			return -1
		case a.isNum != b.isNum: // numbers before text in either direction
			if a.isNum {
				return -1
			}
			return 1
		case a.isNum && a.num != b.num:
			return flip(cmp.Compare(a.num, b.num))
		case !a.isNum && a.text != b.text:
			return flip(strings.Compare(a.text, b.text))
		}
		return a.ri - b.ri // ties keep file order
	})
	out := make([]int, n)
	for i, k := range keys {
		out[i] = k.ri
	}
	return out
}

// filterWords splits the filter on spaces. A row matches when every word shows
// up in one of its cells, so "nvidia q3 2025" finds Nvidia's rows for that quarter.
func filterWords(q string) []string {
	w := strings.Fields(q)
	return w[:min(len(w), 64)] // rowMatches keeps one bit per word
}

func rowMatches(rec []string, words []string, fold bool) bool {
	switch len(words) {
	case 0:
		return true
	case 1: // the usual case, kept to one pass with no bookkeeping
		for _, v := range rec {
			if fold {
				v = strings.ToLower(v)
			}
			if strings.Contains(v, words[0]) {
				return true
			}
		}
		return false
	}
	var found uint64
	all := uint64(1)<<len(words) - 1
	for _, v := range rec {
		if fold {
			v = strings.ToLower(v)
		}
		for i, w := range words {
			if found&(1<<i) == 0 && strings.Contains(v, w) {
				found |= 1 << i
			}
		}
		if found == all {
			return true
		}
	}
	return false
}

func (m *model) clampRow() {
	m.row = max(0, min(m.row, len(m.view)-1))
	h := m.bodyH()
	if m.row < m.top {
		m.top = m.row
	}
	if m.row >= m.top+h {
		m.top = m.row - h + 1
	}
	m.top = max(0, min(m.top, max(len(m.view)-h, 0)))
}

func (m *model) clampCol() {
	m.col = max(0, min(m.col, len(m.t.cols)-1))
	if m.col < m.left {
		m.left = m.col
	}
	for m.left < m.col {
		// Scroll until the cursor's column is whole, unless it is the only one showing.
		vc := m.visibleCols()
		if last := vc[len(vc)-1]; m.col < last.c || (m.col == last.c && (!last.partial || last.c == m.left)) {
			break
		}
		m.left++
	}
}

// fillRight scrolls back left when the last column is on screen with room to
// spare, as after the pane widens, so the new room shows columns instead of nothing.
func (m *model) fillRight() {
	lastWhole := func() bool {
		vc := m.visibleCols()
		last := vc[len(vc)-1]
		return last.c == len(m.t.cols)-1 && !last.partial
	}
	for m.left > 0 && lastWhole() {
		m.left--
		if !lastWhole() {
			m.left++
			return
		}
	}
}

func (m *model) say(s string) tea.Cmd {
	m.flashID++
	m.flash = s
	id := m.flashID
	return tea.Tick(1500*time.Millisecond, func(time.Time) tea.Msg { return flashDone(id) })
}

func (m *model) copy(v, what string) tea.Cmd {
	if strings.TrimSpace(v) == "" {
		return m.say(what + " is empty, nothing copied")
	}
	cmd := exec.Command("pbcopy")
	cmd.Stdin = strings.NewReader(v)
	if err := cmd.Run(); err != nil {
		return m.say("Couldn't reach the clipboard")
	}
	return m.say("Copied " + strings.ToLower(what))
}

// Update hands the message on, then retitles the pane if what it shows changed.
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	if t := m.wantTitle(); t != m.titled {
		m.titled = t
		cmd = tea.Batch(cmd, tea.SetWindowTitle(t))
	}
	return m, cmd
}

func (m *model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		first := m.h == 0
		m.w, m.h = msg.Width, msg.Height
		if m.t != nil {
			if first && m.row > 0 {
				m.top = m.row - m.bodyH()/3 // a row opened with +N gets a little context above it
			}
			m.clampRow()
			m.clampCol()
			m.fillRight()
		}
		return nil
	case flashDone:
		if int(msg) == m.flashID {
			m.flash = ""
		}
		return nil
	case themeChanged:
		m.retheming = false
		return tea.EnableMouseCellMotion
	case tea.MouseMsg:
		return m.mouse(msg)
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return tea.Quit
		}
		// Keys that arrive together (fast typing, a slow link) come as one event.
		// Outside a text box each letter is its own command, so play them one by one.
		if msg.Type == tea.KeyRunes && len(msg.Runes) > 1 && !msg.Paste && !m.typing() {
			var cmds []tea.Cmd
			for _, r := range msg.Runes {
				cmds = append(cmds, m.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}))
			}
			return tea.Batch(cmds...)
		}
		switch m.mode {
		case mPicker:
			return m.pickerKey(msg)
		case mHelp:
			m.mode = m.back
			return nil
		case mRecord:
			return m.recordKey(msg)
		case mColumn:
			return m.columnKey(msg)
		}
		return m.tableKey(msg)
	}
	if isSchemeReport(msg) && !m.retheming {
		m.retheming = true
		return retheme
	}
	return nil
}

// isSchemeReport spots the terminal's "theme is now light or dark" notice
// (CSI ? 997 ; n n). Bubble Tea v1 passes it through as an unnamed byte slice.
func isSchemeReport(msg tea.Msg) bool {
	v := reflect.ValueOf(msg)
	return v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 &&
		strings.HasPrefix(string(v.Bytes()), "\x1b[?997;")
}

// retheme hands the terminal back for a moment, reads its new colors and repaints.
func retheme() tea.Msg {
	_ = prog.ReleaseTerminal()
	adoptTerminalTheme()
	_ = prog.RestoreTerminal()
	return themeChanged{}
}

func (m *model) mouse(msg tea.MouseMsg) tea.Cmd {
	step := 0
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		step = -3
	case tea.MouseButtonWheelDown:
		step = 3
	case tea.MouseButtonLeft:
		if msg.Action != tea.MouseActionPress {
			return nil
		}
		switch m.mode {
		case mTable:
			if r := m.top + msg.Y - m.headTop(); msg.Y >= m.headTop() && r < len(m.view) {
				m.row = r
				if c := m.colAt(msg.X); c >= 0 {
					m.col = c
				}
				m.clampRow()
			}
		case mPicker:
			if i := m.pick.top + msg.Y - 4; msg.Y >= 4 && i < len(m.pick.shown) {
				m.pick.sel = i
			}
		}
		return nil
	}
	if step == 0 {
		return nil
	}
	switch m.mode {
	case mTable:
		m.row += step
		m.clampRow()
	case mRecord:
		m.field = max(0, min(m.field+step/3, len(m.t.cols)-1))
	case mPicker:
		m.pick.move(step / 3)
	}
	return nil
}

// emptyViewKeys still work when a filter leaves no rows.
var emptyViewKeys = map[string]bool{"/": true, ":": true, "esc": true, "q": true, "o": true, "?": true}

func (m *model) tableKey(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	if m.filtering {
		switch k {
		case "enter":
			m.filtering = false
		case "esc":
			m.filtering, m.query = false, ""
			m.refresh(false)
		case "backspace":
			if r := []rune(m.query); len(r) > 0 {
				m.query = string(r[:len(r)-1])
				m.refresh(false)
			}
		case "up", "down":
			m.filtering = false
			return m.tableKey(msg)
		default:
			if add := typed(msg.Runes); add != "" && (msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace) {
				m.query += add
				m.refresh(true)
			}
		}
		return nil
	}
	if m.jumping {
		return m.jumpKey(msg)
	}
	if len(m.view) == 0 && !emptyViewKeys[k] {
		return nil
	}
	switch k {
	case "q":
		return tea.Quit
	case "esc":
		if m.query != "" {
			m.query = ""
			m.refresh(false)
		}
	case "j", "down":
		m.row++
	case "k", "up":
		m.row--
	case "l", "right", "tab":
		m.col++
		m.clampCol()
	case "h", "left", "shift+tab":
		m.col--
		m.clampCol()
	case "0", "home":
		m.col = 0
		m.clampCol()
	case "$", "end":
		m.col = len(m.t.cols) - 1
		m.clampCol()
	case "g":
		m.row = 0
	case "G":
		m.row = len(m.view) - 1
	case "ctrl+d", "pgdown", " ":
		m.row += m.bodyH() / 2
		m.top += m.bodyH() / 2
	case "ctrl+u", "pgup":
		m.row -= m.bodyH() / 2
		m.top -= m.bodyH() / 2
	case "/":
		m.filtering = true
	case ":":
		m.jumping, m.jump, m.jumpMiss, m.jumpPick = true, "", "", 0
		m.jumpFrom = [4]int{m.row, m.top, m.col, m.left}
	case "s":
		// The first press puts what you usually want on top: the biggest number or the
		// latest date, or text from A. The second flips it, the third goes back to file order.
		first := 1
		if t := m.t.cols[m.col].typ; t == tNumber || t == tDate {
			first = 2
		}
		switch {
		case m.sortCol != m.col || m.sortDir == 0:
			m.sortCol, m.sortDir = m.col, first
		case m.sortDir == first:
			m.sortDir = 3 - first
		default:
			m.sortDir = 0
		}
		m.refresh(false)
		m.row, m.top = 0, 0 // the point of a sort is the top of the list
		return m.say(m.sortLabel())
	case "enter":
		m.mode, m.field, m.recTop = mRecord, m.col, 0
	case "i":
		m.openStats()
	case "y":
		return m.copy(m.t.rows[m.view[m.row]][m.col], "Cell")
	case "Y":
		return m.copy(strings.Join(m.t.rows[m.view[m.row]], "\t"), "Row")
	case "o":
		m.openPicker(".", "", "")
	case "?":
		m.back, m.mode = m.mode, mHelp
	}
	m.clampRow()
	return nil
}

// jumpKey runs the : prompt. Digits go to that row, anything else to the column
// whose name matches best. The cursor moves on every keystroke, so enter only
// confirms and esc goes back.
func (m *model) jumpKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.jumping = false
		m.row, m.top, m.col, m.left = m.jumpFrom[0], m.jumpFrom[1], m.jumpFrom[2], m.jumpFrom[3]
		return nil
	case "enter":
		m.jumping = false
		if m.jump == "" {
			return nil
		}
		if miss := m.jumpTo(m.jump); miss != "" {
			return m.say(miss)
		}
		return nil
	case "tab", "shift+tab":
		if n := len(colMatches(m.t.cols, m.jump)); n > 1 {
			step := 1
			if msg.String() == "shift+tab" {
				step = n - 1
			}
			m.jumpPick = (m.jumpPick + step) % n
		}
	case "backspace":
		if r := []rune(m.jump); len(r) > 0 {
			m.jump, m.jumpPick = string(r[:len(r)-1]), 0
		}
	default:
		if add := typed(msg.Runes); add != "" && (msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace) {
			m.jump, m.jumpPick = m.jump+add, 0
		}
	}
	m.row, m.top, m.col, m.left = m.jumpFrom[0], m.jumpFrom[1], m.jumpFrom[2], m.jumpFrom[3]
	m.jumpMiss = ""
	if m.jump != "" {
		m.jumpMiss = m.jumpTo(m.jump)
	}
	return nil
}

// jumpTo moves to a row number or a column name and says why when it can't.
func (m *model) jumpTo(q string) string {
	q = strings.TrimSpace(q)
	if n, err := strconv.Atoi(q); err == nil {
		return m.gotoRow(n)
	}
	cs := colMatches(m.t.cols, q)
	if len(cs) == 0 {
		return "No column called " + q
	}
	m.col = cs[m.jumpPick%len(cs)]
	m.clampCol()
	return ""
}

// gotoRow puts the cursor on the file's row n, as numbered in the gutter, with
// the row a third of the way down the pane. n of -1 is the last row in view.
func (m *model) gotoRow(n int) string {
	if n == -1 {
		m.row = len(m.view) - 1
		m.clampRow()
		return ""
	}
	if n < 1 || n > len(m.t.rows) {
		return "The file has " + plural(len(m.t.rows), "row", "rows")
	}
	// The view is sorted and filtered, so look for the row rather than index it.
	for vi, ri := range m.view {
		if ri == n-1 {
			m.row = vi
			if m.h > 0 && (vi < m.top || vi >= m.top+m.bodyH()) {
				m.top = vi - m.bodyH()/3
			}
			m.clampRow()
			return ""
		}
	}
	return fmt.Sprintf("Row %s is hidden by the filter", formatNum(float64(n)))
}

// findCol picks the column q points at: the first of colMatches, or -1.
func findCol(cols []column, q string) int {
	if cs := colMatches(cols, q); len(cs) > 0 {
		return cs[0]
	}
	return -1
}

// colMatches lists every column q could mean, best first, ignoring case: a name
// that is exactly q, then column number q counted from 1, then names that start
// with q, then names that contain it.
func colMatches(cols []column, q string) []int {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	n, err := strconv.Atoi(q)
	var out []int
	seen := make([]bool, len(cols))
	for _, test := range []func(int, string) bool{
		func(_ int, name string) bool { return name == q },
		func(c int, _ string) bool { return err == nil && c == n-1 },
		func(_ int, name string) bool { return strings.HasPrefix(name, q) },
		func(_ int, name string) bool { return strings.Contains(name, q) },
	} {
		for c, col := range cols {
			if !seen[c] && test(c, strings.ToLower(col.name)) {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}

// startAt applies +N and -c from the command line and returns any note for the status bar.
func (m *model) startAt(row int, col string) string {
	var notes []string
	if col != "" {
		if c := findCol(m.t.cols, col); c >= 0 {
			m.col = c
		} else {
			notes = append(notes, "No column called "+clean(col))
		}
	}
	if row != 0 {
		if miss := m.gotoRow(row); miss != "" {
			notes = append(notes, miss)
		}
	}
	return strings.Join(notes, "; ")
}

func (m *model) sortLabel() string {
	if m.sortDir == 0 {
		return "Back to file order"
	}
	ways := [2]string{"A to Z", "Z to A"}
	switch m.t.cols[m.sortCol].typ {
	case tNumber:
		ways = [2]string{"smallest first", "biggest first"}
	case tDate:
		ways = [2]string{"oldest first", "newest first"}
	}
	return "Sorted by " + m.t.cols[m.sortCol].name + ", " + ways[m.sortDir-1]
}

func (m *model) recordKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "enter", "q":
		m.mode = mTable
		m.col = m.field
		m.clampCol()
	case "j", "down", "tab":
		m.field = min(m.field+1, len(m.t.cols)-1)
	case "k", "up", "shift+tab":
		m.field = max(m.field-1, 0)
	case "l", "right", "n":
		m.row = min(m.row+1, len(m.view)-1)
		m.recTop = 0
	case "h", "left", "p":
		m.row = max(m.row-1, 0)
		m.recTop = 0
	case "g":
		m.field = 0
	case "G":
		m.field = len(m.t.cols) - 1
	case "y":
		return m.copy(m.t.rows[m.view[m.row]][m.field], "Value")
	case "Y":
		return m.copy(strings.Join(m.t.rows[m.view[m.row]], "\t"), "Row")
	case "i":
		m.col = m.field
		m.openStats()
	case "?":
		m.back, m.mode = m.mode, mHelp
	}
	m.clampRow()
	return nil
}

// openStats shows the cursor's column. Stats are kept per column until the view
// changes, so stepping back and forth across columns doesn't count them again.
func (m *model) openStats() {
	s, ok := m.statsFor[m.col]
	if !ok {
		st := computeStats(m.t, m.view, m.col)
		s = &st
		if m.statsFor == nil {
			m.statsFor = map[int]*colStats{}
		}
		m.statsFor[m.col] = s
	}
	m.stats, m.statsCol, m.mode = s, m.col, mColumn
}

func (m *model) columnKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "i", "q", "enter":
		m.mode = mTable
		m.clampCol()
	case "l", "right", "tab", "j", "down":
		m.col = min(m.col+1, len(m.t.cols)-1)
		m.openStats()
	case "h", "left", "shift+tab", "k", "up":
		m.col = max(m.col-1, 0)
		m.openStats()
	case "?":
		m.back, m.mode = m.mode, mHelp
	}
	return nil
}

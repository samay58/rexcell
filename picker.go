package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

type pickFile struct {
	rel  string // path under the root, as on disk
	show string // the same path, safe to draw
	size int64
	mod  time.Time
}

type picker struct {
	root     string
	files    []pickFile
	shown    []pickFile
	query    string
	sel, top int
	err      string
}

var tableExt = map[string]bool{".csv": true, ".tsv": true, ".tab": true, ".psv": true}

var skipDir = map[string]bool{"node_modules": true, "vendor": true, "target": true, "dist": true, "build": true, "__pycache__": true}

// The walk stops at whichever limit comes first, so opening the picker on a
// home folder stays quick: on ~ an unbounded walk took a second and 164 MB.
const (
	maxPickFiles   = 3000
	maxPickVisits  = 50000
	maxPickWalking = 400 * time.Millisecond
)

// openPicker lists the tables under root. hint pre-fills the search when it
// matches something, and why, when set, says in the status bar what went wrong.
func (m *model) openPicker(root, hint, why string) {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	p := &picker{root: abs, err: why}
	visits, began := 0, time.Now()
	_ = filepath.WalkDir(abs, func(path string, d fs.DirEntry, err error) error {
		if visits++; visits > maxPickVisits || (visits%256 == 0 && time.Since(began) > maxPickWalking) {
			return fs.SkipAll
		}
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(abs, path)
		if d.IsDir() {
			if path != abs && (strings.HasPrefix(d.Name(), ".") || skipDir[d.Name()] || strings.Count(rel, string(os.PathSeparator)) >= 5) {
				return filepath.SkipDir
			}
			return nil
		}
		if !tableExt[strings.ToLower(filepath.Ext(path))] {
			return nil
		}
		// A symlink is followed, so a linked table shows its own size and age.
		info, err := d.Info()
		if d.Type()&fs.ModeSymlink != 0 {
			info, err = os.Stat(path)
		}
		if err == nil && info.Mode().IsRegular() {
			p.files = append(p.files, pickFile{rel, clean(rel), info.Size(), info.ModTime()})
		}
		if len(p.files) >= maxPickFiles {
			return fs.SkipAll
		}
		return nil
	})
	sort.Slice(p.files, func(i, j int) bool { return p.files[i].mod.After(p.files[j].mod) })
	if p.query = typed([]rune(hint)); p.query != "" {
		if p.filter(); len(p.shown) == 0 {
			p.query = ""
		}
	}
	p.filter()
	m.pick = p
	m.mode = mPicker
}

func (p *picker) filter() {
	q := strings.ToLower(p.query)
	type scored struct {
		f     pickFile
		score int
	}
	var hits []scored
	for _, f := range p.files {
		path := strings.ToLower(f.show)
		base := strings.ToLower(filepath.Base(f.show))
		s := 0
		switch {
		case q == "":
			s = 1
		case strings.HasPrefix(base, q):
			s = 4
		case strings.Contains(base, q):
			s = 3
		case strings.Contains(path, q):
			s = 2
		case subsequence(path, q):
			s = 1
		}
		if s > 0 {
			hits = append(hits, scored{f, s})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	p.shown = p.shown[:0]
	for _, h := range hits {
		p.shown = append(p.shown, h.f)
	}
	p.sel, p.top = 0, 0
}

func subsequence(s, q string) bool {
	i := 0
	for _, r := range s {
		if i < len(q) && r == rune(q[i]) {
			i++
		}
	}
	return i == len(q)
}

func (p *picker) move(d int) {
	p.sel = max(0, min(p.sel+d, len(p.shown)-1))
}

func (m *model) pickerKey(msg tea.KeyMsg) tea.Cmd {
	p := m.pick
	switch msg.String() {
	case "esc":
		if p.query != "" {
			p.query = ""
			p.filter()
			return nil
		}
		if m.t != nil {
			m.mode = mTable
			return nil
		}
		return tea.Quit
	case "up", "ctrl+p", "ctrl+k", "shift+tab":
		p.move(-1)
	case "down", "ctrl+n", "ctrl+j", "tab":
		p.move(1)
	case "pgup":
		p.move(-m.bodyH())
	case "pgdown":
		p.move(m.bodyH())
	case "backspace":
		if r := []rune(p.query); len(r) > 0 {
			p.query = string(r[:len(r)-1])
			p.filter()
		}
	case "enter":
		if len(p.shown) == 0 {
			return nil
		}
		f := p.shown[p.sel]
		t, err := load(filepath.Join(p.root, f.rel))
		if err != nil {
			p.err = friendly(err, f.rel)
			return nil
		}
		t.name = f.show
		m.setTable(t)
		m.clampCol()
	default:
		if add := typed(msg.Runes); add != "" && (msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace) {
			p.query += add
			p.err = ""
			p.filter()
		}
	}
	return nil
}

func (m *model) viewPicker() string {
	p := m.pick
	var b strings.Builder
	pad := spaces(m.margin())
	title := bold(cText, "Open a table")
	where := keepTail(clean(tildify(p.root)), max(m.w-m.margin()*2-20, 10))
	b.WriteString(pad + title + spaces(m.w-m.margin()*2-lipgloss.Width(title)-runewidth.StringWidth(where)) + paint(cMuted, where) + "\n\n")

	prompt := paint(cAccent, "› ") + paint(cText, p.query) + paint(cAccent, "▏")
	if p.query == "" {
		prompt += paint(cDim, " type to narrow")
	}
	b.WriteString(pad + prompt + "\n\n")

	h := max(m.h-5, 1)
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+h {
		p.top = p.sel - h + 1
	}
	if len(p.shown) == 0 {
		if p.query == "" {
			// The mark dozes where there is nothing to read.
			b.WriteString(m.emptyState("No CSV or TSV files under this folder.", h, markLines(true)...))
		} else {
			b.WriteString(m.emptyState(fmt.Sprintf("Nothing matches “%s”. Esc clears it.", p.query), h))
		}
	} else {
		now := time.Now()
		for i := 0; i < h; i++ {
			j := p.top + i
			if j >= len(p.shown) {
				b.WriteString("\n")
				continue
			}
			f := p.shown[j]
			cur := j == p.sel
			var bg lipgloss.TerminalColor = none
			if cur {
				bg = cRowBg
			}
			meta := fmt.Sprintf("%7s   %-12s", humanBytes(f.size), ago(now, f.mod))
			room := m.w - m.margin()*2 - runewidth.StringWidth(meta) - m.gap()
			dir, base := filepath.Split(f.show)
			base = runewidth.Truncate(base, room, "…")
			dir = keepTail(dir, max(room-runewidth.StringWidth(base), 0))
			nameSt := fg(cText, bg)
			if cur {
				nameSt = nameSt.Foreground(cAccent).Bold(true)
			}
			left := fg(none, bg).Render(pad) + fg(cMuted, bg).Render(dir) + nameSt.Render(base)
			line := left + fg(none, bg).Render(spaces(m.w-m.margin()-lipgloss.Width(left)-runewidth.StringWidth(meta))) + fg(cMuted, bg).Render(meta)
			b.WriteString(m.fill(line, bg) + "\n")
		}
	}
	left := paint(cMuted, plural(len(p.shown), "file", "files"))
	if p.err != "" {
		left = paint(cAccent, p.err)
	}
	quit := "quit"
	if m.t != nil {
		quit = "back"
	}
	b.WriteString(m.statusBar(left, [][2]string{{"↑↓", "choose"}, {"⏎", "open"}, {"esc", quit}}))
	return b.String()
}

// keepTail shortens a path from the left, so the part nearest the file survives.
func keepTail(s string, w int) string {
	sw := runewidth.StringWidth(s)
	if sw <= w {
		return s
	}
	if w <= 1 {
		return ""
	}
	return runewidth.TruncateLeft(s, sw-w+1, "…")
}

func tildify(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home) {
		return "~" + p[len(home):]
	}
	return p
}

func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	case d < 48*time.Hour:
		return "yesterday"
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%d days ago", int(d.Hours()/24))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%d wk ago", int(d.Hours()/24/7))
	case t.Year() == now.Year():
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2006")
}

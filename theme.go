package main

import (
	"os"
	"regexp"
	"strconv"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
	"github.com/lucasb-eyer/go-colorful"
	"golang.org/x/sys/unix"
)

// The palette: ink for data, three greys that recede, one row tint, one accent.
// The greys are mixed from the terminal's own foreground and background, so the
// viewer sits inside whatever Rex theme is set. These adaptive values are the
// fallback for terminals that don't answer the color queries.
var (
	cText   lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#1d1c1a", Dark: "#e8e6e1"}
	cMuted  lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#77736b", Dark: "#8f8b83"}
	cDim    lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#8f8b83", Dark: "#76736c"}
	cFaint  lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#dedad2", Dark: "#34322f"}
	cRowBg  lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#efebe3", Dark: "#272624"}
	cAccent lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#b4532a", Dark: "#e39a72"}
	none                           = lipgloss.NoColor{}
)

// The accent is the one color that belongs to the app, not the theme.
var accentLight, accentDark = colorful.Color{R: 0.706, G: 0.325, B: 0.165}, colorful.Color{R: 0.890, G: 0.604, B: 0.447}

// adoptTerminalTheme asks the terminal about its colors and, when it answers,
// rebuilds the greys from them. Rex answers the light-or-dark question and the
// ANSI palette but not the direct foreground and background questions, so the
// palette stands in for those: in a dark theme color 0 sits near the background
// and color 7 near the text, and the other way round in a light one.
func adoptTerminalTheme() {
	r := queryTerminal()
	dark := true
	switch {
	case r.scheme != 0:
		dark = r.scheme == 1
	case r.bg != nil:
		l, _, _ := r.bg.Lab()
		dark = l < 0.5
	}
	lipgloss.SetHasDarkBackground(dark)

	fg, bg := r.fg, r.bg
	if fg == nil || bg == nil {
		lo, ok0 := r.palette[0]
		hi, ok7 := r.palette[7]
		if white, ok := r.palette[15]; ok && !dark {
			hi = white
		}
		if !ok0 || !ok7 {
			return // keep the adaptive fallback, now told the right mode
		}
		if dark {
			bg, fg = &lo, &hi
		} else {
			bg, fg = &hi, &lo
		}
	}
	mix := func(t float64) lipgloss.TerminalColor { return lipgloss.Color(bg.BlendLab(*fg, t).Clamped().Hex()) }
	cText = lipgloss.NoColor{} // the terminal's own text color, exactly
	// Labels must stay readable (4.5:1) and row numbers legible (3:1) on any theme,
	// so those two greys move toward the text until they reach their contrast.
	cMuted = mix(reach(*bg, *fg, 0.58, 4.5))
	cDim = mix(reach(*bg, *fg, 0.38, 3))
	cFaint = mix(0.18)
	cRowBg = mix(0.08)
	if dark {
		cAccent = lipgloss.Color(accentDark.Hex())
	} else {
		cAccent = lipgloss.Color(accentLight.Hex())
	}
}

// reach returns the smallest blend of bg toward fg, from t up, that meets the target contrast.
func reach(bg, fg colorful.Color, t, target float64) float64 {
	for ; t < 1; t += 0.02 {
		if contrast(bg.BlendLab(fg, t).Clamped(), bg) >= target {
			return t
		}
	}
	return 1
}

// contrast is the WCAG ratio between two colors, from 1 to 21.
func contrast(a, b colorful.Color) float64 {
	lum := func(c colorful.Color) float64 {
		r, g, b := c.LinearRgb()
		return 0.2126*r + 0.7152*g + 0.0722*b
	}
	la, lb := lum(a), lum(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

type termReply struct {
	fg, bg  *colorful.Color
	palette map[int]colorful.Color
	scheme  int // 1 dark, 2 light, 0 unknown
}

var (
	oscColor = regexp.MustCompile(`\x1b\](10|11|4;(\d+));rgb:([0-9a-fA-F]+)/([0-9a-fA-F]+)/([0-9a-fA-F]+)`)
	schemeRe = regexp.MustCompile(`\x1b\[\?997;([12])n`)
	daReply  = regexp.MustCompile(`\x1b\[\?[0-9;]*c`)
)

// queryTerminal asks for the text and background colors (OSC 10, 11), palette
// colors 0, 7 and 15 (OSC 4) and light or dark (CSI ?996n), then a
// device-attributes request. Every terminal answers that last one, so reading
// stops there instead of waiting out the timeout.
func queryTerminal() termReply {
	r := termReply{palette: map[int]colorful.Color{}}
	if os.Getenv("NO_COLOR") != "" {
		return r
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return r
	}
	defer tty.Close()
	fd := int(tty.Fd())
	state, err := term.MakeRaw(tty.Fd())
	if err != nil {
		return r
	}
	defer term.Restore(tty.Fd(), state)

	q := "\x1b]10;?\x1b\\\x1b]11;?\x1b\\\x1b]4;0;?\x1b\\\x1b]4;7;?\x1b\\\x1b]4;15;?\x1b\\\x1b[?996n\x1b[c"
	if _, err := tty.WriteString(q); err != nil {
		return r
	}
	var got []byte
	buf := make([]byte, 512)
	deadline := time.Now().Add(250 * time.Millisecond)
	for time.Now().Before(deadline) {
		var set unix.FdSet
		set.Set(fd)
		tv := unix.NsecToTimeval(time.Until(deadline).Nanoseconds())
		if n, err := unix.Select(fd+1, &set, nil, nil, &tv); err != nil || n == 0 {
			break
		}
		n, err := unix.Read(fd, buf)
		if err != nil || n <= 0 {
			break
		}
		got = append(got, buf[:n]...)
		if daReply.Match(got) {
			break
		}
	}
	for _, m := range oscColor.FindAllSubmatch(got, -1) {
		c := colorful.Color{R: hexChannel(m[3]), G: hexChannel(m[4]), B: hexChannel(m[5])}
		switch string(m[1]) {
		case "10":
			r.fg = &c
		case "11":
			r.bg = &c
		default:
			i, _ := strconv.Atoi(string(m[2]))
			r.palette[i] = c
		}
	}
	if m := schemeRe.FindSubmatch(got); m != nil {
		r.scheme = int(m[1][0] - '0')
	}
	return r
}

// hexChannel reads one channel of an X11 rgb: color, which may have 1 to 4 hex digits.
func hexChannel(h []byte) float64 {
	v, err := strconv.ParseUint(string(h), 16, 32)
	if err != nil {
		return 0
	}
	return float64(v) / float64(uint64(1)<<(4*len(h))-1)
}

package main

import (
	"os"
	"testing"
)

// BenchmarkBigFile times the big-file paths: load, a filter keystroke and a numeric sort.
// Point RX_BIG at a large CSV; it skips without one.
func BenchmarkBigFile(b *testing.B) {
	path := os.Getenv("RX_BIG")
	if path == "" {
		b.Skip("set RX_BIG to a large CSV")
	}
	var t *table
	b.Run("load", func(b *testing.B) {
		for range b.N {
			t, _ = load(path)
		}
	})
	m := &model{h: 40, w: 120}
	m.setTable(t)
	// A keystroke that narrows, and a backspace that widens again.
	b.Run("type", func(b *testing.B) {
		for i := range b.N {
			m.query = []string{"b", "br", "bro", "broo"}[i%4]
			m.refresh(i%4 != 0)
		}
	})
	b.Run("backspace", func(b *testing.B) {
		for range b.N {
			m.query = "bro"
			m.refresh(false)
		}
	})
	m.query = ""
	b.Run("sort", func(b *testing.B) {
		for range b.N {
			m.sortCol, m.sortDir, m.order = 6, 1, nil // drop the cache to time a real sort
			m.refresh(false)
		}
	})
	b.Run("stats", func(b *testing.B) {
		for range b.N {
			computeStats(t, m.view, 6)
		}
	})
}

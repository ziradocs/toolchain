// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package htmlcomment

import (
	"strings"
	"testing"
	"time"
)

func TestBlock(t *testing.T) {
	for _, c := range []struct {
		text string
		end  int // -1: no es un comentario de bloque
	}{
		{"<!-- a -->", 0},
		{"  <!-- a --> <!-- b -->  ", 0},
		{"<!-->", 0},
		{"<!--->", 0},
		{"<!-- a\n\n# b\n-->\nc", 3},
		{"<!-- a\nb --> c\nd", 1},
		{"<!-- a --> <!-- b\nc --> d", 1},
		{"<!-- a\n--> <!-- b\n-->", 2},
		{"<!-- a --> b", -1},
		{"<!-- a", -1},
		{"<!-- a\n--> <!-- b", -1},
		{"a <!-- b -->", -1},
	} {
		end, ok := new(Index).Block(strings.Split(c.text, "\n"), 0)
		if !ok {
			end = -1
		}
		if end != c.end {
			t.Errorf("%q: %d, quiero %d", c.text, end, c.end)
		}
	}
	if _, ok := (&Index{Stop: func(l string) bool { return l == "FIN" }}).Block([]string{"<!--", "FIN", "-->"}, 0); ok {
		t.Error("un comentario pasa de Stop")
	}
}

func TestText(t *testing.T) {
	if got := Text([]string{"  <!-- a", "    b  ", "   ", " c --> "}); got != "<!-- a\n  b  \n\nc -->" {
		t.Errorf("%q", got)
	}
}

// Muchas aperturas sin cierre no recorren el documento una vez cada una.
func TestBlockIsLinear(t *testing.T) {
	run := func(n int) time.Duration {
		lines := make([]string, n)
		for i := range lines {
			lines[i] = "<!-- a"
		}
		best := time.Hour
		for range 3 {
			x := new(Index)
			start := time.Now()
			for i := range lines {
				if _, ok := x.Block(lines, i); ok {
					t.Fatal("cierra")
				}
			}
			best = min(best, time.Since(start))
		}
		return best
	}
	small, large := run(20_000), run(160_000)
	if large > 40*small+20*time.Millisecond {
		t.Errorf("8 veces más líneas tardan %v contra %v", large, small)
	}
}

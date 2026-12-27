// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package footnotes

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// marksOf resume scan: las referencias, con "@" si van en una liga, y las
// aperturas con "=".
func marksOf(text string, kind Kind) []string {
	refs, openings := scan(text, kind)
	var out []string
	for _, m := range refs {
		s := m.label
		if m.inLink {
			s += "@"
		}
		out = append(out, s)
	}
	for _, m := range openings {
		out = append(out, "="+m.label)
	}
	return out
}

func TestScan(t *testing.T) {
	for _, c := range []struct {
		text string
		kind Kind
		want string
	}{
		{"uno[^1] y [^Dos_2], tres[^ñandú].", Lines, "1 Dos_2 ñandú"},
		{"juntas[^1][^2] entre [[^3]]", Lines, "1 2 3"},
		{"[^] [^a b] [^a[b] [^a`b`] [^sin", Lines, ""},
		{"`[^1]` y ``a ` [^2]`` y `suelta [^3]", Lines, "3"},
		{"\\`[^1]\\`", Lines, "1"},
		// Ligas e imágenes.
		{"[^1](https://x.mx) y [^2]{.danger} y [^3]{lang=en}", Lines, ""},
		{"[a [^1](https://x.mx)", Lines, ""},
		{"![^1](a.png) ![a [^2] b](a.png) ![c](a[^3].png)", Lines, ""},
		{"[ver [^1] aquí](https://x.mx) y [^2]", Lines, "1@ 2"},
		{"[ver](https://x.mx/[^1]) [ver](u \"t [^2]\")", Lines, ""},
		{"[![alt](a.png) [^1]](https://x.mx)", Lines, "1@"},
		{"[ver][^1] ([^2]) [^3](sin cerrar", Lines, "1 2 3"},
		{"[rojo[^1]]{.danger}", Lines, "1"},
		// Definiciones.
		{"[^1]: texto[^2]", Lines, "2 =1"},
		{"dice[^1]: que sí", Lines, "1"},
		{"a\n  [^1]: b", Lines, "=1"},
		{"- [^1]: b", Prose, "=1"},
		// Unidades.
		{"a `b\nc[^1]` d", Lines, "1"},
		{"a `b\nc[^1]` d", Line, ""},
		{"- a `b\n  c[^1]` d\n- e[^2]", Prose, "2"},
		{"a `b\nc[^1]` d", Prose, "1"},
		{"```\n[^1]\n```\n[^2]\n~~~\n[^3]\n~~~", Prose, "2"},
	} {
		if got := strings.Join(marksOf(c.text, c.kind), " "); got != c.want {
			t.Errorf("scan(%q, %d) = %q, se esperaba %q", c.text, c.kind, got, c.want)
		}
	}
}

// Los índices apuntan a la marca, también en la segunda línea y después de
// texto de varios bytes.
func TestScanOffsets(t *testing.T) {
	text := "ñandú[^1]\n- á `[^x]` [b [^2]](u)\n  sigue[^3]"
	for _, kind := range []Kind{Lines, Prose} {
		refs, _ := scan(text, kind)
		var got []string
		for _, m := range refs {
			got = append(got, text[m.start:m.end])
		}
		if want := []string{"[^1]", "[^2]", "[^3]"}; !slices.Equal(got, want) {
			t.Errorf("%d: %v", kind, got)
		}
	}
}

// Miles de marcas, cerradas o no, cuestan en proporción al largo.
func TestScanLinear(t *testing.T) {
	for name, unit := range map[string]string{
		"referencias":    "a[^1] ",
		"sin cerrar":     "[^a",
		"liga abierta":   "[^1](a",
		"liga en liga":   "[a [^1] b](",
		"imagen abierta": "![a [^1](",
		"backticks":      "[^1]``` ` ",
		"clase":          "[^1]{.a",
		"ligas":          "[a[^1]](u) ",
		"definiciones":   "[^1]: a\n",
	} {
		cost := func(n int) time.Duration {
			text := strings.Repeat(unit, n)
			best := time.Hour
			for range 3 {
				start := time.Now()
				scan(text, Lines)
				best = min(best, time.Since(start))
			}
			return best
		}
		small, large := cost(4000), cost(32000)
		if large > 100*time.Millisecond && large > 24*small {
			t.Errorf("%s: 4000 → %v, 32000 → %v", name, small, large)
		}
	}
}

func FuzzScan(f *testing.F) {
	f.Add("a[^1] [b [^2] c](u) `x`")
	f.Fuzz(func(t *testing.T, text string) {
		for _, kind := range []Kind{Lines, Line, Prose} {
			refs, openings := scan(text, kind)
			last := 0
			for _, m := range refs {
				if m.start < last || text[m.start:m.end] != fmt.Sprintf("[^%s]", m.label) {
					t.Fatalf("%q: %+v", text, m)
				}
				last = m.end
			}
			for _, m := range openings {
				if text[m.start:m.end] != fmt.Sprintf("[^%s]", m.label) {
					t.Fatalf("%q: %+v", text, m)
				}
			}
		}
	})
}

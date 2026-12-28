// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// linearInputs (las mismas de internal/inlinelink) son las líneas que eran cuadráticas (o casi) en v2.49.2: una
// apertura cuyo destino no cierra repetida, con y sin paréntesis, escapes,
// títulos, atributos de imagen y etiquetas sin "]".
var linearInputs = map[string]func(n int) string{
	"[a](b":               func(n int) string { return strings.Repeat("[a](b", n) },
	"[a](b (c + )":        func(n int) string { return strings.Repeat("[a](b (c ", n) + ")" },
	"[a](b&c":             func(n int) string { return strings.Repeat("[a](b&c ", n) },
	"[[[ ](b":             func(n int) string { return strings.Repeat("[", n) + "](b" },
	"![a](b){a=":          func(n int) string { return strings.Repeat("![a](b){a=", n) },
	"![a](b){a=x + !}":    func(n int) string { return strings.Repeat("![a](b){a=x", n) + " !}" },
	"![a](b":              func(n int) string { return strings.Repeat("![a](b", n) },
	"![[a](b":             func(n int) string { return strings.Repeat("![[a](b", n) },
	"[x](":                func(n int) string { return strings.Repeat("[x](", n) },
	`[a](b\(`:             func(n int) string { return strings.Repeat(`[a](b\(`, n) },
	"[a](`b":              func(n int) string { return strings.Repeat("[a](`b", n) },
	"[a](<b":              func(n int) string { return strings.Repeat("[a](<b", n) },
	`[a](b "x`:            func(n int) string { return strings.Repeat(`[a](b "x`, n) },
	"[a]( + ))) x":        func(n int) string { return strings.Repeat("[a](", n) + strings.Repeat(")", n) + " x" },
	"válidos":             func(n int) string { return strings.Repeat("[a](https://x.com/p?a=1&b=2) ", n) },
	"imágenes con título": func(n int) string { return strings.Repeat(`![a](<mi dir/a.png> "t") `, n) },
	"rutas con espacios":  func(n int) string { return strings.Repeat("[a](mi página.html) ", n) },
	"paréntesis":          func(n int) string { return strings.Repeat("[a](b (c ", n) },
	"énfasis":             func(n int) string { return strings.Repeat(`*a ![i](x*y.png "*t*") [b](u*v) `, n) },
}

// bestOf devuelve el menor de k tiempos de f, cada uno después de un GC: el
// mínimo es lo que tarda f cuando nada la interrumpe, que es lo que se
// compara entre tamaños.
func bestOf(k int, f func()) time.Duration {
	best := time.Duration(1 << 62)
	for i := 0; i < k; i++ {
		runtime.GC()
		start := time.Now()
		f()
		if d := time.Since(start); d < best {
			best = d
		}
	}
	return best
}

// TestInlineLinksScaleLinearly mide el pipeline completo (HTML y LINK001)
// sobre las líneas de linearInputs, con n y con 4n: lineal da ~4x y
// cuadrático ~16x, así que el umbral de 10x deja margen de sobra para el
// ruido de una máquina cargada sin dejar pasar un caso cuadrático. n se
// calibra para que la medida chica dure al menos unos milisegundos (la
// resolución del reloj no pesa), y una comparación que falla se repite antes
// de reportarla: una pausa ajena puede inflar una medida, no las tres. La
// prueba que no depende del tiempo es TestLinkFinderStepsAreLinear.
func TestInlineLinksScaleLinearly(t *testing.T) {
	if testing.Short() {
		t.Skip("mide tiempos")
	}
	fns := []struct {
		name string
		run  func(string)
	}{
		{"ProcessInlineMarkdownSecure", func(s string) { ProcessInlineMarkdownSecure(s) }},
		{"FindInlineLinks", func(s string) { FindInlineLinks(s) }},
	}
	for name, gen := range linearInputs {
		for _, fn := range fns {
			n := 250
			for n < 32000 && bestOf(3, func() { fn.run(gen(n)) }) < 3*time.Millisecond {
				n *= 2
			}
			small, large := gen(n), gen(4*n)
			var t1, t4 time.Duration
			ok := false
			for attempt := 0; attempt < 3 && !ok; attempt++ {
				t1 = bestOf(5, func() { fn.run(small) })
				t4 = bestOf(5, func() { fn.run(large) })
				ok = t4 < 10*t1
			}
			if !ok {
				t.Errorf("%s/%s: %v con n=%d y %v con 4n (más que lineal)", name, fn.name, t1, n, t4)
			}
		}
	}
}

func BenchmarkInlineLinksLine(b *testing.B) {
	line := strings.Repeat("[a](https://x.com/p?a=1&b=2) y ![i](<mi dir/a.png> \"t\") ", 2000)
	b.SetBytes(int64(len(line)))
	for i := 0; i < b.N; i++ {
		ProcessInlineMarkdownSecure(line)
	}
}

func BenchmarkLinkFinderPathological(b *testing.B) {
	for _, name := range []string{"[a](b", "[a](b (c + )", "[a](b&c", "[[[ ](b", "![a](b){a=", "válidos"} {
		line := linearInputs[name](20000)
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(line)))
			for i := 0; i < b.N; i++ {
				ProcessInlineMarkdownSecure(line)
			}
		})
	}
}

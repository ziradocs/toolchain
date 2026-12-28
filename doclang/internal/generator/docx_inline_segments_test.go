// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"go.ziradocs.com/core/v2/renderer"
)

// docxInlineLinkDests son los destinos de los links de nodes, también los que
// están adentro de otro formato.
func docxInlineLinkDests(nodes []docxInlineNode) []string {
	var out []string
	for _, n := range nodes {
		if n.kind == docxInlineLink {
			out = append(out, n.arg)
		}
		out = append(out, docxInlineLinkDests(n.children)...)
	}
	return out
}

// Un code span que corta una imagen no se traga los links que siguen: el
// "![" del código no abre ninguna imagen.
func TestDocxInlineCodeSpanCutsImage(t *testing.T) {
	for _, s := range []string{
		"El prefijo `![` abre una imagen; ver [la guía](https://e.com/g).",
		"a``b![c``d[l](u)",
		// Un backtick escapado o un code span doble antes no corre el
		// emparejamiento.
		"Con ``a`b`` se muestra un backtick y con `![` empieza una imagen como ![logo](img.png); ver la `sintaxis` en [la guía](https://d.example).",
		"Usa \\` y `![` así: ![logo](img.png) `code` [la guía](https://g7.example).",
		"Escapa con \\`. Usa `![` ![captura](img.png) y luego [la `guía`](https://g4.example).",
		"Un \\` suelto no abre código; `![` tampoco abre imagen si está en código: ![ok](img.png) [link](https://g9.example) y [otro `x`](https://g10.example).",
	} {
		k := strings.LastIndex(s, "](")
		want := s[k+2 : k+2+strings.IndexByte(s[k+2:], ')')]
		got := docxInlineLinkDests(docxParseInline(s))
		if len(got) == 0 || got[len(got)-1] != want {
			t.Errorf("%q: sin el link a %s: %q", s, want, got)
		}
	}
}

// Los links del DOCX son los del HTML (renderer.FindInlineLinks), también con
// code spans que abren imágenes o que llevan la sintaxis de un destino.
func TestDocxInlineLinksMatchHTMLWithCodeSpans(t *testing.T) {
	for _, s := range []string{
		"\"`b[t]{lang=fr}![a](b c)`![`>*{\\]<`>[l](u) [l](u){a**![k]{.kbd}![a](i.png){width=3}=",
		"[a](b{width=3}`![`)[l](u)[l](u)",
		"![a](b c)*a{`{([g](https://e.com/g){width=3}[g](https://e.com/g)\\=\\[k]{.kbd}`![`\"<)x**x){width=3}[l](u))\"",
		"[a `](x)` b](https://x.com)",
		"**x ![a** [l](u)](b)",
		"[[k]{.kbd}](u) [![i](a.png)](v) [a [b](w)",
	} {
		got := docxInlineLinkDests(docxParseInline(s))
		for i := range got {
			got[i] = strings.ReplaceAll(got[i], "`", "")
		}
		var want []string
		for _, l := range renderer.FindInlineLinks(s) {
			if !l.Image && !l.Dropped {
				want = append(want, strings.NewReplacer("<code>", "", "</code>", "").Replace(l.Destination))
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: links del DOCX %q, del HTML %q", s, got, want)
		}
	}
}

// parseTime es el mejor tiempo de docxParseInline(s) en varias vueltas.
func parseTime(s string, tries int) time.Duration {
	best := time.Duration(1 << 62)
	for range tries {
		start := time.Now()
		docxParseInline(s)
		best = min(best, time.Since(start))
	}
	return best
}

// docxParseInline es lineal: con 4n tarda ~4 veces lo de n, también con
// renglones adversos de un solo carácter y con delimitadores que se cruzan.
func TestDocxParseInlineScalesLinearly(t *testing.T) {
	if testing.Short() {
		t.Skip("mide tiempos")
	}
	repeat := func(s string) func(n int) string {
		return func(n int) string { return strings.Repeat(s, n/len(s)) }
	}
	for name, gen := range map[string]func(n int) string{
		"tramos":                      repeat("Texto [a](https://e.com/p?a=1&b=2) y ![i](img/a.png \"t\") *é* "),
		"[a](b":                       repeat("[a](b"),
		"![a](b){a=":                  repeat("![a](b){a="),
		"énfasis y links":             repeat("*a* [b](c) "),
		"imagen cortada":              repeat("**x ![a**](b) "),
		"código que corta una imagen": repeat("`![`](u) "),
		"*":                           repeat("*"),
		"[":                           repeat("["),
		"`":                           repeat("`"),
		"~":                           repeat("~"),
		"***a":                        repeat("***a "),
		"**a *b":                      repeat("**a *b "),
		"***a* b":                     repeat("***a* b "),
		"cruzados":                    repeat("**a ~~b** c~~ *d ==e* f== "),
		"anidados":                    repeat("*a **b [*c* `d`](u)** ~~e~~* "),
		"[**a":                        repeat("[**a"),
		"span en etiqueta":            repeat("[[a]{.kbd} **b**](u) "),
		"etiqueta larga":              func(n int) string { return "[" + repeat("**a** `b` ")(n) + "](u)" },
		"negrita larga":               func(n int) string { return "**" + repeat("*a* [b](u) ")(n) + "**" },
		"cita":                        repeat("**a\nb** *c "),
		"cita sin cerrar":             repeat("**a\n *b (***c "),
		"cita que no abre":            repeat("a**, *b* **\n"),
	} {
		// Se mide desde 32 KB. En textos cortos regexp usa otro algoritmo, con
		// menos trabajo por byte, y el cambio entre los dos se confunde con un
		// costo más que lineal.
		small, large := gen(32<<10), gen(128<<10)
		var t1, t4 time.Duration
		for attempt := 0; ; attempt++ {
			t1, t4 = parseTime(small, 3), parseTime(large, 2)
			if t4 < 10*t1 {
				break
			}
			if attempt == 4 {
				t.Errorf("%s: %v con %d bytes y %v con %d (más que lineal)", name, t1, len(small), t4, len(large))
				break
			}
		}
	}
}

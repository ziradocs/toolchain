//go:build !js

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"html"
	"math/rand"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/slidelang/v2/internal/generator/data"
)

// Prueba diferencial del Markdown inline del PPTX contra el del HTML de
// slidelang (data.ProcessTextWithVariablesAndMarkdown, el que escribe cada
// celda y cada párrafo), con cadenas al azar de semilla fija hechas de los
// delimitadores que se cruzan entre sí.

var pptxDiffAlphabet = []string{
	"*", "**", "***", "`", "``", "\\", "\\`", "\\*", "a", "b", "c", " ", " ", "x*y",
	"[", "]", "(u)", "[t](u)", "{.danger}", "{.sub}", "{.sup}", "{.kbd}", "{.nope}", "{lang=fr}",
	"[k]{.kbd}", "[2]{.sub}", "[h]{lang=fr}", "~~", "==", "_", "!", "<", "&", "é",
}

var pptxDiffTagRe = regexp.MustCompile(`<[^>]*>`)

var pptxDiffRunTagRe = regexp.MustCompile(`</?(strong|em|code|kbd)\b[^>]*>`)

// pptxDiffHTMLRuns son las runs de un fragmento de HTML inline (negrita,
// cursiva y código; <kbd> es código, como en el PPTX) con la profundidad de
// cada etiqueta, porque el HTML puede anidar una negrita dentro de otra. Un
// <span> no cambia esos formatos y se quita. ok es false si queda otra
// etiqueta.
func pptxDiffHTMLRuns(s string) (runs []delimiterRun, ok bool) {
	s = htmlSpanRe.ReplaceAllString(s, "")
	if strings.Contains(pptxDiffRunTagRe.ReplaceAllString(s, ""), "<") {
		return nil, false
	}
	depth := map[string]int{}
	last := 0
	add := func(text string) {
		if text != "" {
			runs = append(runs, delimiterRun{text: html.UnescapeString(text), bold: depth["strong"] > 0, italic: depth["em"] > 0, code: depth["code"]+depth["kbd"] > 0})
		}
	}
	for _, m := range pptxDiffRunTagRe.FindAllStringSubmatchIndex(s, -1) {
		add(s[last:m[0]])
		if s[m[0]+1] == '/' {
			depth[s[m[2]:m[3]]]--
		} else {
			depth[s[m[2]:m[3]]]++
		}
		last = m[1]
	}
	add(s[last:])
	return mergeRuns(runs), true
}

// pptxDiffCases son cadenas de una o dos líneas como las recibe el PPTX (sin
// los espacios de los extremos de cada línea, que el HTML recorta) y su HTML,
// con cada <br> como un salto de línea.
func pptxDiffCases(seed int64, n int) (srcs, pages []string) {
	r := rand.New(rand.NewSource(seed))
	for len(srcs) < n {
		var b strings.Builder
		for k := 1 + r.Intn(12); k > 0; k-- {
			b.WriteString(pptxDiffAlphabet[r.Intn(len(pptxDiffAlphabet))])
		}
		s := strings.TrimSpace(b.String())
		// Un "- " al principio es una viñeta para el HTML (<ul>) y texto
		// para el PPTX; no es Markdown inline.
		if s == "" || strings.HasPrefix(s, "- ") {
			continue
		}
		// Una de cada cinco lleva una segunda línea: el HTML la une con un
		// <br>, que en el PPTX es el salto dentro del mismo párrafo.
		if r.Intn(5) == 0 && len(srcs) > 0 {
			if prev := srcs[len(srcs)-1]; !strings.Contains(prev, "\n") {
				s = prev + "\n" + s
			}
		}
		srcs = append(srcs, s)
		pages = append(pages, strings.ReplaceAll(data.ProcessTextWithVariablesAndMarkdown(s, nil), "<br>", "\n"))
	}
	return srcs, pages
}

func pptxSegmentsText(segs []pptxInlineSegment) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.text)
	}
	return b.String()
}

// isSubsequence dice si cada carácter de want está en got, en orden.
func isSubsequence(want, got string) bool {
	g := []rune(got)
	i := 0
	for _, c := range want {
		for i < len(g) && g[i] != c {
			i++
		}
		if i == len(g) {
			return false
		}
		i++
	}
	return true
}

// Lo que tiene que cumplir el PPTX contra el HTML:
//   - Si el HTML no tiene ninguna etiqueta, el PPTX tampoco da formato y dice
//     el mismo texto: no pierde caracteres ni los pone en código o en
//     negritas.
//   - Si la tiene, cada carácter que el HTML muestra está en el texto del
//     PPTX, en orden. El PPTX puede mostrar además la sintaxis de lo que no
//     sabe expresar (un vínculo, un tachado, la marca de un subíndice).
//   - Si el HTML solo tiene negritas, cursivas y código (y spans, que no
//     cambian esos tres), las runs son las mismas.
func TestPPTXSplitInline_DifferentialAgainstHTML(t *testing.T) {
	srcs, pages := pptxDiffCases(584, 20000)
	var plainFail, lostFail, runsFail, runsChecked int
	for i, src := range srcs {
		page := pages[i]
		segs := pptxSplitInline(src)
		got := pptxSegmentsText(segs)
		if !strings.Contains(page, "<") {
			formatted := false
			for _, s := range segs {
				if s != (pptxInlineSegment{text: s.text}) {
					formatted = true
				}
			}
			if want := html.UnescapeString(page); formatted || got != want {
				plainFail++
				if plainFail <= 10 {
					t.Errorf("%q: the HTML has no tag (%q) but the PPTX says %+v", src, page, segs)
				}
			}
			continue
		}
		if want := html.UnescapeString(pptxDiffTagRe.ReplaceAllString(page, "")); !isSubsequence(want, got) {
			lostFail++
			if lostFail <= 10 {
				t.Errorf("%q: the PPTX loses characters the HTML shows\n  HTML %q\n  PPTX %q", src, page, got)
			}
			continue
		}
		want, ok := pptxDiffHTMLRuns(page)
		if !ok {
			continue
		}
		runsChecked++
		var runs []delimiterRun
		for _, s := range segs {
			runs = append(runs, delimiterRun{text: s.text, bold: s.bold, italic: s.italic, code: s.code})
		}
		if runs = mergeRuns(runs); !sameRuns(runs, want) {
			runsFail++
			if runsFail <= 10 {
				t.Errorf("%q: runs %+v, the HTML %q has %+v", src, runs, page, want)
			}
		}
	}
	t.Logf("%d strings: %d without a tag in the HTML failed, %d lost characters, runs %d failed of %d", len(srcs), plainFail, lostFail, runsFail, runsChecked)
}

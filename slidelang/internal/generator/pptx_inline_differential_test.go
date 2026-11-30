//go:build !js

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"html"
	"math/rand"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"go.ziradocs.com/slidelang/v2/internal/generator/data"
)

// Prueba diferencial del Markdown inline del PPTX contra el del HTML de
// slidelang (data.ProcessTextWithVariablesAndMarkdown, el que escribe cada
// celda y cada párrafo), con cadenas al azar de semilla fija hechas de los
// delimitadores que se cruzan entre sí.
//
// El HTML se vuelve lo que el PPTX tiene que mostrar, carácter por carácter:
// los formatos que el PPTX tiene (negrita, cursiva, código, subrayado, color,
// idioma, tamaño y el hipervínculo de un vínculo externo) son atributos de
// cada carácter, y los que no tiene (resaltado, tachado, subíndice y
// superíndice) vuelven al Markdown que el PPTX escribe en su lugar. Un
// vínculo interno o relativo es su texto, sin Markdown. El PPTX tiene que
// decir exactamente eso.

var pptxDiffAlphabet = []string{
	"*", "**", "***", "`", "``", "\\", "\\`", "\\*", "a", "b", "c", "1", " ", " ", "x*y",
	"[", "]", "(u)", "[t](u)", "{.danger}", "{.sub}", "{.sup}", "{.kbd}", "{.nope}", "{lang=fr}",
	"[k]{.kbd}", "[2]{.sub}", "[n]{.sup}", "[h]{lang=fr}", "[r]{.info}", "[u]{.underline}",
	"[g]{.large}", "[s]{.small}", "[w]{.highlight-info}", "~~", "==", "_", "!", "<", "&", "é",
	"[w](https://e.com/x)", "[i](#id)", "[m](mailto:a@b.c)", " [j](javascript:x)", "](https://e.com)",
}

// pptxDiffCases son cadenas de una o dos líneas como las recibe el PPTX (sin
// los espacios de los extremos de cada línea, que el HTML recorta) y su HTML.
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
		// Una imagen inline con un destino que el HTML bloquea sale en el
		// HTML como su texto alternativo y en el PPTX como su Markdown, como
		// toda imagen inline: no es de lo que esta prueba compara.
		if strings.Contains(s, "![") && strings.Contains(s, "javascript:") {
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
		pages = append(pages, data.ProcessTextWithVariablesAndMarkdown(s, nil))
	}
	return srcs, pages
}

// pptxDiffAttr es el formato de un carácter.
type pptxDiffAttr struct {
	bold, italic, code, underline bool
	color, lang, size, link       string
}

type pptxDiffChar struct {
	r rune
	a pptxDiffAttr
}

var (
	pptxDiffTagRe  = regexp.MustCompile(`<(/?)([a-z]+)([^>]*)>`)
	pptxDiffAttrRe = regexp.MustCompile(`([a-z]+)="([^"]*)"`)
)

// pptxDiffExpected es lo que el PPTX tiene que mostrar para el HTML page.
// ok es false si el HTML trae algo que esta prueba no sabe leer.
func pptxDiffExpected(page string) (out []pptxDiffChar, ok bool) {
	type frame struct {
		name  string
		attrs map[string]string
		a     pptxDiffAttr
		start int
	}
	type script struct {
		start, end int
		mark       string
		a          pptxDiffAttr
	}
	stack := []frame{{}}
	cur := func() pptxDiffAttr { return stack[len(stack)-1].a }
	emit := func(s string, a pptxDiffAttr) {
		for _, r := range s {
			out = append(out, pptxDiffChar{r, a})
		}
	}
	var scripts []script
	last := 0
	for _, m := range pptxDiffTagRe.FindAllStringSubmatchIndex(page, -1) {
		emit(html.UnescapeString(page[last:m[0]]), cur())
		last = m[1]
		closing, name := page[m[2]:m[3]] == "/", page[m[4]:m[5]]
		attrs := map[string]string{}
		for _, am := range pptxDiffAttrRe.FindAllStringSubmatch(page[m[6]:m[7]], -1) {
			attrs[am[1]] = html.UnescapeString(am[2])
		}
		if name == "br" {
			emit("\n", cur())
			continue
		}
		if name == "img" {
			// El PPTX escribe una imagen inline como su Markdown, con el
			// formato de su texto alternativo; el alt del HTML ya no lo
			// trae, así que no se puede comparar.
			return nil, false
		}
		if closing {
			f := stack[len(stack)-1]
			if len(stack) < 2 || f.name != name {
				return nil, false
			}
			stack = stack[:len(stack)-1]
			switch name {
			case "mark":
				if f.attrs["class"] == "" {
					emit("==", cur())
				}
			case "del":
				emit("~~", cur())
			case "sub", "sup":
				mark := "_"
				if name == "sup" {
					mark = "^"
				}
				scripts = append(scripts, script{f.start, len(out), mark, cur()})
			}
			continue
		}
		a := cur()
		switch name {
		case "strong":
			a.bold = true
		case "em":
			a.italic = true
		case "code", "kbd":
			a.code = true
		case "u":
			a.underline = true
		case "small":
			a.size = "small"
		case "mark":
			if c := attrs["class"]; c != "" {
				a.color = strings.TrimPrefix(c, "slidelang-")
			} else {
				emit("==", cur())
			}
		case "del":
			emit("~~", cur())
		case "a":
			if _, has := attrs["title"]; has {
				return nil, false
			}
			// Externo: el hipervínculo. Interno (#id) o relativo: texto.
			if u, err := url.Parse(attrs["href"]); err == nil && u.Scheme != "" {
				a.link = attrs["href"]
			}
		case "span":
			if l, has := attrs["lang"]; has {
				a.lang = l
			} else if c := attrs["class"]; c == "slidelang-text-large" {
				a.size = "large"
			} else {
				a.color = strings.TrimPrefix(c, "slidelang-text-")
			}
		case "sub", "sup":
		default:
			return nil, false
		}
		stack = append(stack, frame{name, attrs, a, len(out)})
	}
	emit(html.UnescapeString(page[last:]), cur())
	if len(stack) != 1 {
		return nil, false
	}
	// La marca de cada subíndice o superíndice, con llaves cuando el texto
	// tiene más de un carácter o el que sigue se leería junto. De atrás para
	// adelante, para que los índices de los anteriores sigan valiendo.
	for k := len(scripts) - 1; k >= 0; k-- {
		sc := scripts[k]
		var inner strings.Builder
		for _, c := range out[sc.start:sc.end] {
			inner.WriteRune(c.r)
		}
		next := ""
		if sc.end < len(out) && out[sc.end].r != '\n' {
			next = string(out[sc.end].r)
		}
		before, after := sc.mark, ""
		if utf8.RuneCountInString(inner.String()) != 1 || pptxScriptJoins(inner.String(), next) {
			before, after = sc.mark+"{", "}"
		}
		var with []pptxDiffChar
		with = append(with, out[:sc.start]...)
		for _, r := range before {
			with = append(with, pptxDiffChar{r, sc.a})
		}
		with = append(with, out[sc.start:sc.end]...)
		for _, r := range after {
			with = append(with, pptxDiffChar{r, sc.a})
		}
		out = append(with, out[sc.end:]...)
	}
	return out, true
}

// pptxDiffGot es lo que muestran los segmentos del PPTX.
func pptxDiffGot(segs []pptxInlineSegment) []pptxDiffChar {
	var out []pptxDiffChar
	for _, s := range segs {
		a := pptxDiffAttr{bold: s.bold, italic: s.italic, code: s.code, underline: s.underline, lang: s.lang, link: s.link}
		if s.color != nil {
			a.color = "?"
			for name, style := range pptxSpanTokenStyle {
				if style.color != nil && *style.color == *s.color {
					a.color = name
				}
			}
		}
		switch {
		case s.fontSizePt == 0:
		case s.fontSizePt < pptxBodyFontSizePt:
			a.size = "small"
		default:
			a.size = "large"
		}
		for _, r := range s.text {
			out = append(out, pptxDiffChar{r, a})
		}
	}
	return out
}

// pptxDiffString escribe cs con su formato entre llaves cada vez que cambia.
func pptxDiffString(cs []pptxDiffChar) string {
	var b strings.Builder
	var prev *pptxDiffAttr
	for i := range cs {
		if a := cs[i].a; prev == nil || *prev != a {
			var f []string
			for _, on := range []struct {
				ok   bool
				name string
			}{{a.bold, "B"}, {a.italic, "I"}, {a.code, "C"}, {a.underline, "U"}, {a.color != "", a.color}, {a.lang != "", "lang=" + a.lang}, {a.size != "", a.size}, {a.link != "", "link=" + a.link}} {
				if on.ok {
					f = append(f, on.name)
				}
			}
			b.WriteString("{" + strings.Join(f, ",") + "}")
			prev = &a
		}
		b.WriteRune(cs[i].r)
	}
	return b.String()
}

func sameDiffChars(a, b []pptxDiffChar) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPPTXSplitInline_DifferentialAgainstHTML(t *testing.T) {
	srcs, pages := pptxDiffCases(584, 20000)
	var checked, failed, unread int
	for i, src := range srcs {
		want, ok := pptxDiffExpected(pages[i])
		if !ok {
			unread++
			continue
		}
		checked++
		if got := pptxDiffGot(pptxSplitInline(src)); !sameDiffChars(got, want) {
			failed++
			if failed <= 10 {
				t.Errorf("%q\n  HTML %q\n  want %s\n  PPTX %s", src, pages[i], pptxDiffString(want), pptxDiffString(got))
			}
		}
	}
	t.Logf("%d strings: %d compared character by character, %d differ, %d with HTML this test does not read", len(srcs), checked, failed, unread)
	if unread > len(srcs)/50 {
		t.Errorf("%d strings with HTML this test does not read: the test reads too little", unread)
	}
}

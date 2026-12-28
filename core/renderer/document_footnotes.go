// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/footnotes"
	"go.ziradocs.com/core/v2/labels"
)

// documentNotes dibuja las notas al pie de un documento
// (DocumentHTMLOptions.Footnotes).
//
// El documento se dibuja sin las definiciones y con cada referencia cambiada
// por una marca: un número entre dos caracteres de uso privado que se eligen al
// azar en cada render. La marca cruza el Markdown como texto y al final resolve
// la cambia por su HTML, así que esos caracteres no llegan a la salida. Así
// footnotes.Resolve decide solo qué es una referencia, y los renderers de cada
// elemento no saben de notas.
//
// Van al azar porque no basta con que el documento no los traiga escritos: una
// entidad de un destino (`&#xE000;`, también en decimal, codificada dos veces o
// armada con el valor de una {{variable}}) se vuelve ese carácter en el HTML.
//
// Los métodos de un *documentNotes nil no cambian nada.
type documentNotes struct {
	set         *footnotes.Set
	open, close string
	// refs son las referencias distintas del documento, una por nota y forma
	// de escribir su etiqueta. La marca lleva su índice; el 0 es endMark.
	refs    []footnotes.Reference
	indexOf map[string]int
	// drawn es cuántas referencias de cada nota ya salieron en el HTML.
	drawn []int
}

// newDocumentNotes devuelve las notas de doc y el documento que se dibuja en
// su lugar, o nil y doc si no tiene ninguna.
func newDocumentNotes(doc *ast.AST) (*documentNotes, *ast.AST) {
	set := footnotes.Resolve(doc)
	if len(set.Notes()) == 0 {
		return nil, doc
	}
	open, close := randomMarks()
	n := &documentNotes{
		set: set, open: open, close: close,
		refs: make([]footnotes.Reference, 1), indexOf: map[string]int{}, drawn: make([]int, len(set.Notes())+1),
	}
	return n, set.Replace(doc, n.mark, HeadingHTML)
}

// randomMarks elige dos caracteres distintos de los planos 15 y 16, que son de
// uso privado: 34 bits de azar. No usa el del plano básico porque ahí están los
// iconos de algunas fuentes.
func randomMarks() (open, close string) {
	var b [8]byte
	_, _ = rand.Read(b[:]) // no falla: ver crypto/rand
	const plane = 0xFFFE   // los dos últimos de cada plano no son caracteres
	pick := func(i uint32) string {
		return string(rune(0xF0000 + i/plane*0x10000 + i%plane))
	}
	first := binary.LittleEndian.Uint32(b[:4]) % (2 * plane)
	second := binary.LittleEndian.Uint32(b[4:]) % (2*plane - 1)
	if second >= first {
		second++
	}
	return pick(first), pick(second)
}

func (n *documentNotes) mark(r footnotes.Reference) string {
	i, ok := n.indexOf[r.Label]
	if !ok {
		i = len(n.refs)
		n.refs = append(n.refs, r)
		n.indexOf[r.Label] = i
	}
	return n.open + strconv.Itoa(i) + n.close
}

// endMark es la marca del lugar de la sección de notas.
func (n *documentNotes) endMark() string {
	if n == nil {
		return ""
	}
	return n.open + "0" + n.close + "\n"
}

// title es el título de una sección con sus referencias marcadas.
func (n *documentNotes) title(title string) string {
	if n == nil {
		return title
	}
	return n.set.ReplaceText(title, footnotes.Line, n.mark)
}

// plain es un título sin sus referencias.
func (n *documentNotes) plain(title string) string {
	if n == nil {
		return title
	}
	return n.set.Plain(title)
}

// next busca en html la primera marca desde from. Lo que empieza como una y no
// lo es se salta.
func (n *documentNotes) next(html string, from int) (start, end, index int) {
	for {
		k := strings.Index(html[from:], n.open)
		if k < 0 {
			return -1, -1, 0
		}
		start = from + k
		digits := start + len(n.open)
		end = digits
		for end < len(html) && html[end] >= '0' && html[end] <= '9' {
			end++
		}
		index, err := strconv.Atoi(html[digits:end])
		if err == nil && index < len(n.refs) && strings.HasPrefix(html[end:], n.close) {
			return start, end + len(n.close), index
		}
		from = digits
	}
}

// strip quita las marcas de html, con el espacio que las separaba del texto:
// las de un encabezado que se repite en el índice.
func (n *documentNotes) strip(html string) string {
	if n == nil {
		return html
	}
	out := make([]byte, 0, len(html))
	last := 0
	for {
		start, end, _ := n.next(html, last)
		if start < 0 {
			return string(append(out, html[last:]...))
		}
		out = append(out, html[last:start]...)
		last = end
		if last == len(html) || strings.IndexByte(" \t.,;:!?)<", html[last]) >= 0 {
			for len(out) > 0 && (out[len(out)-1] == ' ' || out[len(out)-1] == '\t') {
				out = out[:len(out)-1]
			}
		}
	}
}

// resolve cambia cada marca de html por su referencia, y la de endMark por la
// sección de notas. Dentro de una liga la referencia es sólo el número: una
// liga no puede llevar otra adentro. Y dentro de una etiqueta o de código
// vuelve como la escribió el autor (y la de endMark, que no es suya, no se
// dibuja). Ahí sólo llega si el valor de una
// {{variable}} arma una imagen, una liga o un code span alrededor, porque la
// fuente ya se leyó sin él.
func (n *documentNotes) resolve(html string, section func() string) string {
	if n == nil {
		return html
	}
	var b strings.Builder
	last := 0
	var inLink, inCode, inTag bool
	// inside dice si el último open de s viene después del último close; si no
	// hay ninguno de los dos, sigue was.
	inside := func(s, open, close string, was bool) bool {
		o, c := strings.LastIndex(s, open), strings.LastIndex(s, close)
		if o < 0 && c < 0 {
			return was
		}
		return o > c
	}
	for {
		start, end, index := n.next(html, last)
		if start < 0 {
			b.WriteString(html[last:])
			return b.String()
		}
		before := html[last:start]
		b.WriteString(before)
		last = end
		// El texto y los valores de un atributo van escapados, así que un "<"
		// o un ">" suelto siempre es de una etiqueta.
		inTag = inside(before, "<", ">", inTag)
		inLink = inside(before, "<a ", "</a>", inLink)
		inCode = inside(before, "<code", "</code>", inCode)
		if inTag || inCode {
			if index > 0 {
				b.WriteString(EscapeHTMLAttribute("[^" + n.refs[index].Label + "]"))
			}
			continue
		}
		if index == 0 {
			b.WriteString(section())
			continue
		}
		number := n.refs[index].Note.Number
		n.drawn[number]++
		id := referenceID(number, n.drawn[number])
		if inLink {
			fmt.Fprintf(&b, `<sup id="%s">%d</sup>`, id, number)
		} else {
			fmt.Fprintf(&b, `<sup><a id="%s" href="#fn:%d" role="doc-noteref">%d</a></sup>`, id, number, number)
		}
	}
}

// referenceID es el id de la aparición i de una referencia. Lleva ":", que un
// id de encabezado no puede tener (SanitizeAnchor), así que no chocan.
func referenceID(number, i int) string {
	if i == 1 {
		return fmt.Sprintf("fnref:%d", number)
	}
	return fmt.Sprintf("fnref:%d-%d", number, i)
}

// section es la sección de notas. Va después de todas las referencias: cada
// nota regresa a las que ya salieron.
func (n *documentNotes) section(variables map[string]interface{}, ctx *RenderContext) string {
	text := labels.ForLanguage(ctx.Lang)
	lang := contextLabelLanguageAttribute(text.Language, ctx)
	var b strings.Builder
	// El id va en un span para que el visor no tome el título como un
	// encabezado del índice.
	fmt.Fprintf(&b, "<section class=\"footnotes\" role=\"doc-endnotes\" aria-labelledby=\"fn:title\">\n<h2><span id=\"fn:title\"%s>%s</span></h2>\n<ol>\n", lang, EscapeHTML(text.Footnotes))
	// La flecha lleva U+FE0E para que el teléfono no la dibuje como emoji.
	for _, note := range n.set.Notes() {
		fmt.Fprintf(&b, "<li id=\"fn:%d\">", note.Number)
		var back strings.Builder
		for i := 1; i <= n.drawn[note.Number]; i++ {
			name := strconv.Itoa(note.Number)
			sup := ""
			if i > 1 {
				name += "-" + strconv.Itoa(i)
				sup = fmt.Sprintf("<sup>%d</sup>", i)
			}
			fmt.Fprintf(&back, ` <a href="#%s" role="doc-backlink" aria-label="%s"%s>↩︎%s</a>`,
				referenceID(note.Number, i), EscapeHTMLAttribute(fmt.Sprintf(text.FootnoteBacklink, name)), lang, sup)
		}
		for i, p := range note.Paragraphs {
			paragraph := *note.Element
			paragraph.Content = p
			html := RenderElementToHTML(&paragraph, variables, ctx)
			if i == len(note.Paragraphs)-1 {
				if body, ok := strings.CutSuffix(html, "</p>"); ok {
					html = body + back.String() + "</p>"
				} else {
					html += "<p>" + strings.TrimSpace(back.String()) + "</p>"
				}
			}
			b.WriteString(html)
		}
		b.WriteString("</li>\n")
	}
	b.WriteString("</ol>\n</section>\n")
	return b.String()
}

// documentFootnotesCSS es el estilo de las notas; sólo va en un documento que
// las tiene.
const documentFootnotesCSS = `
    <style>
        sup > a[role="doc-noteref"] { text-decoration: none; }
        sup { line-height: 0; }
        .footnotes {
            margin-top: 2.5em;
            padding-top: 0.5em;
            border-top: 1px solid var(--doclang-toc-rule, var(--doclang-toc-border, var(--doclang-table-border, #e2e8f0)));
            font-size: 0.9em;
        }
        .footnotes h2 { font-size: 1.25em; margin-top: 0.6em; }
        .footnotes li { break-inside: avoid; }
        .footnotes a[role="doc-backlink"] { text-decoration: none; }
    </style>`

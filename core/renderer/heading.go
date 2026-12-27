// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"fmt"
	"maps"
	"sort"
	"strings"

	"go.ziradocs.com/core/v2/ast"
)

// HeadingHTML es el único productor del fragmento `<hN id="anchor">…</hN>`
// de un encabezado. Lo usan el constructor legado (elements.BuildHeadingElement)
// y la bajada de un ast.HeadingElement, de modo que un documento con
// typed-headings-v1 y el mismo documento sin él producen HTML idéntico byte a
// byte. El TOC, la numeración y el xref de DocLang re-extraen encabezados de
// este mismo fragmento, así que su forma es un contrato y no un detalle.
//
// El texto pasa por ProcessInlineMarkdownSecureLine (escapa y luego aplica el
// Markdown inline de una línea); el anchor debe venir ya saneado.
func HeadingHTML(level int, text, anchor string) string {
	return headingHTML(level, text, anchor, false)
}

// headingHTML es HeadingHTML con el Markdown de un documento o el de una
// presentación.
func headingHTML(level int, text, anchor string, document bool) string {
	return fmt.Sprintf("<h%d id=\"%s\">%s</h%d>", level, anchor, lineHTML(text, document), level)
}

// headingVariables es variables con cada valor escrito en una línea
// (oneLineValue), para sustituir {{variables}} en un encabezado: un encabezado es una línea, en el cuerpo y en el TOC. Es la
// regla con la que ya se escribían el título del documento que sale del
// primer `#` y, en el DOCX, el título de una sección y las entradas del TOC
// (flatVariables en doclang). Antes el mismo `## H {{v}}` con un valor de dos
// líneas salía con un <br> en el HTML y en el DOCX, y con el salto de línea
// crudo con --filter (que no trae la fuente del encabezado), y un `# {{v}}`
// con el salto crudo. Una lista o un mapa cuyo texto ("%v", como lo escribe
// ProcessVariables) tiene un salto pasa a ser ese texto en una línea. Sin
// ningún valor con un salto devuelve variables. El id de un encabezado no sale
// de acá: se sigue derivando como antes.
func headingVariables(variables map[string]interface{}) map[string]interface{} {
	var flat map[string]interface{}
	for k, v := range variables {
		switch v.(type) {
		case literalCodeMarker, documentMarker:
			continue
		}
		if !strings.ContainsAny(fmt.Sprintf("%v", v), "\r\n") {
			continue
		}
		if flat == nil {
			flat = maps.Clone(variables)
		}
		// Los textos de adentro primero, para que el salto final de uno no
		// deje un espacio antes del "]"; después lo que quede en el texto
		// entero, como el salto de una clave de mapa.
		flat[k] = oneLineValue(fmt.Sprintf("%v", oneLineAny(v)))
	}
	if flat == nil {
		return variables
	}
	return flat
}

// oneLineValue escribe en una línea el texto s de un valor que tiene saltos de
// línea: sus saltos del principio y del final se van, con los espacios y tabs
// del principio de la primera línea y del final de la última, y cada salto o
// cada secuencia de saltos de adentro (LF, CRLF o CR, con las líneas vacías o
// de puros espacios que haya entre ellos y los espacios que los rodean) es un
// solo espacio. Con un
// bloque `|` de YAML de dos líneas, "uno\ndos\n" es "uno dos"; con una línea
// vacía en medio, también. Un texto sin saltos queda igual.
func oneLineValue(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	var parts []string
	for _, line := range strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s), "\n") {
		if strings.TrimSpace(line) != "" {
			parts = append(parts, strings.Trim(line, " \t"))
		}
	}
	return strings.Join(parts, " ")
}

// HeadingContentHTML devuelve el `<hN id>` de un TextElement crudo
// (encabezado legado) con sus {{variables}} resueltas, con la misma regla que
// un párrafo: las variables se sustituyen en la fuente y después corre el
// Markdown inline, así que el filtro de esquemas ve el destino final y el
// Markdown de un valor se interpreta igual que en el cuerpo. El parser arma
// Content antes de conocer las variables, por eso se vuelve a armar desde
// HeadingSource.
//
// Solo se reconstruye mientras Content siga siendo el que se armó desde esa
// fuente: igual a HeadingContent (que xref mantiene al día cuando reescribe un
// \ref del encabezado) o igual a lo que HeadingHTML produce con ella. Si no
// hay fuente (llegó por un --filter externo) o Content se cambió por otro
// camino, se sustituye sobre Content con ProcessVariablesEscapeValues, que no
// entra a las etiquetas.
func HeadingContentHTML(el *ast.TextElement, variables map[string]interface{}) string {
	if el.Level > 0 {
		variables = headingVariables(variables)
	}
	if el.Level > 0 && el.HeadingSource != "" &&
		(el.Content == el.HeadingContent || el.Content == HeadingHTML(el.Level, el.HeadingSource, el.HeadingAnchor)) {
		source, marks := proseLineMarkdownVariables(el.HeadingSource, variables)
		return marks.html(headingHTML(el.Level, source, el.HeadingAnchor, isDocument(variables)))
	}
	return ProcessVariablesEscapeValues(el.Content, variables)
}

// LegacyHeadingElement baja un HeadingElement al TextElement RawHTML con
// Level que producen los documentos legados. Conserva posición, NodeID,
// comentarios y LangRuns; ContentHTML se reconstruye desde TextHTML cuando ya
// fue poblado. Los generadores (HTML, PDF, Markdown, PPTX, TOC, numeración)
// consumen solo esta forma, por eso no necesitan ramas por dialecto ni por
// versión.
func LegacyHeadingElement(h *ast.HeadingElement) *ast.TextElement {
	el := ast.NewRawHTMLTextElement(h.Position, HeadingHTML(h.Level, h.Text, h.Anchor))
	el.EndPosition = h.EndPosition
	el.NodeID = h.NodeID
	el.Comments = h.Comments
	el.Level = h.Level
	el.LangRuns = h.LangRuns
	el.DiscardedLangRuns = h.DiscardedLangRuns
	el.HeadingSource = h.Text
	el.HeadingAnchor = h.Anchor
	el.HeadingContent = el.Content
	el.HeadingAnchorDeclared = h.AnchorDeclared
	if h.TextHTML != "" {
		el.ContentHTML = fmt.Sprintf("<h%d id=\"%s\">%s</h%d>", h.Level, h.Anchor, h.TextHTML, h.Level)
	}
	return el
}

// LowerTypedHeadings devuelve una copia superficial de doc en la que cada
// HeadingElement (incluidos los de bloques especiales y columnas de grid)
// quedó reemplazado por su forma legada. doc no se modifica: la salida JSON y
// el formatter siguen viendo el nodo tipado. Sin encabezados tipados devuelve
// doc tal cual.
func LowerTypedHeadings(doc *ast.AST) *ast.AST {
	if doc == nil || !ast.UsesTypedHeadings(doc) {
		return doc
	}
	out := *doc
	out.ContentBlocks = make([]ast.ContentBlock, len(doc.ContentBlocks))
	for i, block := range doc.ContentBlocks {
		block.Elements = lowerHeadingElements(block.Elements)
		out.ContentBlocks[i] = block
	}
	return &out
}

func lowerHeadingElements(elements []ast.Element) []ast.Element {
	if elements == nil {
		return nil
	}
	out := make([]ast.Element, len(elements))
	for i, el := range elements {
		switch e := el.(type) {
		case *ast.HeadingElement:
			out[i] = LegacyHeadingElement(e)
		case *ast.SpecialBlockElement:
			copied := *e
			copied.Elements = lowerHeadingElements(e.Elements)
			out[i] = &copied
		case *ast.GridElement:
			copied := *e
			copied.Columns = make([]ast.ColumnElement, len(e.Columns))
			for j, col := range e.Columns {
				col.Elements = lowerHeadingElements(col.Elements)
				copied.Columns[j] = col
			}
			out[i] = &copied
		default:
			out[i] = el
		}
	}
	return out
}

// renderHeadingElement renderiza un HeadingElement exactamente como su forma
// legada, para que un consumidor que llame RenderElement sin bajar antes el
// documento obtenga el mismo HTML.
func renderHeadingElement(elem *ast.HeadingElement, variables map[string]interface{}) string {
	return renderTextElement(LegacyHeadingElement(elem), variables)
}

// oneLineAny es v con cada texto, también los de una lista o un mapa (claves
// incluidas) a cualquier profundidad, escrito en una línea (oneLineValue): así "%v" de una
// lista ["uno\ndos\n"] es "[uno dos]" y no "[uno dos ]".
func oneLineAny(v interface{}) interface{} {
	switch x := v.(type) {
	case string:
		return oneLineValue(x)
	case []interface{}:
		out := make([]interface{}, len(x))
		for i, e := range x {
			out[i] = oneLineAny(e)
		}
		return out
	case map[string]interface{}:
		// En el orden de las claves originales: dos que quedan iguales en una
		// línea ("a\n" y "a") dan siempre la misma, la última en ese orden.
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]interface{}, len(x))
		for _, k := range keys {
			out[oneLineValue(k)] = oneLineAny(x[k])
		}
		return out
	case map[interface{}]interface{}:
		// Pares clave y valor, no solo claves: una clave NaN (".nan" en YAML)
		// no es igual a sí misma y x[k] no la encontraría.
		type entry struct{ k, v interface{} }
		entries := make([]entry, 0, len(x))
		for k, e := range x {
			entries = append(entries, entry{k, e})
		}
		sort.SliceStable(entries, func(i, j int) bool {
			return fmt.Sprintf("%T %v", entries[i].k, entries[i].k) < fmt.Sprintf("%T %v", entries[j].k, entries[j].k)
		})
		out := make(map[interface{}]interface{}, len(x))
		for _, e := range entries {
			out[oneLineAny(e.k)] = oneLineAny(e.v)
		}
		return out
	}
	return v
}

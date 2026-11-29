// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"sort"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
)

// {{variables}} en la prosa del DOCX (issue #565).
//
// El HTML de core sustituye las variables en la fuente de cada campo y
// después corre el Markdown inline, con el código literal de doclang (issue
// #487): lo que es código en la fuente queda como se escribió. El DOCX solo
// lo hacía en leyendas, textos alternativos y etiquetas, así que un
// encabezado, un párrafo, un item o una celda decían `{{title}}` donde el
// HTML y el PDF decían el título.
//
// withVariables hace lo mismo sobre una copia del elemento, campo por campo
// y con la misma partición en código que usa el HTML para ese campo, antes
// de que el DOCX lo lea. Así todo lo que sigue (el Markdown inline del DOCX,
// las listas de una cita, los anchos de una tabla) ve el texto que vería con
// los valores escritos a mano. Los campos que el DOCX ya sustituía donde los
// escribe (leyendas, alt, títulos de figura, etiquetas de un code-group) no
// se tocan acá, para no sustituirlos dos veces: un valor que trae
// `{{otra}}` queda literal, como en el HTML.

// docxProseLayout es cómo parte el HTML un campo de prosa en las unidades
// donde empareja los code spans (ver proseLayout en core/renderer).
type docxProseLayout int

const (
	// docxLayoutLines: cada línea es una unidad, y las líneas de una cerca de
	// código son código (ProcessTextWithVariablesAndMarkdownSecure: párrafos,
	// items, celdas, preguntas de un quiz).
	docxLayoutLines docxProseLayout = iota
	// docxLayoutLists: la prosa de una cita o un ":::bloque"
	// (renderLiteralProse), donde un item de lista junta en una unidad sus
	// líneas de continuación.
	docxLayoutLists
)

// docxProseVariables sustituye `{{nombre}}` en text fuera de lo que el HTML
// trata como código con la partición layout. Un campo de una línea (un
// título, un encabezado) es fieldVariables.
func docxProseVariables(text string, variables map[string]interface{}, layout docxProseLayout) string {
	if len(variables) == 0 || !strings.Contains(text, "{{") {
		return text
	}
	if !strings.Contains(text, "\n") {
		return fieldVariables(text, variables)
	}
	lines := strings.Split(text, "\n")
	starts := make([]int, len(lines))
	for i, off := 0, 0; i < len(lines); i++ {
		starts[i] = off
		off += len(lines[i]) + 1
	}
	var ranges [][2]int
	if layout == docxLayoutLists {
		ranges = bodyCodeSpanRanges(text, starts)
	} else {
		for i, line := range lines {
			ranges = append(ranges, offsetSpans(line, starts[i])...)
		}
	}
	for i, fenced := range docxFenceLines(lines) {
		if fenced {
			ranges = append(ranges, [2]int{starts[i], starts[i] + len(lines[i])})
		}
	}
	return substituteOutsideRanges(text, ranges, variables)
}

// offsetSpans son los code spans de unit (markdownCodeSpans) desplazados
// offset bytes.
func offsetSpans(unit string, offset int) [][2]int {
	var out [][2]int
	for _, sp := range markdownCodeSpans(unit) {
		out = append(out, [2]int{offset + sp[0], offset + sp[1]})
	}
	return out
}

// bodyCodeSpanRanges son los code spans de la prosa de una cita o un bloque
// emparejados como el HTML: sobre cada línea de prosa y sobre el texto de
// cada item ya juntado con sus líneas de continuación (splitBody), devueltos
// como rangos de text. starts[i] es el byte donde empieza la línea i.
func bodyCodeSpanRanges(text string, starts []int) [][2]int {
	var out [][2]int
	var walk func(items []*bodyItem)
	walk = func(items []*bodyItem) {
		for _, it := range items {
			out = append(out, it.spanRanges(starts)...)
			walk(it.children)
		}
	}
	for _, part := range splitBody(text) {
		if part.items != nil {
			walk(part.items)
			continue
		}
		for k, line := range part.lines {
			out = append(out, offsetSpans(line, starts[part.start+k])...)
		}
	}
	return out
}

// spanRanges son los rangos de la fuente que caen en un code span del texto
// juntado del item: cada pieza se juntó después de las anteriores y de un
// espacio por cada una.
func (it *bodyItem) spanRanges(starts []int) [][2]int {
	var out [][2]int
	for _, sp := range markdownCodeSpans(it.text) {
		at := 0
		for _, piece := range it.pieces {
			lo, hi := at, at+piece.end-piece.start
			at = hi + 1
			from, to := max(lo, sp[0]), min(hi, sp[1])
			if from >= to {
				continue
			}
			base := starts[piece.line] + piece.start - lo
			out = append(out, [2]int{base + from, base + to})
		}
	}
	return out
}

// docxFenceLines marca las líneas que caen en una cerca de backticks escrita
// dentro de la prosa, con su apertura y su cierre: la regla de CommonMark que
// usa el HTML para el código literal (fenceLines en core/renderer). Abre una
// línea de tres o más backticks con un info string sin backticks, cierra una
// de solo backticks, al menos tantos como la apertura, y una cerca sin cerrar
// llega al final.
func docxFenceLines(lines []string) []bool {
	marks := make([]bool, len(lines))
	open := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if open > 0 {
			marks[i] = true
			if len(trimmed) >= open && strings.Trim(trimmed, "`") == "" {
				open = 0
			}
			continue
		}
		n := len(trimmed) - len(strings.TrimLeft(trimmed, "`"))
		if n >= 3 && !strings.Contains(trimmed[n:], "`") {
			marks[i] = true
			open = n
		}
	}
	return marks
}

// substituteOutsideRanges sustituye `{{nombre}}` en text fuera de ranges. Un
// `{{nombre}}` no tiene backticks ni saltos de línea, así que nunca cruza el
// borde de un code span ni de una línea de cerca.
func substituteOutsideRanges(text string, ranges [][2]int, variables map[string]interface{}) string {
	sort.Slice(ranges, func(i, j int) bool { return ranges[i][0] < ranges[j][0] })
	var b strings.Builder
	last := 0
	for _, r := range ranges {
		if r[0] < last {
			r[0] = last
		}
		if r[1] <= r[0] {
			continue
		}
		b.WriteString(renderer.ProcessVariables(text[last:r[0]], variables))
		b.WriteString(text[r[0]:r[1]])
		last = r[1]
	}
	b.WriteString(renderer.ProcessVariables(text[last:], variables))
	return b.String()
}

// docxHTMLVariables sustituye `{{nombre}}` en el HTML de confianza de un
// encabezado que no se puede volver a armar desde su fuente (llegó por un
// --filter): ProcessVariablesEscapeValues, que sustituye entre etiquetas y
// escapa el valor, sin entrar a un <code>…</code>, como el HTML de core con
// el código literal.
func docxHTMLVariables(content string, variables map[string]interface{}) string {
	if len(variables) == 0 || !strings.Contains(content, "{{") {
		return content
	}
	var b strings.Builder
	for {
		open := docxCodeTagIndex(content)
		if open < 0 {
			b.WriteString(renderer.ProcessVariablesEscapeValues(content, variables))
			return b.String()
		}
		b.WriteString(renderer.ProcessVariablesEscapeValues(content[:open], variables))
		rest := content[open:]
		end := strings.Index(strings.ToLower(rest), "</code>")
		if end < 0 {
			b.WriteString(rest)
			return b.String()
		}
		end += len("</code>")
		b.WriteString(rest[:end])
		content = rest[end:]
	}
}

// docxCodeTagIndex es dónde empieza la primera etiqueta <code> (con o sin
// atributos) de html, o -1.
func docxCodeTagIndex(html string) int {
	lower := strings.ToLower(html)
	for from := 0; ; {
		i := strings.Index(lower[from:], "<code")
		if i < 0 {
			return -1
		}
		i += from
		if next := i + len("<code"); next < len(lower) && strings.IndexByte(">/ \t\n", lower[next]) >= 0 {
			return i
		}
		from = i + 1
	}
}

// textWithVariables es withVariables para un TextElement. Un encabezado con
// su fuente se vuelve a armar desde ella, como HeadingContentHTML: la fuente
// con sus variables sustituidas fuera de sus code spans y después
// HeadingHTML, con el mismo id. Solo cuando la sustitución cambia algo, así
// que un encabezado sin variables sale igual que antes. HeadingSource y
// HeadingContent pasan a ser los del encabezado armado, para que
// headingImageAlts lea los alt de sus imágenes desde la fuente sustituida.
func (g *DOCXGenerator) textWithVariables(e *ast.TextElement) *ast.TextElement {
	if len(g.variables) == 0 || !strings.Contains(e.Content, "{{") && !strings.Contains(e.HeadingSource, "{{") {
		return e
	}
	c := *e
	switch {
	case e.Level > 0 && e.HeadingSource != "" &&
		(e.Content == e.HeadingContent || e.Content == renderer.HeadingHTML(e.Level, e.HeadingSource, e.HeadingAnchor)):
		source := fieldVariables(e.HeadingSource, g.variables)
		if source == e.HeadingSource {
			return e
		}
		c.HeadingSource = source
		c.Content = renderer.HeadingHTML(e.Level, source, e.HeadingAnchor)
		c.HeadingContent = c.Content
	case e.IsRawHTML:
		c.Content = docxHTMLVariables(e.Content, g.variables)
	default:
		c.Content = docxProseVariables(e.Content, g.variables, docxLayoutLines)
	}
	return &c
}

// withVariables devuelve elem, o una copia, con las {{variables}} de la
// prosa que el DOCX escribía sin sustituir ya sustituidas como en el HTML
// (ver el comentario del principio). No toca elem: el AST es el del caller.
// Los elementos anidados (los de un bloque, los de una columna) pasan por acá
// cuando renderElement los despacha.
func (g *DOCXGenerator) withVariables(elem ast.Element) ast.Element {
	if len(g.variables) == 0 {
		return elem
	}
	lines := func(s string) string { return docxProseVariables(s, g.variables, docxLayoutLines) }
	field := func(s string) string { return fieldVariables(s, g.variables) }
	switch e := elem.(type) {
	case *ast.TextElement:
		return g.textWithVariables(e)
	case *ast.PointsElement:
		c := *e
		c.Items = pointItemsWithVariables(e.Items, lines)
		return &c
	case *ast.ChecklistElement:
		c := *e
		c.Items = checklistItemsWithVariables(e.Items, lines)
		return &c
	case *ast.TableElement:
		c := *e
		c.Headers = mapStrings(e.Headers, lines)
		if e.Rows != nil {
			c.Rows = make([][]string, len(e.Rows))
			for i, row := range e.Rows {
				c.Rows[i] = mapStrings(row, lines)
			}
		}
		return &c
	case *ast.QuoteElement:
		c := *e
		c.Content = docxProseVariables(e.Content, g.variables, docxLayoutLists)
		c.Author = field(e.Author)
		c.Source = field(e.Source)
		return &c
	case *ast.QuizElement:
		c := *e
		c.Question = lines(e.Question)
		c.Options = mapStrings(e.Options, lines)
		c.Explanation = lines(e.Explanation)
		return &c
	case *ast.PollElement:
		c := *e
		c.Question = lines(e.Question)
		c.Options = mapStrings(e.Options, lines)
		return &c
	case *ast.MetricElement:
		c := *e
		c.Label = field(e.Label)
		c.Value = field(e.Value)
		c.Delta = field(e.Delta)
		c.Caption = field(e.Caption)
		return &c
	case *ast.SpecialBlockElement:
		c := *e
		c.Title = field(e.Title)
		c.Content = docxProseVariables(e.Content, g.variables, docxLayoutLists)
		// La prosa suelta entre los elementos del bloque la escribe
		// renderSpecialBlock sin pasar por renderElement, así que se sustituye
		// acá, como la arma el HTML (renderLiteralProse). Lo demás se sustituye
		// al despacharse.
		if e.Elements != nil {
			c.Elements = make([]ast.Element, len(e.Elements))
			for i, nested := range e.Elements {
				c.Elements[i] = nested
				if text, ok := nested.(*ast.TextElement); ok && text.Level == 0 {
					t := *text
					if text.IsRawHTML {
						t.Content = docxHTMLVariables(text.Content, g.variables)
					} else {
						t.Content = docxProseVariables(text.Content, g.variables, docxLayoutLists)
					}
					c.Elements[i] = &t
				}
			}
		}
		return &c
	case *ast.GridElement:
		c := *e
		c.Content = lines(e.Content)
		if e.Columns != nil {
			c.Columns = make([]ast.ColumnElement, len(e.Columns))
			for i, column := range e.Columns {
				column.Content = lines(column.Content)
				c.Columns[i] = column
			}
		}
		return &c
	}
	return elem
}

func mapStrings(in []string, f func(string) string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = f(s)
	}
	return out
}

func pointItemsWithVariables(items []ast.PointItem, f func(string) string) []ast.PointItem {
	if items == nil {
		return nil
	}
	out := make([]ast.PointItem, len(items))
	for i, item := range items {
		item.Content = f(item.Content)
		item.SubPoints = pointItemsWithVariables(item.SubPoints, f)
		out[i] = item
	}
	return out
}

func checklistItemsWithVariables(items []ast.ChecklistItem, f func(string) string) []ast.ChecklistItem {
	if items == nil {
		return nil
	}
	out := make([]ast.ChecklistItem, len(items))
	for i, item := range items {
		item.Content = f(item.Content)
		item.SubItems = checklistItemsWithVariables(item.SubItems, f)
		out[i] = item
	}
	return out
}

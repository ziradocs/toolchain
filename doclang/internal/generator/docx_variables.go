// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"regexp"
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
// de que el DOCX lo lea. Los campos que el DOCX ya sustituía donde los
// escribe (leyendas, alt, títulos de figura, etiquetas de un code-group) no
// se tocan acá, para no sustituirlos dos veces: un valor que trae
// `{{otra}}` queda literal, como en el HTML.
//
// Un valor no mete estructura. El HTML marca los saltos de línea de un valor
// para que no partan líneas ni items, y los vuelve un <br>. En el DOCX las
// líneas, los párrafos de un callout, los items de la prosa de una cita y si
// una línea es un encabezado se deciden sobre la fuente sin sustituir, y el
// valor se sustituye adentro de cada unidad: su salto de línea queda en el
// texto del run, que Word escribe como un salto de línea (w:br), como el
// <br> del HTML. En un título de sección, donde el HTML escribe el texto
// escapado y el salto se ve como un espacio, y en el TOC estático, donde cada
// entrada es una línea, el salto es un espacio.

// docxPlaceholder es el patrón de renderer.ProcessVariables, compilado una vez.
var docxPlaceholder = regexp.MustCompile(`\{\{([a-zA-Z_][a-zA-Z0-9_]*)\}\}`)

// docxSubstitute es renderer.ProcessVariables con el patrón compilado una sola
// vez: el mismo resultado, sin compilar el regex en cada tramo.
func docxSubstitute(text string, variables map[string]interface{}) string {
	if len(variables) == 0 || !strings.Contains(text, "{{") {
		return text
	}
	return docxPlaceholder.ReplaceAllStringFunc(text, func(match string) string {
		if value, ok := variables[match[2:len(match)-2]]; ok {
			return fmt.Sprintf("%v", value)
		}
		return match
	})
}

// flatVariables es variables con cada valor escrito en una línea
// (docxFlatten), también una lista o un mapa cuyo texto ("%v") tiene un
// salto: para los campos donde el HTML escribe el valor en
// texto sin Markdown (un título de sección) o donde un salto partiría la
// unidad (una entrada del TOC, el HTML de un encabezado sin fuente). nil si
// ningún valor tiene un salto: entonces es variables.
func flatVariables(variables map[string]interface{}) map[string]interface{} {
	var flat map[string]interface{}
	for k, v := range variables {
		if !strings.ContainsAny(fmt.Sprintf("%v", v), "\r\n") {
			continue
		}
		if flat == nil {
			flat = make(map[string]interface{}, len(variables))
			for k2, v2 := range variables {
				flat[k2] = v2
			}
		}
		// Los textos de adentro primero, para que el salto final de uno no
		// deje un espacio antes del "]"; después lo que quede en el texto
		// entero, como el salto de una clave de mapa.
		flat[k] = docxFlatten(fmt.Sprintf("%v", docxFlatAny(v)))
	}
	if flat == nil {
		return variables
	}
	return flat
}

// docxFlatten escribe en una línea el texto s de un valor que tiene saltos de
// línea: sus saltos del principio y del final se van, con los espacios y tabs
// del principio de la primera línea y del final de la última, y cada salto o
// cada secuencia de saltos de adentro (LF, CRLF o CR, con las líneas vacías o
// de puros espacios que haya entre ellos y los espacios que los rodean) es un
// solo espacio. Con un
// bloque `|` de YAML de dos líneas, "uno\ndos\n" es "uno dos"; con una línea
// vacía en medio, también. Un texto sin saltos queda igual.
// Es la regla de los encabezados de core (oneLineValue en core/renderer).
func docxFlatten(s string) string {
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
	_, ranges := docxLiteralRanges(text, layout)
	return substituteRange(text, 0, len(text), ranges, variables)
}

// docxProseLines es docxProseVariables línea por línea: las líneas de text
// (las de la fuente, sin sustituir), cada una con sus variables sustituidas.
// Así un valor con un salto de línea no parte la línea donde está.
func docxProseLines(text string, variables map[string]interface{}, layout docxProseLayout) []string {
	lines := strings.Split(text, "\n")
	if len(variables) == 0 || !strings.Contains(text, "{{") {
		return lines
	}
	starts, ranges := docxLiteralRanges(text, layout)
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = substituteRange(text, starts[i], starts[i]+len(line), ranges, variables)
	}
	return out
}

// docxLiteralRanges son el byte donde empieza cada línea de text y los
// rangos de text que el HTML trata como código con la partición layout.
func docxLiteralRanges(text string, layout docxProseLayout) (starts []int, ranges [][2]int) {
	lines := strings.Split(text, "\n")
	starts = make([]int, len(lines))
	for i, off := 0, 0; i < len(lines); i++ {
		starts[i] = off
		off += len(lines[i]) + 1
	}
	if len(lines) == 1 {
		return starts, offsetSpans(text, 0)
	}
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
	sort.Slice(ranges, func(i, j int) bool { return ranges[i][0] < ranges[j][0] })
	return starts, ranges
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

// substituteRange es text[lo:hi] con `{{nombre}}` sustituido fuera de ranges
// (rangos de text, ordenados). Un `{{nombre}}` no tiene backticks ni saltos
// de línea, así que nunca cruza el borde de un code span ni de una línea.
func substituteRange(text string, lo, hi int, ranges [][2]int, variables map[string]interface{}) string {
	var b strings.Builder
	last := lo
	for _, r := range ranges {
		from, to := max(r[0], last), min(r[1], hi)
		if to <= from {
			continue
		}
		b.WriteString(docxSubstitute(text[last:from], variables))
		b.WriteString(text[from:to])
		last = to
	}
	b.WriteString(docxSubstitute(text[last:hi], variables))
	return b.String()
}

// bodyPartsWithVariables es la prosa de una cita o un bloque partida en
// tramos (splitBody) con sus {{variables}} sustituidas, como la arma el HTML
// (renderLiteralProse): las variables se sustituyen fuera del código, con la
// partición de docxLayoutLists, y la prosa se parte sobre ese texto, así que
// un valor "- x" al principio de una línea abre una lista, como en el HTML.
// Los saltos de línea de un valor van marcados mientras se parte, como hace
// core, así que no parten una línea ni un item, y después vuelven como un
// salto de línea dentro de su línea (un w:br).
func (g *DOCXGenerator) bodyPartsWithVariables(content string) []bodyPart {
	if len(g.variables) == 0 || !strings.Contains(content, "{{") {
		return splitBody(content)
	}
	_, ranges := docxLiteralRanges(content, docxLayoutLists)
	vars, newline := g.variables, ""
	for _, v := range g.variables {
		if s, ok := v.(string); ok && strings.ContainsAny(s, "\r\n") {
			var used strings.Builder
			used.WriteString(content)
			for _, v2 := range g.variables {
				fmt.Fprintf(&used, "%v", v2)
			}
			_, newline = docxValueMarks(used.String())
			break
		}
	}
	if newline != "" {
		vars = make(map[string]interface{}, len(g.variables))
		for k, v := range g.variables {
			if s, ok := v.(string); ok {
				v = strings.NewReplacer("\r\n", newline, "\r", newline, "\n", newline).Replace(s)
			}
			vars[k] = v
		}
	}
	parts := splitBody(substituteRange(content, 0, len(content), ranges, vars))
	if newline == "" {
		return parts
	}
	restore := func(s string) string { return strings.ReplaceAll(s, newline, "\n") }
	var walk func(items []*bodyItem)
	walk = func(items []*bodyItem) {
		for _, it := range items {
			it.text = restore(it.text)
			walk(it.children)
		}
	}
	for i := range parts {
		walk(parts[i].items)
		for k := range parts[i].lines {
			parts[i].lines[k] = restore(parts[i].lines[k])
		}
	}
	return parts
}

// docxHTMLVariables sustituye `{{nombre}}` en el HTML de confianza de un
// encabezado que no se puede volver a armar desde su fuente (llegó por un
// --filter), como ProcessVariablesEscapeValues con el código literal: solo
// en el texto entre etiquetas, fuera de un <code>…</code>, con el valor
// escapado. Recorre las etiquetas como core (htmlTagEnd e isTag), así que un
// "<code" dentro de un atributo no abre código, y nunca convierte el texto
// entero a minúsculas (eso cambia el largo en bytes de runas como İ o K, y
// las posiciones ya no caen en el texto original). Los saltos de línea de un
// valor salen como espacio, que es como se ven en el HTML.
func docxHTMLVariables(content string, variables map[string]interface{}) string {
	if len(variables) == 0 || !strings.Contains(content, "{{") {
		return content
	}
	flat := flatVariables(variables)
	substitute := func(segment string) string {
		return docxPlaceholder.ReplaceAllStringFunc(segment, func(match string) string {
			if value, ok := flat[match[2:len(match)-2]]; ok {
				return renderer.EscapeHTML(fmt.Sprintf("%v", value))
			}
			return match
		})
	}
	inCode := false
	var b strings.Builder
	for {
		start := strings.IndexByte(content, '<')
		if start < 0 {
			if !inCode {
				content = substitute(content)
			}
			b.WriteString(content)
			return b.String()
		}
		end := docxHTMLTagEnd(content, start)
		if inCode {
			b.WriteString(content[:start])
		} else {
			b.WriteString(substitute(content[:start]))
		}
		tag := content[start:end]
		b.WriteString(tag)
		switch {
		case docxIsTag(tag, "code"):
			inCode = true
		case docxIsTag(tag, "/code"):
			inCode = false
		}
		content = content[end:]
	}
}

// docxIsTag dice si tag (una etiqueta HTML completa, "<…>") es la etiqueta
// name ("code", "/code"), con o sin atributos: isTag de core/renderer. Solo
// mira el principio de la etiqueta.
func docxIsTag(tag, name string) bool {
	head := tag
	if len(head) > len(name)+2 {
		head = head[:len(name)+2]
	}
	rest, ok := strings.CutPrefix(strings.ToLower(head), "<"+name)
	return ok && rest != "" && (rest[0] == '>' || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '\n' || rest[0] == '/')
}

// docxHTMLTagEnd es htmlTagEnd de core/renderer: el índice que sigue al ">"
// que cierra la etiqueta que empieza en text[start], saltando los ">" de un
// valor entre comillas, o len(text) si no cierra.
func docxHTMLTagEnd(text string, start int) int {
	const (
		inName = iota
		beforeValue
		unquotedValue
		quotedValue
	)
	state := inName
	var quote byte
	for i := start + 1; i < len(text); i++ {
		c := text[i]
		space := c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
		switch state {
		case quotedValue:
			if c == quote {
				state = inName
			}
		case beforeValue:
			switch {
			case c == '>':
				return i + 1
			case c == '"' || c == '\'':
				quote, state = c, quotedValue
			case !space:
				state = unquotedValue
			}
		case unquotedValue:
			switch {
			case c == '>':
				return i + 1
			case space:
				state = inName
			}
		default:
			switch c {
			case '>':
				return i + 1
			case '=':
				state = beforeValue
			}
		}
	}
	return len(text)
}

// docxValueMarks son dos caracteres de uso privado que no aparecen en used,
// para marcar los backticks y los saltos de línea de los valores de un
// encabezado como lo hace core (pickMarks): así un valor no cambia los code
// spans de la fuente ni parte el encabezado. Vacío si no quedan dos libres.
func docxValueMarks(used string) (tick, newline string) {
	present := map[rune]bool{}
	for _, r := range used {
		if r >= 0xE000 && r <= 0xF8FF {
			present[r] = true
		}
	}
	var picked []string
	for r := rune(0xE000); r <= 0xF8FF && len(picked) < 2; r++ {
		if !present[r] {
			picked = append(picked, string(r))
		}
	}
	if len(picked) < 2 {
		return "", ""
	}
	return picked[0], picked[1]
}

// rebuildHeading arma el encabezado e desde su fuente con las variables
// sustituidas fuera de sus code spans, como HeadingContentHTML: los saltos de
// línea de un valor son un espacio (flatVariables), como en el título de la
// sección, en el TOC y en el encabezado que llega por --filter (antes salían
// como un w:br, y con --filter como espacio), y los backticks de un valor van
// marcados por el Markdown inline (no forman code spans de la fuente) y
// después vuelven como un backtick. Devuelve el HTML interior del encabezado,
// o ok false si la sustitución no cambia nada.
func (g *DOCXGenerator) rebuildHeading(e *ast.TextElement) (c *ast.TextElement, inner string, ok bool) {
	variables := flatVariables(g.variables)
	source := e.HeadingSource
	plain := fieldVariables(source, variables)
	if plain == source {
		return e, "", false
	}
	var used strings.Builder
	used.WriteString(source)
	marked := false
	for _, m := range docxPlaceholder.FindAllStringSubmatch(source, -1) {
		if v, ok := variables[m[1]]; ok {
			s := fmt.Sprintf("%v", v)
			used.WriteString(s)
			marked = marked || strings.Contains(s, "`")
		}
	}
	var tick string
	if marked {
		tick, _ = docxValueMarks(used.String())
	}
	markedSource := plain
	if tick != "" {
		markedVars := make(map[string]interface{}, len(variables))
		for k, v := range variables {
			markedVars[k] = strings.ReplaceAll(fmt.Sprintf("%v", v), "`", tick)
		}
		markedSource = fieldVariables(source, markedVars)
	}
	inner = renderer.ProcessInlineMarkdownSecureLine(markedSource)
	if tick != "" {
		inner = strings.ReplaceAll(inner, tick, "`")
	}
	copied := *e
	copied.HeadingSource = plain
	copied.Content = fmt.Sprintf("<h%d id=\"%s\">%s</h%d>", e.Level, e.HeadingAnchor, inner, e.Level)
	copied.HeadingContent = copied.Content
	return &copied, inner, true
}

// textWithVariables es withVariables para un TextElement. Un encabezado con
// su fuente se vuelve a armar desde ella (rebuildHeading), con el mismo id:
// los ids, los marcadores y los vínculos internos no cambian. Solo cuando la
// sustitución cambia algo, así que un encabezado sin variables sale igual
// que antes. HeadingSource y HeadingContent pasan a ser los del encabezado
// armado, para que headingImageAlts lea los alt de sus imágenes desde la
// fuente sustituida, y el HTML interior queda en g.headingInner para que
// renderText y collectHeadings no lo vuelvan a sacar con un regex que no
// cruza un salto de línea.
//
// Un encabezado sin fuente, o un texto que es un encabezado por su forma
// ("## x", un <h2> crudo de un --filter), lleva los saltos de línea de un
// valor como espacio: ahí el DOCX lee el texto de una línea.
func (g *DOCXGenerator) textWithVariables(e *ast.TextElement) *ast.TextElement {
	if len(g.variables) == 0 || !strings.Contains(e.Content, "{{") && !strings.Contains(e.HeadingSource, "{{") {
		return e
	}
	if e.Level > 0 && e.HeadingSource != "" &&
		(e.Content == e.HeadingContent || e.Content == renderer.HeadingHTML(e.Level, e.HeadingSource, e.HeadingAnchor)) {
		c, inner, ok := g.rebuildHeading(e)
		if ok {
			if g.headingInner == nil {
				g.headingInner = map[*ast.TextElement]string{}
			}
			g.headingInner[c] = inner
		}
		return c
	}
	c := *e
	switch {
	case e.IsRawHTML:
		c.Content = docxHTMLVariables(e.Content, g.variables)
	case e.Level > 0 || docxTextIsHeading(e.Content):
		c.Content = docxProseVariables(e.Content, flatVariables(g.variables), docxLayoutLines)
	default:
		c.Content = docxProseVariables(e.Content, g.variables, docxLayoutLines)
	}
	return &c
}

// docxTextIsHeading dice si renderText escribe content (un TextElement sin
// Level) como encabezado: un <h2>, <h3> o <h4> al principio, o una línea
// "## ", "### " o "#### ".
func docxTextIsHeading(content string) bool {
	for _, p := range docxLevelessHeadingPatterns {
		if p.MatchString(content) {
			return true
		}
	}
	return false
}

// docxLevelessHeadingPatterns son los que prueba renderText para un
// TextElement sin Level.
var docxLevelessHeadingPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^<h2[^>]*>(.+?)</h2>`),
	regexp.MustCompile(`^<h3[^>]*>(.+?)</h3>`),
	regexp.MustCompile(`^<h4[^>]*>(.+?)</h4>`),
	regexp.MustCompile(`^## (.+)`),
	regexp.MustCompile(`^### (.+)`),
	regexp.MustCompile(`^#### (.+)`),
}

// withVariables devuelve elem, o una copia, con las {{variables}} de la
// prosa que el DOCX escribía sin sustituir ya sustituidas como en el HTML
// (ver el comentario del principio). No toca elem: el AST es el del caller.
// Los elementos anidados (los de un bloque, los de una columna) pasan por acá
// cuando renderElement los despacha. La prosa de una cita o un callout y las
// líneas de una columna de grid no se sustituyen acá, sino donde el DOCX las
// parte (bodyPartsWithVariables, docxProseLines), para que un valor no meta
// estructura.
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
		return &c
	case *ast.GridElement:
		c := *e
		c.Content = lines(e.Content)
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

// docxFlatAny es v con cada texto, también los de una lista o un mapa (claves
// incluidas) a cualquier profundidad, escrito en una línea (docxFlatten): así "%v" de una
// lista ["uno\ndos\n"] es "[uno dos]" y no "[uno dos ]".
func docxFlatAny(v interface{}) interface{} {
	switch x := v.(type) {
	case string:
		return docxFlatten(x)
	case []interface{}:
		out := make([]interface{}, len(x))
		for i, e := range x {
			out[i] = docxFlatAny(e)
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
			out[docxFlatten(k)] = docxFlatAny(x[k])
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
			out[docxFlatAny(e.k)] = docxFlatAny(e.v)
		}
		return out
	}
	return v
}

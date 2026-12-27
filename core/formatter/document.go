// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"fmt"
	"regexp"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/internal/elements"
	"go.ziradocs.com/core/v2/internal/fence"
	"go.ziradocs.com/core/v2/internal/footnote"
	"go.ziradocs.com/core/v2/renderer"
)

// FormatDocument serializa doc a la forma canónica de DocLang: `# título`
// por sección (blockType "title" en Heading, "content" en Title — espejo
// de parser.DocumentFlexParser.parseSection), y elementos en su sintaxis
// flex (Markdown): "- item"/"1. item" para POINTS, fenced ``` para CODE,
// "![alt](src)" para IMAGE, "> cita" para QUOTE, "- [x] item" para
// CHECKLIST. Su par es FormatDocumentStrict, que emite el mismo AST en el
// dialecto strict (bloques SECTION); el contrato de ambos es el mismo:
// determinista, idempotente, y cubre solo lo que el parser realmente puede
// producir. Aplicar uno a un documento escrito en el otro dialecto es
// transpilar, no formatear.
//
// Los elementos de bloque (:::especial, :::code-group, <<mermaid>>,
// <<plantuml>>, <<chart:...>>, <<map>>, @directivas) usan EXACTAMENTE la
// misma sintaxis en flex que en strict — confirmado leyendo CanParse() de
// cada parser modular, ninguno rama por ctx.Mode más allá de TEXT/POINTS/
// CODE/IMAGE/QUOTE/CHECKLIST — así que formatDocument reusa los
// serializadores compartidos (formatSpecialBlock, formatCodeGroup,
// formatMermaid, formatPlantUML, formatChart, formatMap, formatDirective)
// en vez de duplicarlos.
func FormatDocument(doc *ast.AST) (string, error) {
	if err := validateLiteralRepresentation(doc); err != nil {
		return "", err
	}
	out, err := formatDocumentWithoutIDs(doc)
	if err != nil {
		return "", err
	}
	return formatNodeIDs(doc, out, true)
}

func formatDocumentWithoutIDs(doc *ast.AST) (string, error) {
	var b strings.Builder

	var fm string
	if fmNode := extensionFrontMatter(doc, "flex"); fmNode != nil {
		var err error
		fm, err = formatFrontMatter(fmNode, frontMatterOverrides(fmNode, ""), frontMatterFallbacks(fmNode))
		if err != nil {
			return "", err
		}
	}
	b.WriteString(fm)

	hasTitleBlock := false
	anchorPlan := planDocumentAnchors(doc)
	tildeText := hasTildeFenceText(doc)
	for i, block := range doc.ContentBlocks {
		if i > 0 || fm != "" {
			b.WriteString("\n")
		}
		blockText, err := formatDocumentSection(&block, &hasTitleBlock, i == 0, ast.UsesMathSource(doc), fm, anchorPlan, tildeText)
		if err != nil {
			return "", err
		}
		b.WriteString(blockText)
	}

	return b.String(), nil
}

// formatDocumentSection espeja parser.DocumentFlexParser.parseSection: el
// PRIMER bloque del documento se parsea como blockType "title" (su texto
// va a Heading); todos los siguientes son "content" (texto en Title). El
// formatter no puede leer BlockType para decidir esto de forma confiable
// (el AST puede haberse construido de otras formas), así que sigue la
// MISMA regla posicional que el parser: primer bloque → Heading.
//
// Excepción: un PRIMER bloque sin Title ni Heading es la sección inicial sin
// encabezado que el parser arma con el contenido previo al primer `#` (ver
// parseSection). Se escribe sin línea `# ` —una `# ` vacía no vuelve a
// parsearse como encabezado y dejaría un `#` suelto en el contenido— y no
// consume la regla posicional: el parser sigue marcando "title" al primer
// `#` real, venga o no después de ese preámbulo.
func formatDocumentSection(block *ast.ContentBlock, hasTitleBlock *bool, first, literalMath bool, frontMatter string, anchorPlan documentAnchorPlan, tildeText bool) (string, error) {
	var b strings.Builder

	headless := first && block.Title == "" && block.Heading == ""
	if !headless {
		title := block.Title
		if !*hasTitleBlock {
			title = block.Heading
			*hasTitleBlock = true
		}
		fmt.Fprintf(&b, "# %s\n", title)
	}

	// Separador en blanco entre cada elemento: DocumentFlexParser corre por
	// defecto con normalización AI habilitada (NewDocumentFlexParserWithNormalization),
	// cuyas heurísticas de estructura reclasifican un "## heading" pegado
	// sin línea en blanco al elemento anterior (p. ej. justo después de un
	// "<<end>>" de chart) como texto en negrita en vez de subsection header
	// — confirmado empíricamente con examples/dimensions_test.doclang. El
	// corpus real de DocLang siempre separa elementos con línea en blanco
	// (ver el mismo archivo); replicar esa convención evita el gap.
	var prev ast.Element
	for _, el := range block.Elements {
		elText, err := formatDocumentElement(footnoteSource(el), literalMath, frontMatter, anchorPlan, tildeText)
		if err != nil {
			return "", err
		}
		if elText == "" {
			continue
		}
		// La sección sin encabezado no tiene línea `# ` que separar del
		// primer elemento: sin esto el documento abriría con una línea en
		// blanco.
		if (!headless || b.Len() > 0) && !mixedList(prev, el) {
			b.WriteString("\n")
		}
		if continuesList(prev, el) {
			b.WriteString("\n")
		}
		b.WriteString(elText)
		prev = el
	}

	return b.String(), nil
}

// continuesList dice si b, escrito después de la lista a con una sola línea en
// blanco, se leería como parte de ella. Con dos, la lista termina.
func continuesList(a, b ast.Element) bool {
	if text, ok := b.(*ast.TextElement); ok {
		// "a. x" sigue una lista, pero sola es un párrafo.
		if !(&elements.PointsParser{}).IsListItem(text.Content) {
			return false
		}
		switch a.(type) {
		case *ast.PointsElement, *ast.ChecklistElement:
			return true
		}
		return false
	}
	switch a := a.(type) {
	case *ast.ChecklistElement:
		_, ok := b.(*ast.ChecklistElement)
		return ok
	case *ast.PointsElement:
		b, ok := b.(*ast.PointsElement)
		return ok && a.ListType == b.ListType && listDelimiter(a) == listDelimiter(b)
	}
	return false
}

// mixedList dice si a y b son los tramos de una lista de viñetas que mezcla
// items con y sin casilla (elements.splitTasks). Se escriben juntos, y al
// releerlos se vuelven a partir en el mismo lugar.
func mixedList(a, b ast.Element) bool {
	_, taskFirst := a.(*ast.ChecklistElement)
	points, ok := b.(*ast.PointsElement)
	if !taskFirst {
		points, ok = a.(*ast.PointsElement)
		_, taskFirst = b.(*ast.ChecklistElement)
	}
	return taskFirst && ok && points.ListType == "unordered"
}

// listDelimiter es el delimitador con que se escriben los números de la lista.
func listDelimiter(e *ast.PointsElement) string {
	if e.ListType == "ordered" && len(e.Items) > 0 && e.Items[0].Delimiter != "" {
		return e.Items[0].Delimiter
	}
	return "."
}

// footnoteSource devuelve el elemento de una sección como se escribe en la
// fuente: si es una nota con varios párrafos, una copia con la sangría que
// los mantiene en ella al releer (footnote.Source). Si no, el mismo. No se
// aplica a lo anidado: dentro de un bloque `[^x]:` no define una nota.
func footnoteSource(el ast.Element) ast.Element {
	t, ok := el.(*ast.TextElement)
	if !ok || t.IsRawHTML {
		return el
	}
	source := footnote.Source(t.Content)
	if source == t.Content {
		return el
	}
	c := *t
	c.Content = source
	return &c
}

func formatDocumentElement(el ast.Element, literalMath bool, frontMatter string, anchorPlan documentAnchorPlan, tildeText bool) (string, error) {
	var body string
	var err error

	switch e := el.(type) {
	case *ast.TextElement:
		if e.IsRawHTML {
			body, err = formatSubsectionHeading(e)
		} else {
			body = e.Content
		}
	case *ast.HeadingElement:
		// El flex de DocLang deriva el anchor del texto (contando los
		// repetidos, ver planDocumentAnchors) y no tiene sintaxis para
		// declararlo; un anchor que no se re-deriva se perdería, así que se
		// rechaza en vez de emitir un `##` que cambiaría el destino de una
		// referencia. El texto es la fuente autoral exacta.
		if e.Level < 2 || e.Level > 6 {
			err = newUnsupported("heading", fmt.Sprintf("a level %d heading cannot be represented in DocLang flex (2-6)", e.Level))
		} else if anchorPlan.mustDeclare(e) {
			err = newUnsupported("heading", fmt.Sprintf("the anchor %q is not derived from %q and DocLang flex cannot declare it; use the strict dialect", e.Anchor, e.Text))
		} else if strings.ContainsAny(e.Text, "\r\n") {
			err = newUnsupported("heading", "the text of a heading cannot contain line breaks")
		} else {
			body = strings.Repeat("#", e.Level) + " " + e.Text
		}
	case *ast.PointsElement:
		body = formatPointList(e.Items, e.ListType, false, e.Start)
	case *ast.CodeElement:
		body, err = formatFlexCode(e, tildeText)
	case *ast.ImageElement:
		body, err = formatFlexImage(e)
	case *ast.TableElement:
		// formatTableElement is shared with strict.go: elements.TableParser's
		// TABLE-block handling (caption:/label:/cells:) was never mode-gated,
		// and issue #20 additionally widened its CanParse to flex — so
		// nothing here is actually strict-only. This used to hand-roll a
		// Caption-only guard that unconditionally fell back to the pipe
		// form otherwise, silently dropping Label and any non-trivial Cells
		// structure (row-scoped headers, colspan, rowspan) on fmt --write —
		// a real data-loss bug found in code review.
		body, err = formatTableElement(e, true)
	case *ast.QuoteElement:
		body, err = formatFlexQuote(e)
	case *ast.ChecklistElement:
		body = formatFlexChecklist(e.Items)
	case *ast.QuizElement:
		body, err = formatQuiz(e)
	case *ast.PollElement:
		body, err = formatPoll(e)
	case *ast.MetricElement:
		body, err = formatMetric(e)
	case *ast.SpecialBlockElement:
		body, err = formatFlexSpecialBlock(e, frontMatter, anchorPlan)
	case *ast.CodeGroupElement:
		body, err = formatCodeGroup(e)
	case *ast.MermaidElement:
		body, err = formatMermaid(e)
	case *ast.PlantUMLElement:
		body, err = formatPlantUML(e)
	// Compartido con strict.go igual que formatMermaid/formatPlantUML: el
	// bloque <<math>>…<<end>> es sintaxis válida en flex (MathParser.CanParse
	// lo acepta en ambos modos, internal/elements/math.go:28), así que la
	// misma serialización re-parsea en los dos dialectos. Un documento que
	// escribió $$…$$ sale canonicalizado a <<math>>, que es lo que hace fmt.
	case *ast.MathElement:
		body, err = formatMath(e, !literalMath)
	case *ast.ChartElement:
		body, err = formatChart(e)
	case *ast.MapElement:
		body, err = formatMap(e)
	case *ast.MediaElement:
		body, err = formatMedia(e)
	case *ast.DirectiveNode:
		body, err = formatDirective(e)
	case *ast.GridElement:
		err = newUnsupported(string(e.GetType()), "DocLang has no text syntax for GRID")
	default:
		err = newUnsupported(string(el.GetType()), "element type not recognized by the DocLang formatter")
	}
	if err != nil {
		return "", err
	}
	if body == "" {
		return "", nil
	}
	// Ver el comentario equivalente en formatStrictElement: normaliza el
	// trailing "\n" para que el contenido multi-línea no deje una línea en
	// blanco fantasma antes del siguiente elemento.
	return strings.TrimRight(body, "\n") + "\n", nil
}

// subsectionHeadingRe extrae nivel + texto interno de "<h2 id=\"...\">...</h2>"
// — la forma exacta que parser.DocumentFlexParser.parseSubsectionHeader
// produce (ver parser/document_flex.go:348) para cada línea "##"/"###".
var subsectionHeadingRe = regexp.MustCompile(`(?s)^<h([1-6])(?: id="[^"]*")?>(.*)</h[1-6]>$`)

// formatSubsectionHeading reconstruye "## texto" desde el TextElement
// RawHTML que el parser produce para subsection headers. Mientras el elemento
// conserve el texto que escribió el autor (HeadingSource, en memoria) lo
// escribe tal cual, con su formato inline Markdown. Un AST sin esa fuente
// (llegado por JSON o por un filtro) no tiene forma de distinguir "**bold**" de
// un "<strong>bold</strong>" tecleado a mano en el HTML guardado, así que ahí
// es best-effort: stripTags deja el texto y descarta las tags (la única pérdida
// de fidelidad que queda en el formatter de DocLang, y sólo por esa ruta).
func formatSubsectionHeading(e *ast.TextElement) (string, error) {
	m := subsectionHeadingRe.FindStringSubmatch(e.Content)
	if m == nil {
		// No es un header de subsección — es un TextElement RawHTML "genérico"
		// (contenido HTML explícito del autor). No hay sintaxis flex para
		// reinyectar HTML crudo de vuelta de forma que el parser lo re-detecte
		// como tal (el fallback de TEXT en flex no reconoce HTML).
		return "", newUnsupported("text", "a TextElement with IsRawHTML=true that is not a subsection header <hN> cannot be represented in the DocLang flex dialect")
	}
	// issue #63 (code review finding #3): a diferencia de **bold**/*italic*/
	// `code` (que stripTags colapsa perdiendo solo el ÉNFASIS visual), un
	// <span lang="xx"> dentro del heading marca un pasaje en OTRO IDIOMA —
	// stripTags a secas lo colapsaría a texto liso, indistinguible de nunca
	// haber estado marcado, un defecto de accesibilidad silencioso. A
	// diferencia de bold/italic, este SÍ es invertible sin ambigüedad (no
	// hay una forma "tecleada a mano" del atributo lang que colisione con
	// [texto]{lang=xx} la manera en que <strong> colisiona con **texto**),
	// así que en vez de fallar fuerte se reconstruye la sintaxis fuente
	// antes de que stripTags corra sobre el resto del heading.
	level := m[1]
	if source, ok := authoredHeadingText(e); ok {
		return strings.Repeat("#", int(level[0]-'0')) + " " + source, nil
	}
	inner := stripTags(renderer.LangSpanHTMLToSource(escapeLiteralDelimiters(m[2])))
	return strings.Repeat("#", int(level[0]-'0')) + " " + inner, nil
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

// escapeLiteralDelimiters escribe con barra los delimitadores que el HTML de
// un encabezado muestra como texto, antes de que stripTags lo aplane a
// fuente: un `*` siempre (uno solo puede abrir una cursiva), y un `=` o un
// `~` solo pegado a otro igual (`==` y `~~` son los delimitadores; uno suelto
// nunca abre). No toca el interior de una etiqueta; sí el de un <code>,
// porque stripTags también aplana el código a texto. Es el inverso de los
// escapes de renderer (escapeInlineDelimiters): sin esto, `Sub \*h\*`
// volvía a la fuente como `Sub *h*` y al reparsear salía en cursiva.
func escapeLiteralDelimiters(html string) string {
	if !strings.ContainsAny(html, "*=~") {
		return html
	}
	var b strings.Builder
	inTag := false
	for i := 0; i < len(html); i++ {
		c := html[i]
		switch {
		case inTag:
			if c == '>' {
				inTag = false
			}
		case c == '<':
			inTag = true
		case c == '*' || (c == '=' || c == '~') && (i > 0 && html[i-1] == c || i+1 < len(html) && html[i+1] == c):
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}

func stripTags(s string) string {
	s = tagRe.ReplaceAllString(s, "")
	// renderer.UnescapeHTML es el inverso exacto de renderer.EscapeHTML —
	// compartido con renderer.extractLangRunsFromHTML (issue #63 code
	// review, finding #6) para que las dos rutas de "des-renderizar" HTML
	// nunca puedan divergir sobre qué entidades decodifican.
	return renderer.UnescapeHTML(s)
}

func formatFlexCode(e *ast.CodeElement, tildeText bool) (string, error) {
	info := e.Language
	if info == "math" && e.Filename == "" {
		// Una cerca ```math cerrada es una ecuación en flex: escrita así, el
		// código (un ```math sin cierre, que el parser lee como código hasta
		// el final) se volvería a leer como fórmula.
		return "", newUnsupported("code", "a code block whose language is exactly \"math\" reads back as an equation in DocLang flex; use the strict dialect (--strict)")
	}
	if e.Filename != "" {
		if err := checkCodeFilename(e); err != nil {
			return "", err
		}
		info += " " + e.Filename
	}
	// La cerca es una más larga que la línea de solo backticks más larga del
	// contenido (fence.For): con la regla de internal/fence, una ``` del
	// contenido cerraría una cerca de tres al releerla.
	// Si el documento tiene una línea de texto que abriría una cerca de
	// tildes, una cerca de tildes escrita aquí la cerraría al releer: se
	// prefieren los backticks (fence.ForBackticksFirst).
	forContent := fence.For
	if tildeText {
		forContent = fence.ForBackticksFirst
	}
	f, ok := forContent(e.Content)
	if !ok {
		return "", newUnsupported("code", "no code fence reads the block back the same (it holds a lone line of tildes and a line of backticks that would end a backtick fence early); use the strict dialect (--strict)")
	}
	return f + info + "\n" + e.Content + "\n" + f, nil
}

// formatFlexImage serializa "![alt](source)". No hay forma de portar
// Caption ni Context en la sintaxis Markdown de imagen — ambos se
// re-derivan en el parser a partir de heurísticas de posición
// (detectImageContext), no de texto explícito, así que Context nunca causa
// una pérdida real (se recalcula igual en el reparse); Caption sí, y se
// reporta en vez de perderse en silencio.
func formatFlexImage(e *ast.ImageElement) (string, error) {
	if e.Caption != "" {
		return "", newUnsupported("image", "image.Caption cannot be represented in the DocLang Markdown image syntax")
	}
	attrs := ""
	if e.Fit != "" || e.Focus != "" || e.Bleed {
		parts := make([]string, 0, 3)
		if e.Fit != "" {
			parts = append(parts, "fit="+e.Fit)
		}
		if e.Focus != "" {
			parts = append(parts, "focus="+quote(e.Focus))
		}
		if e.Bleed {
			parts = append(parts, "bleed=true")
		}
		attrs = "{" + strings.Join(parts, " ") + "}"
	}
	dest, err := markdownImageDestination(e.Source, e.Title)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("![%s](%s)%s", e.Alt, dest, attrs), nil
}

// markdownImageDestination escribe el destino de una imagen Markdown para
// que el parser lo vuelva a leer igual: entre <...> cuando la ruta lleva
// espacios o no se puede escribir suelta (paréntesis desbalanceados), y el
// título entre comillas, con \ y " escapados.
func markdownImageDestination(source, title string) (string, error) {
	dest := source
	if !bareDestinationRoundTrips(source) {
		if strings.ContainsAny(source, "<>\r\n") || strings.HasSuffix(source, "\\") {
			return "", newUnsupported("image", fmt.Sprintf("image source %q cannot be represented in the Markdown image syntax", source))
		}
		dest = "<" + source + ">"
	}
	if title != "" {
		if strings.ContainsAny(title, "\r\n") {
			return "", newUnsupported("image", "a multi-line image.Title cannot be represented in the Markdown image syntax")
		}
		dest += ` "` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(title) + `"`
	}
	return dest, nil
}

// bareDestinationRoundTrips dice si source, escrito sin <...>, se vuelve a
// leer como el mismo destino.
func bareDestinationRoundTrips(source string) bool {
	if source == "" || strings.HasPrefix(source, "<") {
		return false
	}
	d, ok := renderer.ParseLinkDestination(source + ")")
	return ok && !d.Spaced && d.Title == "" && d.Dest == source && d.Consumed == len(source)+1
}

// formatFlexQuote serializa "> línea" por línea, con "-- Autor" final si
// Author está poblado (ver QuoteParser.parseFlex). Source no tiene forma
// flex (solo el keyword SOURCE: existe en modo strict, que DocLang nunca
// usa) — se reporta en vez de perderse.
func formatFlexQuote(e *ast.QuoteElement) (string, error) {
	if e.Source != "" {
		return "", newUnsupported("quote", "quote.Source cannot be represented in the DocLang flex dialect (SOURCE: is strict-only syntax)")
	}
	var b strings.Builder
	for i, line := range strings.Split(e.Content, "\n") {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString("> " + line)
	}
	if e.Author != "" {
		fmt.Fprintf(&b, "\n-- %s", e.Author)
	}
	return b.String(), nil
}

func formatFlexChecklist(items []ast.ChecklistItem) string {
	var b strings.Builder
	for i, item := range items {
		if i > 0 {
			b.WriteString("\n")
		}
		mark := " "
		if item.Checked {
			mark = "x"
		}
		fmt.Fprintf(&b, "- [%s] %s", mark, itemSource(item.Content, 2))
		if len(item.SubItems) > 0 {
			b.WriteString("\n")
			b.WriteString(indent(formatFlexChecklist(item.SubItems), 2))
		}
	}
	return b.String()
}

// hasTildeFenceText dice si algún texto de doc tiene una línea que abriría
// una cerca de tildes (~~~, ~~~ separador): el parser la leyó como texto
// porque no tenía cierre, y una cerca de tildes escrita después la cerraría.
func hasTildeFenceText(doc *ast.AST) bool {
	found := false
	_ = ast.Walk(doc, func(n ast.Node) error {
		t, ok := n.(*ast.TextElement)
		if !ok || found {
			return nil
		}
		for _, line := range strings.Split(t.Content, "\n") {
			if f, ok := fence.Open(strings.TrimSpace(line)); ok && f.Char == '~' {
				found = true
				break
			}
		}
		return nil
	})
	return found
}

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"fmt"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/internal/fence"
	"go.ziradocs.com/core/v2/internal/footnote"
	"go.ziradocs.com/core/v2/internal/htmlcomment"
)

// EmptyTextRuleID es el aviso de un TEXT strict sin contenido. Es warning en
// todos los dialectos, también en documento strict: un TEXT vacío no se
// traga ni descarta nada, y subirlo a error rompería documentos que ya
// compilaban.
const EmptyTextRuleID = "TEXT001"

// AbsorbedElementRuleID es el aviso de un TEXT strict sin cuerpo propio que
// se lleva como párrafo a un elemento escrito a su misma sangría (ver
// OpensElementAfterEmptyText). Es warning: el TEXT se lee como siempre, y
// el aviso solo nombra lo que pasó.
const AbsorbedElementRuleID = "TEXT002"

// TextParser maneja elementos de texto (fallback parser)
type TextParser struct{}

// CanParse siempre retorna true ya que es el parser de fallback
func (p *TextParser) CanParse(line string, mode string) bool {
	trimmed := strings.TrimSpace(line)

	// In strict mode, handle TEXT keyword
	if mode == "strict" && strings.HasPrefix(trimmed, "TEXT") {
		return true
	}

	// In flex mode, any non-empty line that's not handled by other parsers
	// becomes text. This is the fallback parser.
	if mode == "flex" && trimmed != "" {
		return true
	}

	return false
}

// Parse parsea texto desde las líneas proporcionadas
func (p *TextParser) Parse(ctx *ParseContext, startIndex int) *ParseResult {
	if startIndex >= len(ctx.Lines) {
		return &ParseResult{
			Element:       nil,
			ConsumedLines: 0,
			Error:         nil,
		}
	}

	if definitions := linkDefinitions(ctx, startIndex); definitions != nil {
		return definitions
	}

	pos := ctx.Position(startIndex)
	line := strings.TrimSpace(ctx.Lines[startIndex])
	consumed := 0

	var content strings.Builder
	var notes *strictNotes // nil salvo en un documento
	if ctx.DocumentMarkdown {
		notes = &strictNotes{}
	}
	var diags []diagnostics.Diagnostic

	if ctx.Mode == "strict" && strings.HasPrefix(line, "TEXT") { // Skip TEXT line
		// El texto de la propia línea TEXT (`TEXT hola`, `TEXT: hola`) es la
		// primera línea del párrafo: el cuerpo, las líneas sangradas de
		// abajo, sigue a continuación. Las líneas que el TEXT toma no
		// cambian. Lo que keywordLineText no lee (`TEXTO citado`, un \ref)
		// es STRICT004.
		header, fix := keywordLineText(line, "TEXT")
		if fix != "" {
			diags = append(diags, keywordLineTextWarning(ctx, startIndex, "TEXT", "text-parser", fix))
		}
		if header != "" {
			content.WriteString(header)
			content.WriteString(" ")
			notes.add(startIndex, proseLine{header, ctx.hardBreak(ctx.Lines[startIndex])}, ctx.FootnoteDefinitions && footnote.Opens(header), 0)
		}
		headerIndent := CalculateIndentLevel(ctx.Lines[startIndex])
		textLine := startIndex
		consumed++
		startIndex++

		// first es la primera línea con texto del cuerpo y last la última;
		// sirven solo para los avisos, no cambian qué se lee.
		first, last := -1, -1

		// Collect indented lines as content
		expectedIndent := -1 // Auto-detect indentation level
		for i := startIndex; i < len(ctx.Lines); i++ {
			line := ctx.Lines[i]
			currentIndent := CalculateIndentLevel(line)
			trimmedLine := strings.TrimSpace(line)

			// Skip empty lines
			if trimmedLine == "" {
				consumed++
				notes.blank()
				continue
			}

			// Auto-detect expected indentation from first non-empty line
			if expectedIndent == -1 && currentIndent > 0 {
				expectedIndent = currentIndent
			}

			// If we haven't detected indentation yet and line has no indentation, break
			if expectedIndent == -1 && currentIndent == 0 {
				break
			}

			// Check if this line should be part of the text block
			if expectedIndent > 0 && currentIndent < expectedIndent {
				break
			}

			// En un documento, un comentario es su propio texto, con las líneas
			// que ocupe.
			if end, ok := ctx.commentAt(i); ok {
				content.WriteString("<!-- ")
				notes.comment(i, htmlcomment.Text(ctx.Lines[i:end+1]))
				if first == -1 {
					first = i
				}
				last = end
				consumed += end - i + 1
				i = end
				continue
			}

			// Add the content with space separator
			if trimmedLine != "" {
				content.WriteString(trimmedLine)
				content.WriteString(" ")
				notes.add(i, ctx.proseLine(line), ctx.FootnoteDefinitions && currentIndent-expectedIndent < footnote.Indent && footnote.Opens(trimmedLine), currentIndent-expectedIndent)
				if first == -1 {
					first = i
				}
				last = i
			}
			consumed++
		}
		if d := emptyTextDiagnostic(ctx, textLine, headerIndent, first, last, header); d != nil {
			diags = append(diags, *d)
		}
	} else {
		// Flex mode: collect consecutive text lines but be smart about lists
		var lines []proseLine
		for i := startIndex; i < len(ctx.Lines); i++ {
			line := ctx.Lines[i]
			trimmed := strings.TrimSpace(line)

			// Stop at empty lines
			if trimmed == "" {
				break
			}

			// Un comentario de bloque interrumpe un párrafo, como en
			// CommonMark: es su propio elemento.
			if _, ok := ctx.commentAt(i); ok && i > startIndex {
				break
			}

			// Un thematic break de CommonMark ("***", "___", "* * *") se
			// descarta en vez de salir como texto literal (issue #242).
			// Dentro de un bloque no tiene dónde ir: el único separador
			// estructural del dialecto es "---", y no hay nodo de regla
			// horizontal en el AST — así que la alternativa a descartarlo
			// era seguir imprimiendo los asteriscos en la diapositiva, que
			// es lo único que nadie quiere.
			//
			// Si abre el párrafo se consume la línea y se devuelve un
			// elemento vacío: el loop del dialecto flex avanza sin emitir
			// nada y sin FLEX001 (la rama ConsumedLines > 0 con Element nil
			// existe justo para esto). Si aparece a media prosa se corta SIN
			// consumir, y la siguiente vuelta cae en el caso de arriba —
			// misma disciplina que el resto de los cortes de este loop.
			//
			// Va ANTES de isOtherElementType y no después: el predicado de
			// listas de ahí abajo mira el prefijo "* ", así que "* * *"
			// entraba por lista, cortaba con ConsumedLines 0 y terminaba en
			// el failsafe con un FLEX001 — la línea no desaparecía, pero se
			// reportaba como sintaxis no reconocida en vez de descartarse
			// como lo que es.
			if isThematicBreak(trimmed) {
				if i == startIndex {
					consumed++
				}
				break
			}

			// Un "###".."######" a media prosa corta el párrafo (issue
			// #194): desde ese issue son encabezados de subsección, y el
			// loop de flex.go los materializa — pero solo mira la línea
			// donde ARRANCA cada iteración, así que uno pegado al párrafo
			// anterior, sin línea en blanco de por medio, se lo tragaba
			// este escaneo hacia adelante y "Antes.\n### Título\nDespués."
			// salía como un solo texto con las almohadillas en medio.
			// Cortando acá sin consumir, la vuelta siguiente del loop
			// arranca justo en el "###" y lo convierte en encabezado.
			//
			// El `i > startIndex` es el punto entero de ponerlo acá y no en
			// isOtherElementType: si el "###" ABRE el escaneo, cortar
			// devolvería ConsumedLines 0 y la línea desaparecería en el
			// failsafe — la zona muerta que #174 arregló, y que sus tests
			// fijan. En el pipeline real ese caso no llega (el loop de flex
			// intercepta la línea antes del registry), pero TextParser tiene
			// su propio contrato y no debe depender de quién lo llame.
			//
			// Limitado a flex porque en strict el cuerpo de un TEXT lo arma
			// el parser de strict, y ahí "### Foo" es texto literal: es lo
			// que `slidelang fmt` emite al transpilar un encabezado (issue
			// #259), así que cortarlo rompería ese round-trip.
			//
			// En un documento (ctx.DocumentHeadings) corta además en `#` y
			// `##`: ahí abren sección y subsección (ver DocumentFlexParser).
			if i > startIndex && ctx.Mode == "flex" && (flexSubsectionHeadingPrefix(trimmed) || (ctx.ContentMarkdown || ctx.DocumentHeadings) && contentHeadingPrefix(trimmed)) {
				break
			}

			// En el cuerpo de una sección de un documento, una línea de sólo
			// "=" o sólo "-" debajo de un párrafo lo hace título, como en
			// CommonMark. Suelta, la de tres guiones o más es una regla: se
			// descarta, como "---" y "***".
			if ctx.sectionBody() && IndentColumns(line) < 4 {
				if level := setextLevel(trimmed); level > 0 && i > startIndex && !ctx.RuleLines[i] && !footnote.Opens(lines[0].text) {
					return &ParseResult{
						Element:       ast.NewTextElement(pos, headingText(lines)),
						ConsumedLines: consumed + 1,
						HeadingLevel:  level,
					}
				} else if level == 2 && i == startIndex && len(trimmed) >= 3 {
					return &ParseResult{ConsumedLines: 1}
				}
			}

			// En un documento, `---` es el separador que DocumentFlexParser
			// ignora; pegado a un párrafo se colaba como texto ("línea ---").
			if i > startIndex && ctx.Mode == "flex" && ctx.DocumentHeadings && trimmed == "---" {
				break
			}

			if ctx.ContentMarkdown && i > startIndex && (strings.HasPrefix(trimmed, "SLIDE ") || strings.HasPrefix(trimmed, "SECTION ") || strings.HasPrefix(trimmed, "<!-- node-id:")) {
				break
			}

			// Stop if another element type is detected.
			//
			// issue #174 — historial de este bloque: la primera versión de
			// este fix intentó agregar un guard `i > startIndex` acá, para
			// que isOtherElementType dejara de evaluarse contra la PRIMERA
			// línea (la que TextParser.CanParse ya aceptó porque ningún
			// parser anterior del registry la reclamó). La intención era
			// correcta para el caso de #174 (pipes/### que nadie reclama),
			// pero el guard era demasiado ancho: TestFormatDocument_RoundTrip_Corpus
			// (formatter, examples/dimensions_test.doclang) reveló una
			// regresión real — un "<<end>>" huérfano que sobrevive al
			// round-trip de ChartElement/MapElement (formatChart/formatMap
			// cierran con "<<end>>" genérico) deja de ser descartado en
			// silencio por el chequeo `<<...>>` de isOtherElementType y
			// pasa a renderizarse como su propio TextElement con contenido
			// literal "<<end>>". Ese descarte silencioso, aunque accidental,
			// es comportamiento del que este mismo corpus depende hoy.
			//
			// La corrección real, más angosta, vive en isOtherElementType:
			// cada predicado se sincronizó con lo que el dispatcher de
			// verdad reclama (ver los comentarios de "|" y "##" ahí abajo),
			// en vez de ensanchar CUÁNDO se llama al predicado completo.
			if p.isOtherElementType(trimmed, ctx.Mode) {
				break
			}
			// En un documento, la definición de una nota es su propio
			// párrafo, también pegada al de arriba o a otra definición.
			if i > startIndex && ctx.opensFootnote(line) {
				break
			}
			if i > startIndex && ctx.endsFootnote != nil && ctx.endsFootnote(line) {
				break
			}
			// Una cerca de tildes corta el párrafo si cierra, como una de
			// backticks (isOtherElementType) y como en CommonMark; si no
			// cierra es texto del párrafo, como antes.
			if i > startIndex && ctx.Mode == "flex" && strings.HasPrefix(trimmed, "~~~") {
				if f, ok := fence.Open(trimmed); ok && ctx.fenceIndex().Close(ctx.Lines, i, f) >= 0 {
					break
				}
			}

			// In flex mode, stop if we detect a numbered list that should be separate
			if i > startIndex && p.isStartOfNumberedList(trimmed) {
				break
			}

			// Process line as normal text content
			next := ctx.proseLine(line)
			if i == startIndex && ctx.FootnoteDefinitions && footnote.Opens(trimmed) && strings.HasSuffix(trimmed, "]:") {
				next.brk = noBreak // el texto de la nota empieza abajo
			}
			if i > startIndex && setextLevel(trimmed) > 0 {
				// No subraya (una nota, una columna), y en strict no se puede
				// escribir debajo de un salto.
				lines[len(lines)-1].brk = noBreak
			}
			lines = append(lines, next)
			consumed++
		}
		content.WriteString(joinLines(lines, " "))
		if ctx.FootnoteDefinitions && !ctx.footnoteBody && footnote.Opens(content.String()) {
			consumed += p.footnoteParagraphs(ctx, startIndex+consumed, &content)
			if d, ok := ctx.blockUnderFootnote(startIndex + consumed); ok {
				diags = append(diags, d)
			}
		}
	}

	// Don't create empty text elements
	text := strings.TrimSpace(content.String())
	if text == "" {
		return &ParseResult{
			Element:       nil,
			ConsumedLines: consumed,
			Error:         nil,
			Diagnostics:   diags,
		}
	}

	result := &ParseResult{
		Element:       ast.NewTextElement(pos, text),
		ConsumedLines: consumed,
		Error:         nil,
		Diagnostics:   diags,
	}
	if notes != nil && len(notes.texts) > 0 {
		// El primero queda en la línea del TEXT, como siempre.
		result.Element = ast.NewTextElement(pos, notes.texts[0].content())
		for _, t := range notes.texts[1:] {
			result.Rest = append(result.Rest, ast.NewTextElement(ctx.Position(t.line), t.content()))
		}
	}
	return result
}

// sectionBody dice si las líneas son el cuerpo de una sección de un documento
// flex, y no el de una columna o de un bloque.
func (ctx *ParseContext) sectionBody() bool {
	return ctx.Mode == "flex" && ctx.DocumentHeadings && ctx.FootnoteDefinitions && !ctx.footnoteBody
}

// RuleSeparator es el "---" que el normalizador escribe en un documento por una
// raya ("***", "___", "- - -"). Lo que lleva detrás dice que el autor no escribió
// guiones: el parser de documentos lo quita antes de leer el cuerpo y guarda la
// línea en ParseContext.RuleLines.
const RuleSeparator = "---\f"

// setextLevel es el nivel del título que subraya una línea recortada: 1 si es
// de sólo "=", 2 si es de sólo "-", 0 si no subraya.
func setextLevel(trimmed string) int {
	switch {
	case trimmed == "":
		return 0
	case strings.Trim(trimmed, "=") == "":
		return 1
	case strings.Trim(trimmed, "-") == "":
		return 2
	}
	return 0
}

// headingText une las líneas de un título subrayado. Un título es una sola
// línea: un salto forzado es un espacio.
func headingText(lines []proseLine) string {
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = l.text
		if l.brk == breakByBackslash && i < len(lines)-1 {
			parts[i] = strings.TrimSpace(strings.TrimSuffix(l.text, `\`))
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

// opensFootnote dice si line, en un documento, abre la definición de una
// nota: `[^x]:` con menos de cuatro columnas de sangría.
func (ctx *ParseContext) opensFootnote(line string) bool {
	return ctx.FootnoteDefinitions && footnote.Opens(strings.TrimSpace(line)) && IndentColumns(line) < footnote.Indent
}

// notesInList junta las definiciones de notas pegadas a los items de una
// lista flex, y en un documento los comentarios. No son texto de un item ni
// parten la lista: salen como párrafos después de ella, y la lista sigue con
// sus niveles y sus números.
type notesInList struct {
	elements []ast.Element
	diags    []diagnostics.Diagnostic
	// anyIndent lo fijan las listas sin líneas de continuación: la nota puede
	// ir con cualquier sangría, porque nunca es texto de un item. En una
	// sublista lo natural son cuatro columnas o más.
	anyIndent bool
	// tail son las líneas tomadas después del último item de la lista.
	tail int
}

// take lee las notas que empiezan en la línea i, sin líneas en blanco entre
// ellas, y devuelve cuántas líneas tomó: 0 si ahí no se define ninguna.
// isItem dice qué línea pegada a una nota es otra vez de la lista; un número
// cualquiera la sigue, aunque un párrafo sólo lo corte el 1.
func (n *notesInList) take(ctx *ParseContext, i int, isItem func(line string) bool) int {
	if ctx.Mode == "strict" {
		return 0
	}
	// opens dice si una línea abre una nota después de otra con sangría indent.
	opens := func(line string, indent int) bool {
		return ctx.opensFootnote(line) ||
			n.anyIndent && ctx.FootnoteDefinitions && IndentColumns(line) <= indent && footnote.Opens(strings.TrimSpace(line))
	}
	taken := 0
	for i+taken < len(ctx.Lines) {
		indent := IndentColumns(ctx.Lines[i+taken])
		if !opens(ctx.Lines[i+taken], indent) {
			break
		}
		n.follows(ctx, i+taken)
		inner := *ctx
		inner.endsFootnote = func(line string) bool { return isItem(line) || opens(line, indent) }
		result := (&TextParser{}).Parse(&inner, i+taken)
		n.elements = append(n.elements, result.Element)
		n.diags = append(n.diags, result.Diagnostics...)
		taken += result.ConsumedLines
	}
	n.tail += taken
	return taken
}

// comment toma el comentario de bloque que empieza en la línea i, y devuelve
// cuántas líneas tomó: 0 si ahí no hay ninguno.
func (n *notesInList) comment(ctx *ParseContext, i int) int {
	comment, taken := ctx.Comment(i)
	if comment != nil {
		n.elements = append(n.elements, comment)
	}
	n.tail += taken
	return taken
}

// commentInList dice si el comentario que empieza en la línea i, después de una
// en blanco, es de la lista: está en la columna content del último item o más
// adentro, o tiene un item pegado abajo. Con una línea en blanco a cada lado y
// sin sangría separa dos listas, que es como se escriben en Markdown.
func (ctx *ParseContext) commentInList(i, content int) bool {
	end, ok := ctx.commentAt(i)
	return ok && (IndentColumns(ctx.Lines[i]) >= content ||
		end+1 < len(ctx.Lines) && (&PointsParser{}).isListItem(strings.TrimSpace(ctx.Lines[end+1])))
}

// item anota que la lista sigue en la línea i.
func (n *notesInList) item(ctx *ParseContext, i int) {
	n.tail = 0
	n.follows(ctx, i)
}

// follows quita el aviso de un bloque sangrado bajo una nota (ver
// blockUnderFootnote) si está en la línea i: resultó ser de la lista. Sólo
// ella lo sabe, y hasta que toma la línea.
func (n *notesInList) follows(ctx *ParseContext, i int) {
	if last := len(n.diags) - 1; last >= 0 && n.diags[last].RuleID == blockUnderFootnoteRule && n.diags[last].Position == ctx.Position(i) {
		n.diags = n.diags[:last]
	}
}

// footnoteParagraphs lee los párrafos que siguen al primero de una nota en
// flex: tras una línea en blanco, los que empiezan con cuatro columnas de
// sangría o más. Los agrega a content separados por footnote.ParagraphBreak
// y devuelve las líneas que tomó, con las que están en blanco antes de cada
// uno. Una lista, una tabla, código o cualquier otro bloque con esa sangría
// no es parte de la nota: se queda en el cuerpo, como siempre.
func (p *TextParser) footnoteParagraphs(ctx *ParseContext, from int, content *strings.Builder) int {
	body := *ctx
	body.footnoteBody = true
	consumed := 0
	for i := from; ; i = from + consumed {
		start := i
		for i < len(ctx.Lines) && strings.TrimSpace(ctx.Lines[i]) == "" {
			i++
		}
		if i == start || i >= len(ctx.Lines) || IndentColumns(ctx.Lines[i]) < footnote.Indent || !opensFootnoteParagraph(strings.TrimSpace(ctx.Lines[i])) {
			return consumed
		}
		result := p.Parse(&body, i)
		text, ok := result.Element.(*ast.TextElement)
		if !ok || result.ConsumedLines < 1 {
			return consumed
		}
		if _, _, ok := footnote.Definition(content.String()); ok {
			content.WriteString(footnote.ParagraphBreak)
		} else {
			// `[^x]:` sola: el texto de la nota empieza aquí.
			content.WriteString(" ")
		}
		content.WriteString(text.Content)
		consumed = i - from + result.ConsumedLines
	}
}

const blockUnderFootnoteRule = "FOOTNOTE007"

// blockUnderFootnote avisa si lo que sigue a una nota, desde la línea from, es
// un bloque con la sangría de sus párrafos. Si la nota va pegada a una lista,
// ese bloque puede ser un item que la sigue: notesInList.follows quita el aviso.
func (ctx *ParseContext) blockUnderFootnote(from int) (diagnostics.Diagnostic, bool) {
	for from < len(ctx.Lines) {
		if end, ok := ctx.commentAt(from); ok {
			from = end
		} else if strings.TrimSpace(ctx.Lines[from]) != "" {
			break
		}
		from++
	}
	if from >= len(ctx.Lines) || IndentColumns(ctx.Lines[from]) < footnote.Indent {
		return diagnostics.Diagnostic{}, false
	}
	return diagnostics.NewWarning("this block is indented under a footnote, but a footnote holds only paragraphs: the block stays in the body",
		ctx.Position(from), "parser").WithRuleID(blockUnderFootnoteRule), true
}

// opensFootnoteParagraph dice si una línea ya recortada es texto corrido y
// no el comienzo de una lista o de otro bloque.
func opensFootnoteParagraph(trimmed string) bool {
	return !StartsOtherBlock(trimmed) && !(&PointsParser{}).isListItem(trimmed) && !(&ChecklistParser{}).CanParse(trimmed, "flex")
}

// strictNotes separa el cuerpo de un TEXT strict de documento en los textos
// que trae, casi siempre uno: una línea que empieza con `[^x]:` abre una nota; después de una
// línea en blanco, cuatro columnas más de sangría que el cuerpo siguen la
// nota en otro párrafo, y menos la cierran y abren un texto aparte. Un
// comentario de bloque también es un texto aparte. Sus métodos no hacen nada
// sobre nil.
type strictNotes struct {
	texts      []strictText
	afterBlank bool
}

type strictText struct {
	line    int
	note    bool
	comment bool
	// done son los párrafos anteriores de una nota, y lines las líneas del
	// último.
	done  string
	lines []proseLine
}

func (n *strictNotes) blank() {
	if n != nil {
		n.afterBlank = true
	}
}

func (n *strictNotes) add(line int, text proseLine, opens bool, indent int) {
	if n == nil {
		return
	}
	afterBlank := n.afterBlank
	n.afterBlank = false
	last := len(n.texts) - 1
	if last < 0 || opens || n.texts[last].comment || n.texts[last].note && afterBlank && indent < footnote.Indent {
		n.texts = append(n.texts, strictText{line: line, note: opens, lines: []proseLine{text}})
		return
	}
	t := &n.texts[last]
	above := &t.lines[len(t.lines)-1]
	if afterBlank || t.note && len(t.lines) == 1 && t.done == "" && !hasDefinition(above.text) || interruptsParagraph(text.text) {
		above.brk = noBreak
	}
	// Tras un `[^x]:` solo no hay párrafo que separar.
	if t.note && afterBlank && (t.done != "" || len(t.lines) > 1 || hasDefinition(above.text)) {
		t.done, t.lines = t.content()+footnote.ParagraphBreak, nil
	}
	t.lines = append(t.lines, text)
}

func hasDefinition(text string) bool {
	_, _, ok := footnote.Definition(text)
	return ok
}

func (n *strictNotes) comment(line int, text string) {
	n.afterBlank = false
	n.texts = append(n.texts, strictText{line: line, comment: true, lines: []proseLine{{text: text}}})
}

func (t *strictText) content() string { return t.done + joinLines(t.lines, " ") }

// isOtherElementType checks if a line indicates another element type
func (p *TextParser) isOtherElementType(line string, mode string) bool {
	// Check for various element indicators

	// Special element tags (<<chart>>, <<map>>, <<mermaid>>, etc.)
	if strings.HasPrefix(line, "<<") && strings.Contains(line, ">>") {
		return true
	}

	// Subsection headers — SOLO "## " (issue #174). Antes esto era
	// HasPrefix(line, "##") sin exigir el espacio, así que además de "## "
	// también capturaba "### "/"#### " y hasta "##SinEspacio". El único
	// consumidor real de un heading "##" es el loop externo de flex.go
	// (parseSection/parseSlide), que exige EXACTAMENTE "# "/"## " —con
	// espacio— para tratar una línea como límite de bloque/subtítulo;
	// nunca reconoce "### " ni más hashes como nada especial. Ese
	// desacople es lo que causaba la "zona muerta": un "### Foo" que
	// llegaba como primera línea de un párrafo (nadie más lo reclama)
	// hacía que este chequeo lo tratara como "otro elemento", Parse
	// retornaba ConsumedLines:0 sin error, y el failsafe de flex.go
	// avanzaba una línea sin emitir nada — la línea desaparecía en
	// silencio. Angostar el predicado a "## " exacto dos cosas: sigue
	// deteniendo el párrafo antes de un "## " genuino que aparezca más
	// adelante en el mismo bloque (necesario — el loop externo de flex.go
	// solo revisa `p.currentLine`, no las líneas que TextParser ya
	// escaneó hacia adelante dentro de un mismo Parse()), y dejar que
	// "###"+ (que nadie reclama en ningún nivel) se trate como texto
	// normal en vez de desaparecer.
	if strings.HasPrefix(line, "## ") {
		return true
	}

	// Special blocks
	if strings.HasPrefix(line, ":::") {
		return true
	}

	// Directives
	if strings.HasPrefix(line, "@") {
		return true
	}

	// Lists
	if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "+ ") {
		return true
	}

	// Code blocks (markdown style)
	if strings.HasPrefix(line, "```") {
		return true
	}

	// Images (markdown style): solo una línea que es una imagen de bloque
	// (ver ImageParser.CanParse); dos imágenes o una imagen con texto
	// siguen el párrafo.
	if IsMarkdownImageLine(line) {
		return true
	}

	// Tables (markdown style). Issue #174: este predicado exigía CONTAINS en
	// vez de HasPrefix, así que prosa con 2+ "|" que no abre con "|" (p. ej.
	// "**A:** 1 | **B:** 2 | **C:** 3") se clasificaba como "otro elemento"
	// aunque TableParser.CanParse (table.go) — el único parser que en
	// verdad reclama tablas markdown — exige un "|" INICIAL, igual que
	// IsNewElement (common.go). Ahora espeja esa regla exactamente.
	if strings.HasPrefix(line, "|") && strings.Count(line, "|") >= 2 {
		return true
	}

	// Strict mode keywords
	if mode == "strict" {
		keywords := []string{"TEXT", "POINTS", "CODE", "IMAGE", "TABLE", "MERMAID", "CHART", "MAP"}
		for _, keyword := range keywords {
			if strings.HasPrefix(line, keyword+" ") || line == keyword {
				return true
			}
		}
	}

	return false
}

// isStartOfNumberedList dice si una línea, a media prosa, abre una lista
// numerada. Como en CommonMark, solo una lista que empieza en 1 interrumpe un
// párrafo: "fundada en\n1998. Creció" es una sola oración partida por el
// ancho de línea, no un párrafo seguido de una lista que empieza en 1998.
func (p *TextParser) isStartOfNumberedList(line string) bool {
	digits, _, ok := orderedNumber(line)
	return ok && strings.TrimLeft(digits, "0") == "1"
}

// isThematicBreak reporta si line (ya trimmed) es un thematic break de
// CommonMark escrito con asteriscos o guiones bajos: tres o más del MISMO
// carácter, con espacios o tabs opcionales entre ellos y nada más en la
// línea. Acepta "***", "___", "* * *" y "_____"; rechaza "**", "*-*" y
// cualquier línea con texto.
//
// La forma con guiones ("---") queda deliberadamente afuera: en los dos
// dialectos flex esa línea ya es el separador de bloque, y el loop de nivel
// superior la resuelve antes de que ningún elemento la vea. La forma con
// viñetas ("- - -") también: PointsParser la reclama antes como lista, y
// arrebatársela sería un cambio de otro alcance.
func isThematicBreak(line string) bool {
	if len(line) < 3 {
		return false
	}

	var marker rune
	count := 0
	for _, r := range line {
		switch r {
		case ' ', '\t':
			continue
		case '*', '_':
			if marker == 0 {
				marker = r
			} else if r != marker {
				return false
			}
			count++
		default:
			return false
		}
	}

	return count >= 3
}

// flexSubsectionHeadingPrefix reporta si line abre un encabezado de
// subsección Markdown de nivel 3 a 6. Es el mismo criterio que
// parser.flexSubsectionLevel —tres a seis almohadillas, espacio o tab, y
// texto— pero vive acá porque core/internal/elements no puede importar
// core/parser (el registry es una dependencia DEL parser). Si uno cambia,
// el otro tiene que cambiar: un "###" que el loop intercepte pero que este
// predicado no corte vuelve a pegar el encabezado al párrafo anterior.
func flexSubsectionHeadingPrefix(line string) bool {
	level := 0
	for level < len(line) && line[level] == '#' {
		level++
	}
	if level < 3 || level > 6 || level >= len(line) {
		return false
	}
	if line[level] != ' ' && line[level] != '\t' {
		return false
	}
	return strings.TrimSpace(line[level:]) != ""
}

func contentHeadingPrefix(line string) bool {
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	return n >= 1 && n <= 6 && n < len(line) && (line[n] == ' ' || line[n] == '\t')
}

// emptyTextDiagnostic es el aviso de un TEXT strict cuyo cuerpo no es suyo:
// TEXT001 si no tomó ninguna línea, TEXT002 si la primera línea que tomó
// está a su misma sangría, o a menos, y abre un elemento
// (OpensElementAfterEmptyText).
// En ese caso el TEXT no tiene ninguna línea más sangrada que él: lo que
// lleva como párrafo es ese elemento y lo que le sigue a esa sangría. Los
// dos son excluyentes: un TEXT que absorbió algo no está vacío.
//
// El mensaje no nombra números de línea (la posición los trae, y un
// @include o un node-id los mueven): nombra el elemento por su palabra clave
// y su línea por el contenido.
//
// header es el texto de la propia línea TEXT, que ya es contenido: un TEXT
// con texto en su línea nunca está vacío (no hay TEXT001), y si además
// absorbe un elemento el TEXT002 lo dice así.
func emptyTextDiagnostic(ctx *ParseContext, textLine, headerIndent, first, last int, header string) *diagnostics.Diagnostic {
	if first == -1 && header != "" {
		return nil
	}
	if first == -1 {
		d := diagnostics.NewWarning(
			"TEXT has no content: write the paragraph on the indented lines below it, or remove the TEXT",
			ctx.Position(textLine), "text-parser").WithRuleID(EmptyTextRuleID)
		return &d
	}
	opener := strings.TrimSpace(ctx.Lines[first])
	// La primera línea puede estar a la sangría de TEXT o a menos: main la
	// toma igual como cuerpo (el cuerpo arranca en la primera línea con
	// sangría), así que el TEXT tampoco tiene ahí ninguna línea propia.
	if CalculateIndentLevel(ctx.Lines[first]) > headerIndent || !OpensElementAfterEmptyText(ctx, opener) {
		return nil
	}
	msg := fmt.Sprintf(
		"TEXT has no body of its own: %s on the line %q, and what follows it at that indentation, were read as the paragraph of this TEXT. Indent the paragraph under TEXT, or delete the empty TEXT.",
		absorbedElementLabel(opener), shortLine(opener))
	if header != "" {
		msg = fmt.Sprintf(
			"TEXT has no indented body: %s on the line %q, and what follows it at that indentation, were read as the rest of the paragraph of this TEXT, after %q: the text on the TEXT line does not end the TEXT. Write the paragraph on indented lines under TEXT.",
			absorbedElementLabel(opener), shortLine(opener), shortLine(header))
	}
	d := diagnostics.NewWarning(msg,
		ctx.Position(textLine), "text-parser").WithRuleID(AbsorbedElementRuleID).WithEndPosition(ctx.Position(last))
	return &d
}

// absorbedElementLabel nombra el elemento que abre trimmed, para el mensaje
// de TEXT002: por su palabra clave, o por su marca si es sintaxis simbólica.
func absorbedElementLabel(trimmed string) string {
	switch trimmed[0] {
	case ':':
		return "the ::: block"
	case '|':
		return "the table row"
	case '@':
		name, _, _ := (&DirectiveParser{}).parseDirectiveNameAndParams(strings.TrimSpace(trimmed[1:]))
		return "the @" + name + " directive"
	case '<':
		tag := strings.TrimPrefix(trimmed, "<<")
		if i := strings.IndexAny(tag, " :>"); i >= 0 {
			tag = tag[:i]
		}
		return "the <<" + tag + ">> element"
	}
	// La palabra clave termina en el primer espacio o ":" (`TEXT: hola`,
	// `QUOTE:una cita`).
	kw := strings.Fields(trimmed)[0]
	if i := strings.Index(kw, ":"); i > 0 {
		kw = kw[:i]
	}
	return "the " + strings.TrimSuffix(kw, CodeVerbatimMarker) + " element"
}

// ShortLine es shortLine para los mensajes de otros paquetes.
func ShortLine(line string) string { return shortLine(line) }

// shortLine recorta una línea larga para citarla en un mensaje.
func shortLine(line string) string {
	const limit = 60
	if r := []rune(line); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return line
}

// OpensElementAfterEmptyText dice si trimmed, la primera línea con texto
// del cuerpo de un TEXT strict y a su misma sangría, abre un elemento escrito
// en la forma que ese elemento acepta. Solo decide el aviso TEXT002: la línea
// sigue siendo el párrafo del TEXT, como siempre.
//
// Una palabra clave cuenta solo en la forma que su elemento acepta. POINTS,
// CHECKLIST y TABLE van solos en su línea (o con un ":" pelado), porque esos
// parsers no leen lo que sigue a la palabra clave; TEXT y QUOTE pueden
// llevar texto en su línea, que es la primera línea de su contenido ("TEXT
// hola", "QUOTE de Ana"); IMAGE puede llevar la fuente y el texto
// alternativo ("IMAGE foto.png", `IMAGE "logo.png" "alt"`); CODE puede
// llevar "{verbatim}" y después lenguaje y archivo; SECTION lleva su título
// entre comillas y solo cuenta donde es encabezado (en un SLIDE). Una
// palabra que solo empieza con una palabra clave ("TEXTO", "POINTSX",
// "QUOTEado") es prosa, igual que "POINTS uno", "IMAGE of the year" o
// "MERMAID": ahí no hay un elemento bien escrito que nombrar.
//
// De la sintaxis simbólica cuentan un bloque ":::tipo", una etiqueta "<<…>>"
// que un parser strict reconoce, una directiva conocida ("@notes",
// "@include", "@center"…) y una fila de tabla "| … |". Un ":::" solo es un
// cierre, "::: grid" es la sintaxis flex que strict rechaza, y "<<foo>>",
// "@usuario dijo" o "| hola" son prosa.
func OpensElementAfterEmptyText(ctx *ParseContext, trimmed string) bool {
	if trimmed == "" {
		return false
	}
	switch trimmed[0] {
	case ':':
		// "::: grid" y "::: column" son la sintaxis flex, que strict rechaza.
		return strings.HasPrefix(trimmed, ":::") && strings.TrimSpace(trimmed[3:]) != "" &&
			!isFlexGridOpen(trimmed) && !isFlexColumnOpen(trimmed)
	case '|':
		return len(trimmed) > 1 && strings.HasSuffix(trimmed, "|")
	case '@':
		name, _, _ := (&DirectiveParser{}).parseDirectiveNameAndParams(strings.TrimSpace(trimmed[1:]))
		return name == "include" || knownDirective(name)
	case '<':
		for _, tag := range []ElementParser{
			&MermaidParser{}, &PlantUMLParser{}, &ChartParser{}, &MediaParser{}, &MapParser{},
			&QuizParser{}, &PollParser{}, &MetricParser{}, &GridParser{}, &MathParser{},
		} {
			if tag.CanParse(trimmed, "strict") {
				return true
			}
		}
		return false
	}
	// Un ":" pelado tras la palabra clave (`POINTS:`, `TABLE:`) se lee igual
	// que la palabra sola (ver keywordLineRest).
	switch strings.TrimSuffix(trimmed, ":") {
	case "TEXT", "POINTS", "CHECKLIST", "QUOTE", "TABLE", "IMAGE", "CODE":
		return true
	}
	// TEXT y QUOTE leen el texto de su línea (`TEXT hola`, `QUOTE: una
	// cita`), con la regla de keywordLineText; pegado a la palabra clave
	// (`TEXTO`) es prosa.
	for _, kw := range []string{"TEXT", "QUOTE"} {
		if text, _ := keywordLineText(trimmed, kw); text != "" {
			return true
		}
	}
	if strings.HasPrefix(trimmed, "IMAGE") {
		// La fuente, con forma de ruta o URL, y a lo sumo el texto
		// alternativo, leídos como los lee ImageParser: `IMAGE foto.png`,
		// `IMAGE "logo.png" "alt"`, no `IMAGE of the year`.
		parts := (&ImageParser{}).parseImageArguments(trimmed)
		return (parts[0] == "IMAGE" || parts[0] == "IMAGE:") && len(parts) >= 2 && len(parts) <= 3 &&
			strings.ContainsAny(parts[1], "./")
	}
	if strings.HasPrefix(trimmed, "CODE") {
		// Lenguaje y, a lo sumo, archivo, como los lee CodeParser: CODE
		// rechaza un tercer token, salvo uno que empieza con `{` o `[`.
		line := trimmed
		if rest, ok := strings.CutPrefix(line, "CODE"+CodeVerbatimMarker); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
			line = "CODE" + rest
		}
		parts := strings.Fields(line)
		if parts[0] != "CODE" && parts[0] != "CODE:" {
			return false
		}
		return len(parts) <= 3 || parts[0] == "CODE" && (strings.HasPrefix(parts[2], "{") || strings.HasPrefix(parts[2], "["))
	}
	return ctx.SlideHeadings && strings.HasPrefix(trimmed, `SECTION "`)
}

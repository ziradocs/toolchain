// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

// MathParser maneja el parsing de ecuaciones/fórmulas LaTeX en bloque (issue
// #239-B, decisión B del plan OSS). Sintaxis: strict `<<math>> ... <<end>>`
// (espeja mermaid.go), flex `$$ ... $$` (una sola línea o multi-línea) y,
// también en flex, el fence de Markdown ```math ... ``` o ~~~math (el que
// usan GitHub y GitLab), igual que ```mermaid y ```chart.
// Alcance deliberado: solo bloque/display — math INLINE ($...$ a mitad de
// una línea de prosa) queda fuera, toca el pipeline inline
// (renderer/sanitizer.go) y es más invasivo; ver issue de seguimiento.
type MathParser struct{}

// CanParse determina si puede parsear una línea como Math.
func (p *MathParser) CanParse(line string, mode string) bool {
	trimmed := strings.TrimSpace(line)

	switch mode {
	case "strict":
		return trimmed == "<<math>>"
	case "flex":
		if trimmed == "<<math>>" {
			return true
		}
		if mathFenceOpening(trimmed) != "" {
			return true
		}
		// $$ debe ser el inicio de la línea (no "el valor es $$x$$ acá") —
		// eso es lo que mantiene esto en block/display, no inline.
		return strings.HasPrefix(trimmed, "$$")
	}

	return false
}

// Parse parsea un elemento Math.
func (p *MathParser) Parse(ctx *ParseContext, startIndex int) *ParseResult {
	if startIndex >= len(ctx.Lines) {
		return &ParseResult{Error: nil}
	}

	pos := ctx.Position(startIndex)
	openingLine := strings.TrimSpace(ctx.Lines[startIndex])

	if fence := mathFenceOpening(openingLine); fence != "" && ctx.Mode == "flex" {
		return p.parseFenceForm(ctx, startIndex, fence)
	}

	isDollarFormat := strings.HasPrefix(openingLine, "$$") && !strings.HasPrefix(openingLine, "<<math>>")

	var content strings.Builder
	var caption, label string
	var diags []diagnostics.Diagnostic
	consumedLines := 1
	// closed: el $$ de flex no se mide; se toma por cerrado, que deja el
	// bloque como siempre (ver DelimitedBody).
	closed := true

	if ctx.MathSource {
		return p.parseLiteral(ctx, startIndex, isDollarFormat)
	}
	trailing, trailingLine := "", startIndex
	if isDollarFormat {
		consumedLines, trailingLine, trailing, closed = p.parseDollarForm(ctx, startIndex, openingLine, &content)
		if !closed {
			diags = append(diags, unclosedFlexMathDiagnostic(ctx, startIndex, consumedLines, `"$$"`, `"$$"`))
		}
	} else {
		consumedLines, diags, closed = p.parseAngleForm(ctx, startIndex, &content, &caption, &label)
		if !closed && ctx.Mode == "flex" {
			diags = append(diags, unclosedFlexMathDiagnostic(ctx, startIndex, consumedLines, `"<<math>>"`, `"<<end>>"`))
		}
	}

	math := ast.NewMathElement(pos, content.String())
	math.Caption = caption
	math.Label = label

	result := &ParseResult{
		Element:       math,
		ConsumedLines: consumedLines,
		Error:         nil,
		Diagnostics:   diags,
		// El $$ no se toma por cerrado aunque no cierre: ya no cruza el límite
		// de la lámina o sección (ver flexMathBoundary), y Unclosed solo lo lee
		// strict, donde no hay $$.
		Unclosed: !closed && !isDollarFormat,
	}
	if trailing != "" {
		attachTrailingText(ctx, startIndex, trailingLine, trailing, result)
	}
	return result
}

// FlexMathBoundary dice si la línea (recortada) termina una fórmula $$ o
// <<math>> de flex que no llega a su cierre: un "# " o un "## ", que en una
// presentación abren la lámina siguiente y en un documento la sección o la
// subsección. Un LaTeX no tiene líneas así. Una fórmula que llega a su cierre
// las conserva, como un cuerpo strict que cierra (ver DelimitedBody): no se
// sabe si el cierre es suyo o de una fórmula de más abajo sin adivinar.
func FlexMathBoundary(trimmed string) bool {
	return strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "## ")
}

// unclosedFlexEnd da cuántas líneas toma una fórmula de flex que abre en start
// y no llega a su cierre: hasta antes del primer límite (FlexMathBoundary)
// que encontró, o hasta stop (un "---" o el final de las líneas), sin las
// líneas en blanco del final, que no son de la fórmula.
func unclosedFlexEnd(lines []string, start, boundary, stop int) int {
	end := stop
	if boundary >= 0 {
		end = boundary
	}
	for end-1 > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return end - start
}

// unclosedFlexMathDiagnostic es el MATH002 de una fórmula de flex que abre en
// start, toma consumed líneas y no llega a su cierre: un aviso en la línea que
// la abre, como el SPECIAL002 de un bloque ":::" sin cerrar.
func unclosedFlexMathDiagnostic(ctx *ParseContext, start, consumed int, opener, closer string) diagnostics.Diagnostic {
	where := "the end of what contains it (the slide, section, column or document)"
	next := start + consumed
	for next < len(ctx.Lines) && strings.TrimSpace(ctx.Lines[next]) == "" {
		next++
	}
	if next < len(ctx.Lines) {
		switch line := strings.TrimSpace(ctx.Lines[next]); {
		case line == "---":
			where = "the next ---"
		case strings.HasPrefix(line, "$$"):
			where = "the next formula (" + ShortLine(line) + ")"
		default:
			where = "the next heading (" + ShortLine(line) + ")"
		}
	}
	// En la columna del "$$" o del "<<math>>", que puede ir sangrado.
	pos := ctx.Position(start)
	raw := ctx.Lines[start]
	pos.Column = utf8.RuneCountInString(raw[:len(raw)-len(strings.TrimLeft(raw, " \t"))]) + 1
	return diagnostics.NewWarning(fmt.Sprintf(
		"%s is never closed with %s: the formula takes everything up to %s. Add a line with %s where the formula ends.",
		opener, closer, where, closer), pos, "math-parser").WithRuleID(UnclosedMathRuleID)
}

// UnclosedMathRuleID es el aviso de una fórmula $$ o <<math>> de flex sin su
// cierre.
const UnclosedMathRuleID = "MATH002"

// SplitDollarLine parte el resto de la línea que abre un bloque $$ (lo que
// sigue al "$$" de apertura): si tiene otro "$$", la fórmula es esa línea y
// cierra en su último "$$", y trailing es lo que sigue a ese "$$", recortado.
// Un resto que es solo "$$" no cierra, como siempre. Hasta v2.63.0 la línea
// tenía que terminar en "$$", y "$$E = mc^2$$." abría una fórmula sin cerrar
// que se tragaba lo de abajo. literal dice si se lee con math-source-v1, donde
// la regla sigue siendo la de antes.
func SplitDollarLine(rest string, literal bool) (content, trailing string, oneLine bool) {
	if literal {
		// Con math-source-v1 la línea se lee como se escribió: cierra si
		// termina en "$$", como una línea de cierre ("x $$  " no cierra), y lo
		// que no cierra es un error (literal math requires a closing
		// delimiter) que no pasa del límite de la lámina o sección.
		if strings.HasSuffix(rest, "$$") && len(rest) >= 2 {
			return strings.TrimSuffix(rest, "$$"), "", true
		}
		return "", "", false
	}
	if rest == "$$" {
		return "", "", false
	}
	idx := strings.LastIndex(rest, "$$")
	if idx < 0 {
		return "", "", false
	}
	return rest[:idx], strings.TrimSpace(rest[idx+2:]), true
}

// attachTrailingText lee el texto que sigue al "$$" que cierra una fórmula
// (en la línea at, la de una línea o la de cierre de un bloque que abre en
// start) como si empezara esa línea: casi siempre un párrafo, como en Markdown
// y en MathJax ("$$E = mc^2$$.", "$$, donde …"), que sigue en las líneas de
// abajo hasta una línea vacía, una que abre con "$$" (otra fórmula: "$$a$$," y
// debajo "$$c$$."), un "---" o un "# " o "## " (la lámina o sección
// siguiente). Lo lee el registro, así que si abre otro elemento ("- a",
// "> q", "| a | b |") es ese elemento, y fmt lo escribe como tal. Un "---" o un
// "***" no queda, como en su propia línea de un documento; lo demás que el
// registro no toma (un "## B") queda como un texto de esa línea: no se pierde.
//
// Lo que sale de ahí empieza en la columna del texto, no en la 1: un
// <!-- node-id --> encima de la línea es de la fórmula, que empieza en ella.
func attachTrailingText(ctx *ParseContext, start, at int, trailing string, result *ParseResult) {
	if trailing == "---" || isThematicBreak(trailing) {
		return
	}
	// La línea se cambia en su lugar y se devuelve después: copiar las
	// líneas para cada fórmula así hacía cuadrático un documento con miles.
	lines, line := ctx.Lines, ctx.Lines[at]
	end := len(lines)
	for i := at + 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if t == "" || t == "---" || strings.HasPrefix(t, "$$") || FlexMathBoundary(t) {
			end = i
			break
		}
	}
	lines[at] = trailing
	ctx.Lines = lines[:end]
	var text *ParseResult
	if strings.HasPrefix(trailing, "$$") {
		// Otra fórmula pegada ("$$a$$ $$b"): texto del párrafo, como un "$$"
		// pegado a un párrafo, sin abrir un bloque que se trague lo de abajo.
		text = (&TextParser{}).Parse(ctx, at)
	} else {
		text = GetDefaultRegistry().Parse(ctx, at)
	}
	lines[at] = line
	ctx.Lines = lines
	var el ast.Element
	if text.Element == nil || text.ConsumedLines < 1 || text.Trailing != nil {
		el = ast.NewTextElement(ctx.Position(at), trailing)
	} else {
		el = text.Element
		result.Diagnostics = append(result.Diagnostics, text.Diagnostics...)
		if result.Error == nil {
			result.Error = text.Error
		}
		result.ConsumedLines = at - start + text.ConsumedLines
	}
	column := 1
	if k := strings.LastIndex(line, trailing); k >= 0 {
		column = utf8.RuneCountInString(line[:k]) + 1
	}
	row := ctx.Position(at).Line
	_ = ast.Walk(&ast.AST{ContentBlocks: []ast.ContentBlock{{Elements: []ast.Element{el}}}}, func(n ast.Node) error {
		if p, ok := n.(interface {
			SetPositions(diagnostics.Position, diagnostics.Position)
		}); ok && n.GetPosition().Line == row {
			pos := n.GetPosition()
			pos.Column = column
			p.SetPositions(pos, n.GetEndPosition())
		}
		return nil
	})
	result.Trailing = el
}

// delimitedBody: el cuerpo de un <<math>> termina en su <<end>> (ver
// DelimitedBody).
func (*MathParser) delimitedBody() {}

// newMathMetadata registra el caption: y el label: de un <<math>>: uno
// repetido pisa al anterior, y el anterior se avisa (MATH001).
func newMathMetadata(ctx *ParseContext) *repeatedKeys {
	return newRepeatedKeys(ctx, MathLineRuleID, "math-parser", "<<math>> block")
}

// mathFenceOpening devuelve el fence de apertura (tres o más ` o ~) si
// trimmed abre un bloque ```math o ~~~math, y "" si no. El info string tiene
// que ser exactamente "math": ```mathematica o ```math-notes siguen siendo
// bloques de código.
func mathFenceOpening(trimmed string) string {
	if trimmed == "" || (trimmed[0] != '`' && trimmed[0] != '~') {
		return ""
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == trimmed[0] {
		n++
	}
	if n < 3 || strings.TrimSpace(trimmed[n:]) != "math" {
		return ""
	}
	return trimmed[:n]
}

// closesMathFence dice si trimmed cierra el fence abierto con open: como en
// CommonMark, el mismo carácter, al menos tantas veces, y nada más.
func closesMathFence(trimmed, open string) bool {
	if len(trimmed) < len(open) {
		return false
	}
	return strings.Trim(trimmed, open[:1]) == ""
}

// parseFenceForm recoge un bloque ```math ... ``` (o ~~~math) en flex. Antes
// ese fence caía en CodeParser y la ecuación salía como código, con el LaTeX
// crudo, en HTML, PDF y DOCX. Como $$, no lleva caption ni label. Con
// math-source-v1 el cuerpo se conserva tal cual; sin él, cada línea se
// recorta como en parseDollarForm.
//
// Sin fence de cierre no es una ecuación: tragarse el resto del archivo como
// LaTeX sería peor que el comportamiento de antes, así que un ``` sin cerrar
// sigue a CodeParser y un ~~~ sin cerrar queda como texto, igual que antes de
// que el fence fuera math.
func (p *MathParser) parseFenceForm(ctx *ParseContext, startIndex int, fence string) *ParseResult {
	end := -1
	for i := startIndex + 1; i < len(ctx.Lines); i++ {
		if closesMathFence(strings.TrimSpace(ctx.Lines[i]), fence) {
			end = i
			break
		}
	}
	if end < 0 {
		if fence[0] == '`' {
			return (&CodeParser{}).Parse(ctx, startIndex)
		}
		return &ParseResult{}
	}
	var body []string
	for _, line := range ctx.Lines[startIndex+1 : end] {
		if ctx.MathSource {
			body = append(body, line)
		} else {
			body = append(body, strings.TrimSpace(line))
		}
	}
	if !ctx.MathSource {
		for len(body) > 0 && body[0] == "" {
			body = body[1:]
		}
		for len(body) > 0 && body[len(body)-1] == "" {
			body = body[:len(body)-1]
		}
	}
	return &ParseResult{
		Element:       ast.NewMathElement(ctx.Position(startIndex), strings.Join(body, "\n")),
		ConsumedLines: end - startIndex + 1,
	}
}

// parseDollarForm recoge el contenido de un bloque `$$ ... $$` (flex). Sin
// metadata (label/caption): eso es un concepto strict-only, mismo alcance
// que caption/label en TABLE/IMAGE (internal/elements/table.go, image.go).
// Soporta cierre en la misma línea ($$formula$$, también con texto después:
// ver SplitDollarLine) o en una línea posterior. Devuelve las líneas que toma,
// el texto que sigue a una fórmula de una línea y si llegó a su cierre. Sin
// cierre antes de un "---" o del final, termina antes del primer límite de
// lámina o sección (FlexMathBoundary).
func (p *MathParser) parseDollarForm(ctx *ParseContext, startIndex int, openingLine string, content *strings.Builder) (int, int, string, bool) {
	lines := ctx.Lines
	rest := strings.TrimSpace(strings.TrimPrefix(openingLine, "$$"))

	if inner, trailing, ok := SplitDollarLine(rest, false); ok {
		content.WriteString(strings.TrimSpace(inner))
		return 1, startIndex, trailing, true
	}

	// add escribe una línea como siempre: con un salto antes solo si ya hay
	// algo, así que las líneas en blanco del principio no quedan.
	add := func(line string) {
		if content.Len() > 0 {
			content.WriteString("\n")
		}
		content.WriteString(line)
	}
	if rest != "" {
		content.WriteString(rest)
	}
	ix := ctx.mathIndex()
	j, closes := ix.stop(mathFormDollar, startIndex+1)
	if closes {
		for _, line := range lines[startIndex+1 : j] {
			add(strings.TrimSpace(line))
		}
		t := strings.TrimSpace(lines[j])
		trailing := ""
		if strings.HasPrefix(t, "$$") && t != "$$" && t != "$$$$" {
			// "$$." o "$$, donde": el "$$" del principio cierra, y lo de
			// después es lo que sigue a la fórmula.
			trailing = strings.TrimSpace(t[2:])
		} else if inner := strings.TrimSpace(strings.TrimSuffix(t, "$$")); inner != "" {
			add(inner)
		}
		return j - startIndex + 1, j, trailing, true
	}
	boundary := -1
	if b := ix.firstBoundary(startIndex + 1); b < j {
		boundary = b
	}
	consumed := unclosedFlexEnd(lines, startIndex, boundary, j)
	for _, line := range lines[startIndex+1 : startIndex+consumed] {
		add(strings.TrimSpace(line))
	}
	return consumed, startIndex, "", false
}

// parseAngleForm recoge el contenido de un bloque `<<math>> ... <<end>>`,
// tolerando líneas `caption:` y `label:` opcionales dentro. NO usa detección de
// indentación (a diferencia de mermaid.go): mermaid.go asume contexto SLIDE
// indentado 2 espacios, válido en modo strict — pero `<<math>>` también se
// soporta en modo flex (doclang), donde el contenido va a columna 0, SIN
// indentación relativa a `<<math>>` (bug real encontrado vía smoke-test
// E2E: con detección de indentación, el bloque se cerraba en la primera
// línea de contenido no-indentada, dejando Content vacío). Termina por
// `<<end>>` (obligatorio para contenido correcto) o por `---` (límite de
// slide); sin ninguno de los dos, en modo STRICT se detiene en el siguiente
// límite de bloque strict ("SLIDE "/"SECTION " en columna 0, ver
// IsStrictBlockBoundary) o, a falta de eso también, en EOF — mismo patrón ya
// aceptado en el codebase para otros elementos delimitados explícitamente
// (plantuml.go sin @enduml, chart.go con JSON sin cerrar). El chequeo de
// límite strict existe porque un `<<math>>` sin `<<end>>` en modo strict
// tenía exactamente el mismo bug que #107: se tragaba todos los slides
// siguientes hasta EOF.
//
// El chequeo de límite strict está gateado a mode=="strict" a propósito: en
// flex el contenido va a columna 0 sin indentación (comentario de arriba),
// así que una fórmula LaTeX que arrancara con la palabra "SLIDE" o "SECTION"
// en su propia línea (p. ej. una matriz o vector nombrado así) dispararía
// esto por error si corriera también en flex — y flex ya termina
// correctamente en "---" o EOF.
//
// El tercer resultado dice si el bloque terminó en su <<end>>. En flex, un
// bloque que no llega a su <<end>> termina antes del primer límite de lámina
// o sección (FlexMathBoundary), como un $$.
func (p *MathParser) parseAngleForm(ctx *ParseContext, startIndex int, content *strings.Builder, caption, label *string) (int, []diagnostics.Diagnostic, bool) {
	if ctx.Mode != "flex" {
		return p.readAngleForm(ctx, startIndex, len(ctx.Lines), content, caption, label)
	}
	ix := ctx.mathIndex()
	j, closes := ix.stop(mathFormAngle, startIndex+1)
	if closes {
		return p.readAngleForm(ctx, startIndex, j+1, content, caption, label)
	}
	boundary := -1
	if b := ix.firstBoundary(startIndex + 1); b < j {
		boundary = b
	}
	return p.readAngleForm(ctx, startIndex, startIndex+unclosedFlexEnd(ctx.Lines, startIndex, boundary, j), content, caption, label)
}

// readAngleForm es parseAngleForm hasta la línea limit, sin incluirla.
func (p *MathParser) readAngleForm(ctx *ParseContext, startIndex, limit int, content *strings.Builder, caption, label *string) (int, []diagnostics.Diagnostic, bool) {
	lines, mode := ctx.Lines, ctx.Mode
	meta := newMathMetadata(ctx)
	consumed := 1
	closed := false

	for i := startIndex + 1; i < limit; i++ {
		trimmedLine := strings.TrimSpace(lines[i])

		if trimmedLine == "<<end>>" {
			consumed++
			closed = true
			break
		}
		if trimmedLine == "---" {
			break
		}
		if mode == "strict" && ctx.IsBlockBoundary(lines[i]) {
			break
		}
		if trimmedLine == "" {
			consumed++
			continue
		}
		if strings.HasPrefix(trimmedLine, "caption:") {
			// Igual que IMAGE/TABLE, el caption es prosa asociada a la
			// ecuación y no parte del LaTeX crudo.
			captionStr := strings.TrimPrefix(trimmedLine, "caption:")
			*caption = strings.Trim(strings.TrimSpace(captionStr), "\"")
			meta.read("caption", i, i)
			consumed++
			continue
		}
		if strings.HasPrefix(trimmedLine, "label:") {
			// issue #239: identificador de referencia cruzada (p. ej. "eq:euler").
			labelStr := strings.TrimPrefix(trimmedLine, "label:")
			*label = strings.Trim(strings.TrimSpace(labelStr), "\"")
			meta.read("label", i, i)
			consumed++
			continue
		}

		if content.Len() > 0 {
			content.WriteString("\n")
		}
		content.WriteString(trimmedLine)
		consumed++
	}

	return consumed, meta.diags, closed
}

// parseLiteral preserves all payload lines. Strict removes only the exact
// header whitespace prefix plus two spaces; Flex removes no whitespace.
// Blank lines shorter than that prefix are retained, rather than dropped.
func (p *MathParser) parseLiteral(ctx *ParseContext, start int, dollar bool) *ParseResult {
	rawOpen := ctx.Lines[start]
	base := ""
	if ctx.Mode == "strict" {
		base = rawOpen[:len(rawOpen)-len(strings.TrimLeft(rawOpen, " \t"))] + "  "
	}
	var body []string
	var caption, label string
	meta := newMathMetadata(ctx)
	consumed := 1
	closed := false
	if dollar {
		opening := strings.TrimLeft(rawOpen, " \t")
		rest := strings.TrimPrefix(opening, "$$")
		// Con CRLF, el "\r" es del final de la línea, no de su texto: "$$\r"
		// abre el bloque sin contenido y "$$x$$\r" es una fórmula de una línea,
		// como en LF. Lo que sigue al "$$" es la primera línea de la fórmula:
		// con texto conserva su "\r", y en blanco ("$$  \r") no lo conserva,
		// como cualquier línea en blanco. Las entradas del parser ya leen los
		// finales de línea como LF (lineend.ToLF), así que desde ellas no
		// llega ninguno; esto es lo que hace MathParser si se lo llama con
		// líneas que todavía los tienen.
		text := strings.TrimSuffix(rest, "\r")
		if inner, trailing, ok := SplitDollarLine(text, true); ok {
			result := &ParseResult{Element: ast.NewMathElement(ctx.Position(start), inner), ConsumedLines: 1}
			if trailing != "" {
				attachTrailingText(ctx, start, start, trailing, result)
			}
			return result
		}
		switch {
		case strings.TrimSpace(text) != "":
			body = append(body, rest)
		case text != "":
			body = append(body, text)
		}
	}
	// En flex, un bloque que no llega a su cierre termina antes del primer
	// límite de lámina o sección (FlexMathBoundary): la primera lectura dice
	// si cierra, y si no, se vuelve a leer hasta ahí.
	limit := len(ctx.Lines)
	if ctx.Mode == "flex" {
		form := mathFormAngle
		if dollar {
			form = mathFormDollarLiteral
		}
		ix := ctx.mathIndex()
		if j, closes := ix.stop(form, start+1); closes {
			limit = j + 1
		} else {
			boundary := -1
			if b := ix.firstBoundary(start + 1); b < j {
				boundary = b
			}
			limit = start + unclosedFlexEnd(ctx.Lines, start, boundary, j)
		}
	}
	var parseErr error
	for i := start + 1; i < limit; i++ {
		raw := ctx.Lines[i]
		trimmed := strings.TrimSpace(raw)
		if !dollar && trimmed == "<<end>>" || dollar && trimmed == "$$" {
			consumed++
			closed = true
			break
		}
		if trimmed == "---" || ctx.Mode == "strict" && ctx.IsBlockBoundary(raw) {
			break
		}
		line := raw
		if base != "" {
			if rest, ok := strings.CutPrefix(raw, base); ok {
				line = rest
			} else if trimmed != "" {
				// El error es de esta línea, no de la que abre el bloque.
				parseErr = errorAtLine(fmt.Errorf("literal math line requires structural indentation %q", base), i)
			}
		}
		if !dollar && (strings.HasPrefix(line, "caption:") || strings.HasPrefix(line, "label:")) {
			key, value, _ := strings.Cut(line, ":")
			value = strings.Trim(strings.TrimSpace(value), "\"")
			if key == "caption" {
				caption = value
			} else {
				label = value
			}
			meta.read(key, i, i)
		} else if text := strings.TrimSuffix(line, "\r"); dollar && strings.HasSuffix(text, "$$") {
			// "k $$\r" cierra el bloque como "k $$" en LF: lo que sigue al
			// "$$" es el final de la línea, no texto de la fórmula.
			body = append(body, strings.TrimSuffix(text, "$$"))
			consumed++
			closed = true
			break
		} else {
			if strings.TrimSpace(line) == "" {
				// Una línea en blanco queda como en LF, sin "\r", igual que
				// en DocumentStrictParser.
				line = strings.TrimSuffix(line, "\r")
			}
			body = append(body, line)
		}
		consumed++
	}
	if !closed {
		// Lo que no cierra es el bloque: el error va en la línea que lo abre,
		// como el de un ":::" sin cerrar, y cubre hasta la última línea que
		// tomó como suya.
		end := start + consumed - 1
		for end > start && strings.TrimSpace(ctx.Lines[end]) == "" {
			end--
		}
		parseErr = &LineError{Err: fmt.Errorf("literal math requires a closing delimiter"), Line: start, End: end}
	}
	m := ast.NewMathElement(ctx.Position(start), strings.Join(body, "\n"))
	m.Caption = caption
	m.Label = label
	return &ParseResult{Element: m, ConsumedLines: consumed, Error: parseErr, Diagnostics: meta.diags, Unclosed: !closed}
}

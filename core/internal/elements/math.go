// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"fmt"
	"strings"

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
	if isDollarFormat {
		consumedLines = p.parseDollarForm(ctx.Lines, startIndex, openingLine, &content)
	} else {
		consumedLines, diags, closed = p.parseAngleForm(ctx, startIndex, &content, &caption, &label)
	}

	math := ast.NewMathElement(pos, content.String())
	math.Caption = caption
	math.Label = label

	return &ParseResult{
		Element:       math,
		ConsumedLines: consumedLines,
		Error:         nil,
		Diagnostics:   diags,
		Unclosed:      !closed,
	}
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
// Soporta cierre en la misma línea ($$formula$$) o en una línea posterior.
func (p *MathParser) parseDollarForm(lines []string, startIndex int, openingLine string, content *strings.Builder) int {
	consumed := 1
	rest := strings.TrimSpace(strings.TrimPrefix(openingLine, "$$"))

	if strings.HasSuffix(rest, "$$") && rest != "$$" {
		// Cierre en la misma línea: $$formula$$
		content.WriteString(strings.TrimSpace(strings.TrimSuffix(rest, "$$")))
		return consumed
	}

	if rest != "" {
		content.WriteString(rest)
	}

	for i := startIndex + 1; i < len(lines); i++ {
		trimmedLine := strings.TrimSpace(lines[i])

		if strings.HasSuffix(trimmedLine, "$$") {
			inner := strings.TrimSpace(strings.TrimSuffix(trimmedLine, "$$"))
			if inner != "" {
				if content.Len() > 0 {
					content.WriteString("\n")
				}
				content.WriteString(inner)
			}
			consumed++
			break
		}
		if trimmedLine == "---" {
			break
		}

		if content.Len() > 0 {
			content.WriteString("\n")
		}
		content.WriteString(trimmedLine)
		consumed++
	}

	return consumed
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
// El tercer resultado dice si el bloque terminó en su <<end>>.
func (p *MathParser) parseAngleForm(ctx *ParseContext, startIndex int, content *strings.Builder, caption, label *string) (int, []diagnostics.Diagnostic, bool) {
	lines, mode := ctx.Lines, ctx.Mode
	meta := newMathMetadata(ctx)
	consumed := 1
	closed := false

	for i := startIndex + 1; i < len(lines); i++ {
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
		if strings.HasSuffix(text, "$$") && len(text) >= 2 {
			return &ParseResult{Element: ast.NewMathElement(ctx.Position(start), strings.TrimSuffix(text, "$$")), ConsumedLines: 1}
		}
		switch {
		case strings.TrimSpace(text) != "":
			body = append(body, rest)
		case text != "":
			body = append(body, text)
		}
	}
	var parseErr error
	for i := start + 1; i < len(ctx.Lines); i++ {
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

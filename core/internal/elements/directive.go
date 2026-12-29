// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"fmt"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

// DirectiveParser maneja elementos de directivas (@directivas)
type DirectiveParser struct{}

// CanParse determina si una línea es una directiva
func (p *DirectiveParser) CanParse(line string, mode string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "@")
}

// Parse parsea una directiva desde las líneas proporcionadas
func (p *DirectiveParser) Parse(ctx *ParseContext, startIndex int) *ParseResult {
	if startIndex >= len(ctx.Lines) {
		return &ParseResult{
			Element:       nil,
			ConsumedLines: 0,
			Error:         nil,
		}
	}

	pos := ctx.Position(startIndex)
	line := strings.TrimSpace(ctx.Lines[startIndex])

	if !strings.HasPrefix(line, "@") {
		return &ParseResult{
			Element:       nil,
			ConsumedLines: 0,
			Error:         nil,
		}
	}

	// Extract directive content
	directivePart := strings.TrimSpace(line[1:]) // Remove @
	if directivePart == "" {
		// Una "@" sola no abre ninguna directiva: se consume como siempre,
		// con aviso (DIRECTIVE004).
		return &ParseResult{
			Element:       nil,
			ConsumedLines: 1,
			Error:         nil,
			Diagnostics: []diagnostics.Diagnostic{ignoredLineWarning(ctx, startIndex, DirectiveTextRuleID, "directive-parser",
				"This line has an @ with no directive name and was ignored: %q. Write the directive name after the @, as in @notes.", line)},
		}
	}

	// Special handling for multi-line notes directives
	if directivePart == "notes:" || directivePart == "notes" {
		return p.parseNotesDirective(ctx, startIndex, pos)
	}

	// Parse name and parameters for other directives
	name, parameters, ignored, repeated := p.parseDirective(directivePart)

	directive := ast.NewDirectiveNode(pos, name)
	directive.Parameters = parameters
	result := &ParseResult{
		Element:       directive,
		ConsumedLines: 1,
		Error:         nil,
	}
	// @reveal nunca tuvo consumidor: se retira de forma explícita en vez de
	// dejarlo llegar al renderer como texto visible (issue #341).
	if name == "reveal" {
		result.Diagnostics = []diagnostics.Diagnostic{diagnostics.NewWarning("@reveal fue retirada; usá una directiva modificadora como @fade-in", pos, "directive-parser").WithRuleID("DIRECTIVE001")}
	} else if name == "layout" {
		result.Diagnostics = []diagnostics.Diagnostic{diagnostics.NewWarning("@layout fue retirada; declarà layout: en el bloque de metadata del slide", pos, "directive-parser").WithRuleID("DIRECTIVE002")}
	} else if !knownDirective(name) {
		result.Diagnostics = []diagnostics.Diagnostic{diagnostics.NewWarning("La directiva @"+name+" no tiene consumidor y fue ignorada", pos, "directive-parser").WithRuleID("DIRECTIVE003")}
	}
	if ignored != "" {
		result.Diagnostics = append(result.Diagnostics, ignoredParamWarning(ctx, startIndex, name, ignored))
	}
	// Un parámetro repetido pisa al anterior, como siempre; el anterior se
	// avisa (DIRECTIVE004).
	for _, r := range repeated {
		result.Diagnostics = append(result.Diagnostics, ignoredLineWarning(ctx, startIndex, DirectiveTextRuleID, "directive-parser",
			"The parameter %q of this @%s directive was ignored: the later %q replaces it; only the last one is read.",
			r[0], name, r[1]))
	}
	return result
}

// knownDirective enumera solo directivas que llegan a una semántica real:
// metadata, un módulo JS o una clase del elemento siguiente. Mantener esta
// lista explícita evita que una nueva grafía caiga en el renderer genérico sin
// diagnóstico (issue #341).
func knownDirective(name string) bool {
	switch name {
	case "background", "notes", "timer", "transition", "highlight", "auto-play",
		"center", "fade-in", "slide-up", "bounce", "large", "small", "spacing-wide", "margin-large",
		"float-left", "float-right", "no-transition", "full-screen":
		return true
	default:
		return false
	}
}

// parseDirectiveNameAndParams parses directive name and parameters
// Supports:
// @notes "Remember to mention budget impact"
// @timer 300
// @transition type="fade" duration="1000ms"
// @highlight color="yellow"
// @center
func (p *DirectiveParser) parseDirectiveNameAndParams(content string) (string, map[string]interface{}, string) {
	name, parameters, ignored, _ := p.parseDirective(content)
	return name, parameters, ignored
}

// parseDirective es parseDirectiveNameAndParams que además devuelve los
// parámetros key=value repetidos: por cada uno, el texto del que se pierde y
// el del que lo reemplaza.
func (p *DirectiveParser) parseDirective(content string) (string, map[string]interface{}, string, [][2]string) {
	parameters := make(map[string]interface{})
	var repeated [][2]string

	// Find first space to separate name from parameters. Both
	// "@directiva parametros" and "@directiva: parametros" are documented,
	// supported syntax — strip trailing ":" (TrimRight, not TrimSuffix,
	// so a typo'd double colon like "@highlight::" doesn't leave one
	// colon behind and silently miss the switch-case/CSS-class match
	// below) so the name used downstream never carries it.
	parts := strings.SplitN(content, " ", 2)
	name := strings.TrimRight(parts[0], ":")

	if len(parts) == 1 {
		// No parameters
		return name, parameters, "", nil
	}

	paramString := strings.TrimSpace(parts[1])
	if paramString == "" {
		return name, parameters, "", nil
	}
	ignored := ""

	// Special cases for specific directives
	switch name {
	case "notes":
		// @notes "Remember to mention budget impact"
		// Las comillas que envuelven el texto son un par; las que siguen son
		// del texto (`@notes ""One" and "two""`).
		if len(paramString) > 1 && strings.HasPrefix(paramString, "\"") && strings.HasSuffix(paramString, "\"") {
			parameters["content"] = paramString[1 : len(paramString)-1]
		} else {
			parameters["content"] = paramString
		}
	case "timer":
		// @timer 300
		if strings.Contains(paramString, "=") {
			// @timer duration=300 warning=60
			ignored = p.parseKeyValueParams(paramString, parameters, &repeated)
		} else {
			// @timer 300
			parameters["duration"] = paramString
		}
	case "transition":
		// @transition type="fade" duration="1000ms"
		ignored = p.parseKeyValueParams(paramString, parameters, &repeated)
	case "highlight":
		// @highlight color="yellow"
		if strings.Contains(paramString, "=") {
			ignored = p.parseKeyValueParams(paramString, parameters, &repeated)
		} else {
			// @highlight yellow
			parameters["color"] = paramString
		}
	case "delay":
		// @delay 2000
		parameters["ms"] = paramString
	case "include":
		// @include ruta.doclang (issue #238) — SIEMPRE valor crudo, nunca
		// key=value, igual que "delay": la ruta es lo único que
		// core/include.Expand reconoce en build-time (corre ANTES
		// del parser, sobre el texto crudo). Si esto ramificara por "=" como
		// timer/highlight, una ruta con "=" literal (rara, pero legal en un
		// nombre de archivo) rompería el round-trip.
		parameters["path"] = paramString
	case "auto-play":
		// @auto-play interval=5000
		if strings.Contains(paramString, "=") {
			ignored = p.parseKeyValueParams(paramString, parameters, &repeated)
		} else {
			// @auto-play 5000
			parameters["interval"] = paramString
		}
	case "background":
		// El valor habitual de @background es crudo: puede ser un color, una
		// ruta o data:image/...;base64,..., que contiene '=' como padding y
		// no debe confundirse con key=value. Las dos formas nombradas siguen
		// siendo útiles para callers que construyen metadatos explícitos.
		if strings.HasPrefix(paramString, "color=") || strings.HasPrefix(paramString, "image=") {
			ignored = p.parseKeyValueParams(paramString, parameters, &repeated)
		} else {
			parameters["value"] = paramString
		}
	default:
		// Generic key=value parameters
		if strings.Contains(paramString, "=") {
			ignored = p.parseKeyValueParams(paramString, parameters, &repeated)
		} else {
			// Single value parameter
			parameters["value"] = paramString
		}
	}

	return name, parameters, ignored, repeated
}

// parseKeyValueParams parses parameters in key=value format. Un parámetro
// repetido pisa al anterior, como siempre; repeated recibe el texto de los
// dos.
func (p *DirectiveParser) parseKeyValueParams(paramString string, parameters map[string]interface{}, repeated *[][2]string) (ignored string) {
	raws := map[string]string{}
	// Simple parser for key=value pairs
	// Handles: key=value key2="value with spaces" key3='single quotes'

	i := 0
	for i < len(paramString) {
		// Skip whitespace
		for i < len(paramString) && (paramString[i] == ' ' || paramString[i] == '\t') {
			i++
		}
		if i >= len(paramString) {
			break
		}

		// Parse key. Un resto sin "=" (o una clave sin valor) no llega a
		// ningún parámetro: se devuelve para avisarlo (DIRECTIVE004).
		keyStart := i
		for i < len(paramString) && paramString[i] != '=' {
			i++
		}
		if i >= len(paramString) {
			return strings.TrimSpace(paramString[keyStart:])
		}
		key := strings.TrimSpace(paramString[keyStart:i])
		i++ // skip '='

		// Parse value
		if i >= len(paramString) {
			return strings.TrimSpace(paramString[keyStart:])
		}

		var value string
		switch paramString[i] {
		case '"':
			// Quoted value with double quotes
			i++ // skip opening quote
			valueStart := i
			for i < len(paramString) && paramString[i] != '"' {
				i++
			}
			value = paramString[valueStart:i]
			if i < len(paramString) {
				i++ // skip closing quote
			}
		case '\'':
			// Quoted value with single quotes
			i++ // skip opening quote
			valueStart := i
			for i < len(paramString) && paramString[i] != '\'' {
				i++
			}
			value = paramString[valueStart:i]
			if i < len(paramString) {
				i++ // skip closing quote
			}
		default:
			// Unquoted value
			valueStart := i
			for i < len(paramString) && paramString[i] != ' ' && paramString[i] != '\t' {
				i++
			}
			value = paramString[valueStart:i]
		}

		raw := strings.TrimSpace(paramString[keyStart:i])
		if prev, ok := raws[key]; ok {
			*repeated = append(*repeated, [2]string{prev, raw})
		}
		raws[key] = raw
		parameters[key] = value
	}
	return ""
}

// parseNotesDirective parses multi-line notes directives
// Supports both @notes: and @notes formats with multi-line content
func (p *DirectiveParser) parseNotesDirective(ctx *ParseContext, startIndex int, pos diagnostics.Position) *ParseResult {
	consumedLines := 1
	var notesContent []string

	// Check if the notes directive has content on the same line
	line := strings.TrimSpace(ctx.Lines[startIndex])
	directivePart := strings.TrimSpace(line[1:]) // Remove @

	// If it's @notes with content on the same line like @notes "content"
	if directivePart != "notes:" && directivePart != "notes" {
		name, parameters, ignored := p.parseDirectiveNameAndParams(directivePart)
		directive := ast.NewDirectiveNode(pos, name)
		directive.Parameters = parameters
		result := &ParseResult{
			Element:       directive,
			ConsumedLines: 1,
			Error:         nil,
		}
		if ignored != "" {
			result.Diagnostics = append(result.Diagnostics, ignoredParamWarning(ctx, startIndex, name, ignored))
		}
		return result
	}

	if ctx.Mode == "strict" {
		return p.parseStrictNotesBody(ctx, startIndex, pos)
	}

	// Collect multi-line content after @notes: or @notes
	for i := startIndex + 1; i < len(ctx.Lines); i++ {
		nextLine := strings.TrimSpace(ctx.Lines[i])

		// Stop if we hit another directive, slide break, or empty line that indicates end of notes
		if strings.HasPrefix(nextLine, "@") ||
			strings.HasPrefix(nextLine, "---") ||
			strings.HasPrefix(nextLine, "#") ||
			(nextLine == "" && i > startIndex+1 && len(notesContent) > 0) {
			break
		}

		// Add non-empty lines to notes content
		if nextLine != "" {
			notesContent = append(notesContent, nextLine)
			consumedLines++
		} else if len(notesContent) > 0 {
			// Empty line in the middle of notes content - add it to preserve formatting
			notesContent = append(notesContent, "")
			consumedLines++
		}
	}

	// Create the notes directive
	directive := ast.NewDirectiveNode(pos, "notes")
	directive.Parameters = make(map[string]interface{})
	if len(notesContent) > 0 {
		directive.Parameters["content"] = strings.Join(notesContent, "\n")
	} else {
		directive.Parameters["content"] = ""
	}

	return &ParseResult{
		Element:       directive,
		ConsumedLines: consumedLines,
		Error:         nil,
	}
}

// NotesBodyRuleID es el aviso de un `@notes` strict cuyo cuerpo toma como
// nota a un elemento hermano escrito a su sangría (ver parseStrictNotesBody).
const NotesBodyRuleID = "DIRECTIVE005"

// parseStrictNotesBody lee el cuerpo de un `@notes` de varias líneas en
// strict.
//
// El cuerpo es el de siempre: las líneas que siguen a `@notes` hasta una línea
// en blanco (después de la primera nota) o una que empieza con `@`, `---` o
// `#`, con el conteo de siempre, que no cuenta las líneas en blanco de antes
// de la primera nota (las últimas notas se vuelven a leer después de @notes,
// como en flex). La única diferencia es que un `SLIDE` o `SECTION` en la
// columna 0 lo termina: antes las notas se lo llevaban y el parser cortaba con
// un error interno.
//
// La lectura no cambia, pero si el cuerpo toma una línea a la sangría de
// `@notes`, o a menos, que abre un elemento bien escrito
// (opensStrictNotesSibling), lleva el aviso DIRECTIVE005: cubre desde `@notes`
// hasta su última nota y nombra la línea del hermano por su contenido. Es el
// mismo criterio que TEXT002 para un TEXT sin cuerpo.
func (p *DirectiveParser) parseStrictNotesBody(ctx *ParseContext, startIndex int, pos diagnostics.Position) *ParseResult {
	headerIndent := CalculateIndentLevel(ctx.Lines[startIndex])
	var content []string
	last := startIndex
	sibling := -1
	for i := startIndex + 1; i < len(ctx.Lines); i++ {
		raw := ctx.Lines[i]
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			if len(content) > 0 {
				break
			}
			continue
		}
		if strings.HasPrefix(trimmed, "@") || strings.HasPrefix(trimmed, "---") ||
			strings.HasPrefix(trimmed, "#") || ctx.IsBlockBoundary(raw) {
			break
		}
		if sibling < 0 && opensStrictNotesSibling(ctx, raw, trimmed, headerIndent) {
			sibling = i
		}
		content = append(content, trimmed)
		last = i
	}

	result := &ParseResult{}
	if sibling >= 0 {
		opener := strings.TrimSpace(ctx.Lines[sibling])
		result.Diagnostics = []diagnostics.Diagnostic{diagnostics.NewWarning(fmt.Sprintf(
			"The @notes body took in %s on the line %q, and the lines after it up to a blank line, as notes. To keep them as notes, indent them under @notes; to make them elements, leave a blank line between the notes and them.",
			absorbedElementLabel(opener), shortLine(opener)),
			pos, "directive-parser").WithRuleID(NotesBodyRuleID).WithEndPosition(ctx.Position(last))}
	}

	directive := ast.NewDirectiveNode(pos, "notes")
	directive.Parameters = map[string]interface{}{"content": strings.Join(content, "\n")}
	result.Element = directive
	// El conteo de siempre: @notes y una línea por nota.
	result.ConsumedLines = 1 + len(content)
	return result
}

// opensStrictNotesSibling dice si raw, una línea con texto del cuerpo de un
// `@notes` strict, abre un elemento hermano de las notas: el que DIRECTIVE005
// nombra. La línea sigue siendo nota.
//
// Una línea más sangrada que `@notes` no avisa: es la forma que escribe fmt
// para un cuerpo de notas. Una línea a la sangría de `@notes`, o a menos,
// avisa cuando abre un elemento en la forma que ese elemento acepta, con el
// criterio de TEXT002 (OpensElementAfterEmptyText): una palabra clave sola o
// con lo que su elemento lee, un bloque `:::tipo`, una etiqueta `<<…>>`, una
// fila `| … |` o un `SECTION "…"` dentro de un SLIDE. Una línea sin los dos
// espacios de sangría que el contenedor exige tampoco avisa: el contenedor no
// la leería.
func opensStrictNotesSibling(ctx *ParseContext, raw, trimmed string, headerIndent int) bool {
	if CalculateIndentLevel(raw) > headerIndent || !strings.HasPrefix(raw, "  ") {
		return false
	}
	return OpensElementAfterEmptyText(ctx, trimmed)
}

// ignoredParamWarning es el DIRECTIVE004 del texto de una directiva que no
// llega a ningún parámetro: un resto sin "=" donde la directiva lee pares
// clave=valor (`@transition fade`), o una clave sin valor.
func ignoredParamWarning(ctx *ParseContext, i int, name, ignored string) diagnostics.Diagnostic {
	return ignoredLineWarning(ctx, i, DirectiveTextRuleID, "directive-parser",
		"Part of this @%s directive is not a key=value parameter and was ignored: %q. Write it as key=value, as in @%s %s.",
		name, ignored, name, directiveParamExample(name))
}

// directiveParamExample es un parámetro de ejemplo de la directiva name para
// el mensaje de DIRECTIVE004.
func directiveParamExample(name string) string {
	switch name {
	case "transition":
		return `type="fade"`
	case "highlight":
		return `color="yellow"`
	case "timer":
		return "duration=300"
	case "auto-play":
		return "interval=5000"
	case "background":
		return `color="#ffffff"`
	}
	return `key="value"`
}

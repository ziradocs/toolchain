// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"fmt"
	"regexp"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/internal/footnote"
)

// ChecklistParser maneja elementos de listas de tareas/checklists
type ChecklistParser struct{}

// CanParse determina si una línea es el inicio de una lista de tareas
func (p *ChecklistParser) CanParse(line string, mode string) bool {
	trimmed := strings.TrimSpace(line)

	// Strict mode: CHECKLIST keyword
	if mode == "strict" && strings.HasPrefix(trimmed, "CHECKLIST") {
		return true
	}

	// Both modes: Markdown checklist syntax
	return p.isChecklistItem(trimmed)
}

// canParseAt es CanParse. En un documento, "- [x](url)" es una viñeta con un
// enlace.
func (p *ChecklistParser) canParseAt(ctx *ParseContext, i int) bool {
	if ctx.DocumentMarkdown && ctx.Mode == "flex" {
		_, ok := documentTask(strings.TrimSpace(ctx.Lines[i]))
		return ok
	}
	return p.CanParse(ctx.Lines[i], ctx.Mode)
}

// Parse parsea una lista de tareas desde las líneas proporcionadas
func (p *ChecklistParser) Parse(ctx *ParseContext, startIndex int) *ParseResult {
	if ctx.DocumentMarkdown && ctx.Mode == "flex" {
		return parseDocumentTasks(ctx, startIndex)
	}
	if startIndex >= len(ctx.Lines) {
		return &ParseResult{
			Element:       nil,
			ConsumedLines: 0,
			Error:         nil,
		}
	}

	pos := ctx.Position(startIndex)
	element := ast.NewChecklistElement(pos)
	consumed := 0
	notes := notesInList{anyIndent: true}
	line := strings.TrimSpace(ctx.Lines[startIndex])
	var diags []diagnostics.Diagnostic

	if ctx.Mode == "strict" && strings.HasPrefix(line, "CHECKLIST") {
		// El texto de la propia línea CHECKLIST no se lee (STRICT004).
		if d := keywordLineRestWarning(ctx, startIndex, "CHECKLIST", "checklist-parser"); d != nil {
			diags = append(diags, *d)
		}
		headerIndent := CalculateIndentLevel(ctx.Lines[startIndex])
		// Skip CHECKLIST line
		consumed++
		startIndex++

		// Process indented checklist items
		n, d := p.parseStrictChecklist(ctx, startIndex, headerIndent, element, &notes)
		consumed += n
		diags = append(diags, d...)
	} else {
		// Markdown-style parsing
		consumed = p.parseMarkdownChecklist(ctx, startIndex, element, &notes)
	}

	// Set end position
	if consumed > 0 {
		// índice de la última línea consumida (startIndex+consumed-1); misma
		// aritmética que antes del offset (#245).
		element.EndPosition = ctx.Position(startIndex + consumed - notes.tail - 1)
	}

	return &ParseResult{
		Element:       element,
		ConsumedLines: consumed,
		Error:         nil,
		Diagnostics:   append(diags, notes.diags...),
		Rest:          notes.elements,
	}
}

// ChecklistLineBeforeFirstItemRuleID es el aviso de una línea del cuerpo de
// un CHECKLIST strict que va antes del primer ítem: no es ítem ni
// continuación de uno, y se descarta.
const ChecklistLineBeforeFirstItemRuleID = "CHECKLIST001"

// ChecklistEmptyItemRuleID es el aviso de un ítem de CHECKLIST strict sin
// texto (`[ ]` solo), que no llega al AST.
const ChecklistEmptyItemRuleID = "CHECKLIST002"

// parseStrictChecklist parsea una lista de tareas en modo estricto. La
// cabecera CHECKLIST tiene sangría headerIndent (ver EndsStrictBody).
func (p *ChecklistParser) parseStrictChecklist(ctx *ParseContext, startIndex, headerIndent int, element *ast.ChecklistElement, notes *notesInList) (int, []diagnostics.Diagnostic) {
	var diags []diagnostics.Diagnostic
	lines := ctx.Lines
	consumed := 0
	expectedIndent := -1
	nest := checklistNest{strict: true}
	var run continuationRun

	for i := startIndex; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		// Calculate current line indentation
		currentIndent := CalculateIndentLevel(line)

		// Skip empty lines
		if trimmed == "" {
			run.last = noBreak
			consumed++
			continue
		}

		// Una primera línea sin sangría, con la cabecera sangrada, no es del
		// CHECKLIST: es lo que sigue al bloque que lo contiene (el SLIDE o
		// SECTION siguiente). Antes se consumía y el parser cortaba con un
		// error interno; `fmt` de un CHECKLIST vacío escribía justo eso.
		if expectedIndent == -1 && currentIndent == 0 && headerIndent > 0 {
			break
		}

		// Auto-detect expected indentation from first non-empty line
		if expectedIndent == -1 && currentIndent > 0 {
			expectedIndent = currentIndent
		}

		// Check if this line should be part of the checklist block
		if expectedIndent > 0 && currentIndent < expectedIndent && trimmed != "" {
			break
		}

		// Un comentario de un documento va después de la lista.
		if taken := notes.comment(ctx, i); taken > 0 {
			run.last = noBreak
			consumed += taken
			i += taken - 1
			continue
		}

		// Check if line starts a new element. Una línea más sangrada que
		// CHECKLIST solo corta con la palabra clave completa (issue #489),
		// pero solo cuando ya hay un ítem: antes del primero no hay cuerpo
		// de ítem que proteger, y una palabra pegada corta por prefijo como
		// en main ("TEXTO" con su cuerpo sigue siendo un TEXT).
		if nest.last() == nil {
			if IsNewElement(line, "strict") {
				break
			}
		} else if EndsStrictBody(line, headerIndent) {
			break
		}

		// Parse checklist item
		if p.isStrictChecklistItem(trimmed) {
			content, checked := p.parseStrictChecklistContent(trimmed)
			if content != "" {
				run.item(ctx.hardBreak(line))
				nest.add(element, ast.NewChecklistItem(ctx.Position(i), content, checked), currentIndent, trimmed)
			} else {
				// Un ítem sin texto no llega al AST, como siempre; ahora con
				// aviso (CHECKLIST002).
				diags = append(diags, ignoredLineWarning(ctx, i, ChecklistEmptyItemRuleID, "checklist-parser",
					"This CHECKLIST item has no text and was ignored: %q. Write the task after the box, as in [ ] Review the draft.",
					trimmed))
			}
		} else if last := nest.last(); currentIndent >= expectedIndent && last != nil {
			// Continuation line: pertenece al último item abierto, el más
			// profundo, que es el que la línea sigue. Se junta en run y se
			// escribe de una vez (ver continuationRun).
			if !ContinuesItem(trimmed) || footnote.Opens(trimmed) {
				run.last = noBreak
			}
			run.add(&last.Content, ctx.proseLine(line))
		} else if last == nil {
			// Antes del primer ítem no hay a qué pegarla: se descarta,
			// como siempre, pero con aviso.
			diags = append(diags, diagnostics.NewWarning(
				fmt.Sprintf("This line of the CHECKLIST comes before its first item and was discarded: %q. Start it with \"- [ ]\" or move it after an item.", trimmed),
				ctx.Position(i), "checklist-parser").WithRuleID(ChecklistLineBeforeFirstItemRuleID))
		}

		consumed++
	}
	run.flush()

	return consumed, diags
}

// parseMarkdownChecklist parsea una lista de tareas en formato Markdown. Las
// notas que se definen pegadas a sus tareas quedan en notes. Una tarea no
// tiene líneas de continuación: la definición es su propio párrafo también
// sangrada dentro de ella.
func (p *ChecklistParser) parseMarkdownChecklist(ctx *ParseContext, startIndex int, element *ast.ChecklistElement, notes *notesInList) int {
	lines := ctx.Lines
	consumed := 0
	var nest checklistNest
	isItem := func(line string) bool {
		trimmed := strings.TrimSpace(line)
		return p.isChecklistItem(trimmed) || (&PointsParser{}).isListItem(trimmed)
	}

	for i := startIndex; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		// Stop at empty lines
		if trimmed == "" {
			// Allow one empty line within checklist
			if i+1 < len(lines) && p.isChecklistItem(strings.TrimSpace(lines[i+1])) {
				consumed++
				continue
			}
			break
		}

		if taken := notes.take(ctx, i, isItem); taken > 0 {
			consumed += taken
			i += taken - 1
			continue
		}

		// Check if this is a checklist item
		if !p.isChecklistItem(trimmed) {
			break
		}

		// Sangría en columnas, con tabuladores a paradas de 4 como CommonMark.
		indent := IndentColumns(line)

		// Extract content and checked status
		content, checked := p.parseChecklistContent(trimmed)
		if content != "" {
			nest.add(element, ast.NewChecklistItem(ctx.Position(i), content, checked), indent, trimmed)
		}
		notes.item(ctx, i)

		consumed++
	}

	return consumed
}

// checklistNest arma el árbol de una lista de tareas con la misma regla que
// legacyNest (points.go): una tarea es sub-tarea de la de arriba solo si su
// marcador empieza en la columna de contenido de esa tarea o más adentro (la
// que sigue a "- "); en strict, si está más sangrada que ella. Si no llega, es
// su hermana, también cuando está más afuera que la primera. Antes solo había
// dos niveles: todo lo que pasaba del base se colgaba del último item base.
// SubItems ya era recursivo en el AST y en el esquema, así que el JSON no
// cambia de forma.
type checklistNest struct {
	stack []checklistLevel
	// strict: cualquier tarea más sangrada que la de arriba es su sub-tarea,
	// como en legacyNest.
	strict bool
}

type checklistLevel struct {
	content int
	item    *ast.ChecklistItem
}

func (n *checklistNest) add(element *ast.ChecklistElement, item *ast.ChecklistItem, indent int, trimmed string) {
	// "- [x] a": el contenido de la tarea empieza después de "- ". En la
	// forma strict "[x] a" no hay viñeta, y basta una columna más.
	width := 1
	if !n.strict && trimmed != "" && (trimmed[0] == '-' || trimmed[0] == '*' || trimmed[0] == '+') {
		width = 2
	}
	level := checklistLevel{content: indent + width}
	for len(n.stack) > 0 && indent < n.stack[len(n.stack)-1].content {
		n.stack = n.stack[:len(n.stack)-1]
	}
	if len(n.stack) == 0 {
		element.Items = append(element.Items, *item)
		level.item = &element.Items[len(element.Items)-1]
		n.stack = append(n.stack, level)
		return
	}
	parent := n.stack[len(n.stack)-1].item
	parent.SubItems = append(parent.SubItems, *item)
	level.item = &parent.SubItems[len(parent.SubItems)-1]
	n.stack = append(n.stack, level)
}

func (n *checklistNest) last() *ast.ChecklistItem {
	if len(n.stack) == 0 {
		return nil
	}
	return n.stack[len(n.stack)-1].item
}

// markdownChecklistItemRe es una tarea en Markdown: - [ ], - [x] o - [X].
var markdownChecklistItemRe = regexp.MustCompile(`^[-*+]\s*\[([xX\s])\]\s*(.*)`)

// isChecklistItem verifica si una línea es un item de checklist
func (p *ChecklistParser) isChecklistItem(line string) bool {
	return markdownChecklistItemRe.MatchString(line)
}

// parseChecklistContent extrae el contenido y estado de un item de checklist
func (p *ChecklistParser) parseChecklistContent(line string) (string, bool) {
	matches := markdownChecklistItemRe.FindStringSubmatch(line)

	if len(matches) < 3 {
		return "", false
	}

	checked := strings.ToLower(matches[1]) == "x"
	content := strings.TrimSpace(matches[2])

	return content, checked
}

// strictChecklistItemRe acepta tanto "[x] item" (histórico) como
// "- [x] item"/"* [x] item"/"+ [x] item" (issue del audit 2026-09-11, F6):
// CHECKLIST en modo strict exigía la forma pelada, inconsistente con POINTS
// (que sí acepta bullet en strict, points.go) y con CHECKLIST en modo flex
// (isChecklistItem, arriba) — un autor que escribía "- [x] item" bajo
// CHECKLIST en strict veía la lista renderizarse vacía, sin ningún
// diagnóstico (gallery/01_strict_mode_basics.slidelang usaba POINTS en su
// lugar para esquivar esto, en vez de CHECKLIST). El bullet es opcional
// (?:...)? para no romper el formato pelado ya existente.
var strictChecklistItemRe = regexp.MustCompile(`^(?:[-*+]\s*)?\[([xX\s])\]\s*(.*)`)

// isStrictChecklistItem verifica si una línea es un item de checklist en modo estricto
func (p *ChecklistParser) isStrictChecklistItem(line string) bool {
	return strictChecklistItemRe.MatchString(line)
}

// parseStrictChecklistContent extrae el contenido y estado de un item de checklist en modo estricto
func (p *ChecklistParser) parseStrictChecklistContent(line string) (string, bool) {
	matches := strictChecklistItemRe.FindStringSubmatch(line)

	if len(matches) < 3 {
		return "", false
	}

	checked := strings.ToLower(matches[1]) == "x"
	content := strings.TrimSpace(matches[2])

	return content, checked
}

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"fmt"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/internal/htmlcomment"
)

// QuoteParser maneja citas en bloque usando sintaxis Markdown (>)
type QuoteParser struct{}

// CanParse verifica si la línea inicia una cita en bloque
func (p *QuoteParser) CanParse(line string, mode string) bool {
	trimmed := strings.TrimSpace(line)

	// En modo strict, buscar palabra clave QUOTE
	if mode == "strict" && strings.HasPrefix(trimmed, "QUOTE") {
		return true
	}

	// En modo flex, buscar sintaxis Markdown (>)
	if mode == "flex" && strings.HasPrefix(trimmed, ">") {
		return true
	}

	return false
}

// Parse parsea una cita en bloque desde las líneas proporcionadas
func (p *QuoteParser) Parse(ctx *ParseContext, startIndex int) *ParseResult {
	if startIndex >= len(ctx.Lines) {
		return &ParseResult{
			Element:       nil,
			ConsumedLines: 0,
			Error:         nil,
		}
	}

	pos := ctx.Position(startIndex)

	// Procesar modo strict
	if ctx.Mode == "strict" {
		return p.parseStrict(ctx, startIndex, pos)
	}

	// Procesar modo flex (Markdown)
	return p.parseFlex(ctx, startIndex, pos)
}

// parseStrict parsea citas en modo strict
func (p *QuoteParser) parseStrict(ctx *ParseContext, startIndex int, pos diagnostics.Position) *ParseResult {
	consumed := 0
	line := strings.TrimSpace(ctx.Lines[startIndex])
	// La sangría de la propia línea QUOTE: una línea en blanco solo sigue
	// dentro de la cita si lo que viene después está MÁS sangrado que ella.
	quoteIndent := CalculateIndentLevel(ctx.Lines[startIndex])

	var diags []diagnostics.Diagnostic
	var contentBuilder strings.Builder

	// Saltar línea QUOTE. Su propio texto (`QUOTE una cita`, `QUOTE: una
	// cita`) es la primera línea de la cita; lo que keywordLineText no lee
	// (pegado a la palabra clave, un \ref, lo que el cuerpo no leería como
	// texto de la cita) es STRICT004. Las líneas que la cita toma no cambian.
	if strings.HasPrefix(line, "QUOTE") {
		header, fix := keywordLineText(line, "QUOTE")
		if fix != "" {
			diags = append(diags, keywordLineTextWarning(ctx, startIndex, "QUOTE", "quote-parser", fix))
		}
		contentBuilder.WriteString(header)
		consumed++
		startIndex++
	}
	// headerLen es lo que la línea QUOTE puso en la cita: una línea en blanco
	// sigue dentro de la cita solo si el cuerpo ya tiene texto, como antes.
	headerLen := contentBuilder.Len()

	var author, source string
	authorLine, sourceLine := -1, -1
	// Sangría base del cuerpo: la de su primera línea. Un item de lista más
	// sangrado que ella guarda la diferencia (keepListIndent).
	bodyIndent := firstBodyIndent(ctx.Lines, startIndex, nil)

	// Procesar líneas hasta encontrar separador o final
	for i := startIndex; i < len(ctx.Lines); i++ {
		line := strings.TrimSpace(ctx.Lines[i])

		// Una línea en blanco corta la cita, salvo que ya haya texto y la
		// siguiente línea con contenido siga más sangrada que QUOTE: entonces
		// es una línea vacía DENTRO de la cita (un párrafo aparte, como el
		// `>` vacío de flex) y cada línea en blanco cuenta. Lo que ya se leía
		// antes —una línea en blanco seguida de algo sin esa sangría— no
		// cambia.
		if line == "" {
			next := i + 1
			for next < len(ctx.Lines) && strings.TrimSpace(ctx.Lines[next]) == "" {
				next++
			}
			if contentBuilder.Len() > headerLen && next < len(ctx.Lines) && p.continuesQuote(ctx, next, quoteIndent) {
				for k := i; k < next; k++ {
					contentBuilder.WriteString("\n")
					consumed++
				}
				i = next - 1
				continue
			}
			break
		}

		// Parar en separador de slide o en el inicio de otro elemento. Una
		// línea más sangrada que QUOTE solo corta con la palabra clave
		// completa (EndsStrictBody, issue #489); en flex, como siempre.
		//
		// El límite de bloque (ctx.IsBlockBoundary, sobre la línea cruda: el
		// SLIDE o SECTION de columna 0 y, en una presentación, lo que el
		// separador de láminas lee como SLIDE) también corta, aunque no haya
		// línea en blanco antes: EndsStrictBody no conoce SLIDE ni un SECTION
		// sin espacio después (`SECTION`, `SECTION\t"B"`), y la cita se
		// tragaba esa línea. Un "SLIDE …" sangrado dos espacios o más, y
		// "SLIDEfoo", siguen siendo texto de la cita.
		if line == "---" || ctx.IsBlockBoundary(ctx.Lines[i]) || p.endsBody(ctx, i, quoteIndent) {
			break
		}

		// Buscar metadatos especiales. Un segundo AUTHOR: o SOURCE: pisa al
		// primero, como siempre; el primero se avisa (QUOTE001) porque su
		// texto ya no llega al AST.
		if strings.HasPrefix(line, "AUTHOR:") {
			if authorLine >= 0 {
				diags = append(diags, repeatedQuoteMetadata(ctx, authorLine, i, "AUTHOR:"))
			}
			author = strings.TrimSpace(strings.TrimPrefix(line, "AUTHOR:"))
			authorLine = i
			consumed++
			continue
		}

		if strings.HasPrefix(line, "SOURCE:") {
			if sourceLine >= 0 {
				diags = append(diags, repeatedQuoteMetadata(ctx, sourceLine, i, "SOURCE:"))
			}
			source = strings.TrimSpace(strings.TrimPrefix(line, "SOURCE:"))
			sourceLine = i
			consumed++
			continue
		}

		// Agregar contenido
		if contentBuilder.Len() > 0 {
			contentBuilder.WriteString("\n")
		}
		contentBuilder.WriteString(keepListIndent(ctx.Lines[i], bodyIndent))
		consumed++
	}

	quote := ast.NewQuoteElement(pos, contentBuilder.String())
	quote.Author = author
	quote.Source = source

	return &ParseResult{
		Element:       quote,
		ConsumedLines: consumed,
		Error:         nil,
		Diagnostics:   diags,
	}
}

// quoteHeaderText dice si rest, el texto que sigue a la palabra clave en la
// línea de un QUOTE strict, se lee como la primera línea de la cita. Es así
// cuando el cuerpo de la cita lo leería como texto suyo escrito en su propia
// línea: no un `---`, ni un AUTHOR: o SOURCE: (metadatos), ni una línea que
// abre otro elemento con la palabra clave completa o un marcador simbólico
// (@, |, :::, <<). Es la misma regla con que `fmt` decide si una línea de la
// cita se puede escribir en strict (validateStrictQuoteContent), así que lo
// que se lee de la línea QUOTE vuelve igual por el cuerpo.
func quoteHeaderText(rest string) bool {
	if rest == "" || rest == "---" || strings.HasPrefix(rest, "AUTHOR:") || strings.HasPrefix(rest, "SOURCE:") {
		return false
	}
	return !startsStrictElementLine(rest, true)
}

// repeatedQuoteMetadata es el QUOTE001 de un AUTHOR: o SOURCE: (key) en la
// línea earlier que la línea later reemplaza.
func repeatedQuoteMetadata(ctx *ParseContext, earlier, later int, key string) diagnostics.Diagnostic {
	return ignoredLineWarning(ctx, earlier, QuoteLineRuleID, "quote-parser",
		"This %s line of the QUOTE was ignored: %q. The later %q replaces it; a QUOTE keeps only one.",
		key, strings.TrimSpace(ctx.Lines[earlier]), strings.TrimSpace(ctx.Lines[later]))
}

// continuesQuote dice si la línea con contenido que sigue a una línea en blanco
// pertenece todavía a la cita: está más sangrada que QUOTE y no abre otro
// elemento ni es un separador de slide.
func (p *QuoteParser) continuesQuote(ctx *ParseContext, index, quoteIndent int) bool {
	if CalculateIndentLevel(ctx.Lines[index]) <= quoteIndent || ctx.IsBlockBoundary(ctx.Lines[index]) {
		return false
	}
	trimmed := strings.TrimSpace(ctx.Lines[index])
	return trimmed != "---" && !p.endsBody(ctx, index, quoteIndent)
}

// endsBody dice si ctx.Lines[index] abre otro elemento y corta el cuerpo de
// la cita: en strict según EndsStrictBody, en flex según IsNewElement.
func (p *QuoteParser) endsBody(ctx *ParseContext, index, quoteIndent int) bool {
	if ctx.Mode == "strict" {
		return EndsStrictBody(ctx.Lines[index], quoteIndent)
	}
	return IsNewElement(strings.TrimSpace(ctx.Lines[index]), ctx.Mode)
}

// parseFlex parsea citas en modo flex (Markdown)
func (p *QuoteParser) parseFlex(ctx *ParseContext, startIndex int, pos diagnostics.Position) *ParseResult {
	consumed := 0
	var contentBuilder strings.Builder

	// Procesar líneas que empiecen con >. Se quita el ">" y UN espacio
	// opcional, como en Markdown; lo que queda de sangría solo se conserva en
	// los items de lista (keepListIndent), que es lo que dice qué item
	// cuelga de cuál.
	var body []string
	var breaks []hardBreak
	for i := startIndex; i < len(ctx.Lines); i++ {
		line := strings.TrimSpace(ctx.Lines[i])

		// Si no empieza con >, terminar la cita
		if !strings.HasPrefix(line, ">") {
			break
		}

		rest := strings.TrimPrefix(line, ">")
		rest = strings.TrimPrefix(rest, " ")
		body = append(body, rest)
		breaks = append(breaks, ctx.hardBreak(ctx.Lines[i]))
		consumed++
	}
	if alert := parseAlert(ctx, startIndex, body); alert != nil {
		return alert
	}
	// La base es la menor sangría del cuerpo: una primera línea de prosa más
	// sangrada que la lista no debe aplanarla.
	base := -1
	for _, rest := range body {
		if strings.TrimSpace(rest) == "" {
			continue
		}
		if n := CalculateIndentLevel(rest); base < 0 || n < base {
			base = n
		}
	}
	for i, rest := range body {
		body[i] = keepListIndent(rest, base)
	}
	ctx.breakQuoteLines(body, breaks)
	for _, rest := range body {
		if contentBuilder.Len() > 0 {
			contentBuilder.WriteString("\n")
		}
		contentBuilder.WriteString(rest)
	}

	// Extraer autor si está en formato "-- Autor" al final
	content := contentBuilder.String()
	author := ""

	// Buscar patrón "-- Autor" al final
	lines := strings.Split(content, "\n")
	if len(lines) > 0 {
		lastLine := strings.TrimSpace(lines[len(lines)-1])
		if strings.HasPrefix(lastLine, "--") || strings.HasPrefix(lastLine, "—") {
			author = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(lastLine, "--"), "—"))
			// Content context distinguishes one attribution separator from authored
			// body lines. Multiple terminal separators are ambiguous; never trim.
			bodyEnd := len(lines) - 1
			if ctx.ContentMarkdown && author != "" {
				blankCount := 0
				for k := bodyEnd - 1; k >= 0 && lines[k] == ""; k-- {
					blankCount++
				}
				if blankCount > 1 {
					return &ParseResult{ConsumedLines: consumed, Error: fmt.Errorf("ambiguous multiple blank quote lines before attribution in content Markdown")}
				}
				if blankCount == 1 {
					bodyEnd--
				}
			}
			// Remove the author line and only its explicit content separator.
			if bodyEnd > 0 {
				content = strings.Join(lines[:bodyEnd], "\n")
			} else {
				content = ""
			}
		}
	}

	quote := ast.NewQuoteElement(pos, content)
	if author != "" {
		quote.Author = author
	}

	return &ParseResult{
		Element:       quote,
		ConsumedLines: consumed,
		Error:         nil,
	}
}

// alertBlocks son los avisos de GitHub y el bloque ::: al que corresponde cada
// uno.
var alertBlocks = map[string]string{
	"[!NOTE]":      "note",
	"[!TIP]":       "tip",
	"[!IMPORTANT]": "info",
	"[!WARNING]":   "warning",
	"[!CAUTION]":   "danger",
}

// parseAlert lee una cita de un documento que empieza con la línea [!NOTE] (o
// uno de los otros cuatro tipos) como el bloque ::: que le corresponde. body
// son sus líneas sin el ">". Devuelve nil si no es un aviso, o si su cuerpo no
// cabe en el bloque (trae su propio "---" o ":::", o un comentario sin cerrar):
// entonces es una cita.
func parseAlert(ctx *ParseContext, startIndex int, body []string) *ParseResult {
	if !ctx.DocumentMarkdown {
		return nil
	}
	first := 0
	for first < len(body)-1 && strings.TrimSpace(body[first]) == "" {
		first++
	}
	kind, ok := alertBlocks[strings.ToUpper(strings.TrimSpace(body[first]))]
	if !ok || strings.TrimSpace(strings.Join(body[first+1:], "")) == "" {
		return nil
	}
	inner := ctx.nested()
	inner.Lines = append(append([]string{":::" + kind}, body[first+1:]...), ":::")
	comments := &htmlcomment.Index{}
	for i, line := range inner.Lines {
		if _, closed := comments.Block(inner.Lines, i); !closed && htmlcomment.Opens(strings.TrimSpace(line)) && !strings.Contains(line, "-->") {
			return nil
		}
	}
	inner.LineOffset += startIndex + first
	inner.FenceIndex, inner.CommentIndex = nil, nil
	result := (&SpecialBlockParser{}).Parse(inner, 0)
	block, ok := result.Element.(*ast.SpecialBlockElement)
	if !ok || result.Unclosed || result.ConsumedLines != len(inner.Lines) {
		return nil
	}
	block.Position = ctx.Position(startIndex)
	// Las líneas en blanco del principio y del final no son del aviso.
	block.Content = strings.Trim(block.Content, "\n")
	result.ConsumedLines = len(body)
	return result
}

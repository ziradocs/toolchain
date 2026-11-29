// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/renderer"
)

// ImageParser maneja elementos de imagen
type ImageParser struct{}

// CanParse determina si una línea es el inicio de una imagen
func (p *ImageParser) CanParse(line string, mode string) bool {
	trimmed := strings.TrimSpace(line)

	// Strict mode: IMAGE keyword
	if mode == "strict" && strings.HasPrefix(trimmed, "IMAGE ") {
		return true
	}

	// Flex mode: Markdown image syntax. Solo cuando la línea entera es UNA
	// imagen (más sus atributos {...}): una línea con dos imágenes, texto
	// después o un destino que no es válido en CommonMark
	// (`![a](foto.png otra)`) es un párrafo, y el renderer inline decide qué
	// es imagen. Antes se tomaba como imagen de bloque y lo que seguía al
	// primer ")" se perdía.
	if mode == "flex" && IsMarkdownImageLine(trimmed) {
		return true
	}

	return false
}

// Parse parsea una imagen desde las líneas proporcionadas
func (p *ImageParser) Parse(ctx *ParseContext, startIndex int) *ParseResult {
	if startIndex >= len(ctx.Lines) {
		return &ParseResult{
			Element:       nil,
			ConsumedLines: 0,
			Error:         nil,
		}
	}

	pos := ctx.Position(startIndex)
	line := strings.TrimSpace(ctx.Lines[startIndex])
	consumed := 1

	var source, alt, title, caption, label, fit, focus, declaredContext string
	var bleed, spacedDiag bool
	var strictDiags []diagnostics.Diagnostic

	if ctx.Mode == "strict" {
		// Parse strict mode IMAGE syntax
		source, alt, title, caption, label, fit, focus, declaredContext, bleed, consumed, strictDiags = p.parseStrictImage(ctx, startIndex)
	} else {
		// Parse flex mode Markdown syntax
		source, alt, title, fit, focus, bleed, _ = p.parseMarkdownImage(line)
		if spacedMarkdownImage(line) {
			spacedDiag = true
		}
	}

	// Detectar contexto automáticamente, salvo que la fuente strict lo declare
	// con `context:` (ver declaredImageContext).
	context := p.detectImageContext(ctx, startIndex)
	diags := strictDiags
	if spacedDiag {
		diags = append(diags, diagnostics.NewWarning(
			fmt.Sprintf("Image destination %q has spaces outside <...>; it still works, but other Markdown tools do not read it as an image: write %s or use %%20", source, renderer.SpacedDestinationSuggestion(source)),
			pos, "image-parser").WithRuleID("LINK001"))
	}
	if declaredContext != "" {
		if declared, ok := declaredImageContext(declaredContext); ok {
			context = declared
		} else {
			diags = append(diags, diagnostics.NewWarning(
				fmt.Sprintf("invalid image context %q; expected title, hero, gallery, content or standalone", declaredContext),
				pos, "image-parser").WithRuleID("IMG003"))
		}
	}

	// Crear elemento con contexto
	element := ast.NewImageElementWithContext(pos, source, alt, context)
	element.Caption = caption
	element.Title = title
	element.Label = label
	element.Fit = fit
	element.Focus = focus
	element.Bleed = bleed

	if err := validateImageFrame(fit, focus); err != nil {
		diags = append(diags, diagnostics.NewWarning(err.Error(), pos, "image-parser").WithRuleID("IMG002"))
		// Un valor inválido nunca llega a un renderer como estilo.
		element.Fit, element.Focus = "", ""
	}

	return &ParseResult{
		Element:       element,
		ConsumedLines: consumed,
		Error:         nil,
		Diagnostics:   diags,
	}
}

// declaredImageContext valida el valor de `context:` en un IMAGE strict.
//
// Context se infiere de la posición de la imagen en el texto, y esa inferencia
// no es la misma en los dos dialectos: una portada flex se lee como "title" y
// la misma portada escrita en strict, sin los separadores `---` ni el `# `,
// como "content". Declararlo permite que `fmt` conserve el valor que el AST
// ya traía en vez de dejar que se vuelva a inferir. No está pensado para que
// lo escriban los autores: el campo sigue siendo metadata histórica.
func declaredImageContext(value string) (ast.ImageContext, bool) {
	switch c := ast.ImageContext(value); c {
	case ast.ImageContextTitle, ast.ImageContextHero, ast.ImageContextGallery,
		ast.ImageContextContent, ast.ImageContextStandalone:
		return c, true
	}
	return "", false
}

// detectImageContext determina el contexto de una imagen basado en su posición y entorno
func (p *ImageParser) detectImageContext(ctx *ParseContext, startIndex int) ast.ImageContext {
	// Contar líneas no vacías desde el inicio del slide hasta esta imagen
	nonEmptyLines := 0
	slideStart := p.findSlideStart(ctx, startIndex)

	for i := slideStart; i < startIndex; i++ {
		if strings.TrimSpace(ctx.Lines[i]) != "" {
			nonEmptyLines++
		}
	}

	// Imagen en galería (múltiples imágenes consecutivas) - PRIORIDAD ALTA
	if p.hasMultipleImagesNearby(ctx, startIndex) {
		return ast.ImageContextGallery
	}

	// Detectar si estamos en un slide de título principal
	if p.isTitleSlide(ctx, slideStart) {
		return ast.ImageContextTitle
	}

	// Imagen de hero (primeras líneas del slide, típicamente para slides de contenido)
	if nonEmptyLines <= 2 {
		return ast.ImageContextHero
	}

	// Imagen con caption (texto descriptivo después)
	if p.hasTextAfter(ctx, startIndex) {
		return ast.ImageContextContent
	}

	return ast.ImageContextStandalone
}

// findSlideStart encuentra el inicio del slide actual
func (p *ImageParser) findSlideStart(ctx *ParseContext, currentIndex int) int {
	// Buscar hacia atrás hasta encontrar un separador de slide (---) o el inicio del archivo
	for i := currentIndex - 1; i >= 0; i-- {
		line := strings.TrimSpace(ctx.Lines[i])
		if line == "---" {
			return i + 1 // Línea después del separador
		}
	}
	return 0 // Inicio del archivo
}

// isTitleSlide detecta si el slide actual es un slide de título principal
func (p *ImageParser) isTitleSlide(ctx *ParseContext, slideStart int) bool {
	// Buscar patrones típicos de slides de título:
	// 1. Encabezado H1 seguido de H2
	// 2. Es el primer slide después del frontmatter
	// 3. Contiene principalmente título y subtítulo

	foundH1 := false
	foundH2 := false
	contentLines := 0

	// Examinar las primeras líneas del slide
	for i := slideStart; i < len(ctx.Lines) && i < slideStart+10; i++ {
		line := strings.TrimSpace(ctx.Lines[i])

		// Salir si encontramos el siguiente slide
		if line == "---" {
			break
		}

		// Ignorar líneas vacías
		if line == "" {
			continue
		}

		contentLines++

		// Detectar encabezados
		if strings.HasPrefix(line, "# ") && !foundH1 {
			foundH1 = true
		} else if strings.HasPrefix(line, "## ") && foundH1 && !foundH2 {
			foundH2 = true
		}

		// Si tenemos H1 + H2 y pocas líneas de contenido, es probablemente un slide de título
		if foundH1 && foundH2 && contentLines <= 6 {
			return true
		}
	}

	// También considerar si es el primer slide (después del frontmatter)
	isFirstSlide := slideStart == 0 || p.isAfterFrontmatter(ctx, slideStart)

	return foundH1 && isFirstSlide
}

// isAfterFrontmatter verifica si el slide está inmediatamente después del frontmatter
func (p *ImageParser) isAfterFrontmatter(ctx *ParseContext, slideStart int) bool {
	// Buscar hacia atrás para ver si hay frontmatter antes de este slide
	frontmatterEnd := -1

	for i := 0; i < slideStart; i++ {
		line := strings.TrimSpace(ctx.Lines[i])
		if line == "---" {
			frontmatterEnd = i
			break
		}
	}

	// Si encontramos frontmatter y este es el primer slide después
	if frontmatterEnd >= 0 {
		// Verificar que no haya otros slides entre el frontmatter y este slide
		for i := frontmatterEnd + 1; i < slideStart; i++ {
			line := strings.TrimSpace(ctx.Lines[i])
			if line == "---" {
				return false // Hay otro slide en el medio
			}
		}
		return true
	}

	return false
}

// hasMultipleImagesNearby detecta si hay múltiples imágenes consecutivas (galería)
func (p *ImageParser) hasMultipleImagesNearby(ctx *ParseContext, startIndex int) bool {
	imageCount := 0

	// Buscar imágenes en un rango más amplio: ±5 líneas
	start := max(0, startIndex-5)
	end := min(len(ctx.Lines), startIndex+6)

	for i := start; i < end; i++ {
		line := strings.TrimSpace(ctx.Lines[i])
		// Detectar sintaxis de imagen Markdown
		if strings.HasPrefix(line, "![") && strings.Contains(line, "](") {
			imageCount++
		}
		// Detectar sintaxis de imagen Strict
		if strings.HasPrefix(line, "IMAGE ") {
			imageCount++
		}
	}

	return imageCount >= 2 // Al menos 2 imágenes = galería
}

// hasTextAfter detecta si hay texto descriptivo después de la imagen
func (p *ImageParser) hasTextAfter(ctx *ParseContext, startIndex int) bool {
	// Buscar en las siguientes 2-3 líneas
	for i := startIndex + 1; i < min(len(ctx.Lines), startIndex+4); i++ {
		line := strings.TrimSpace(ctx.Lines[i])

		// Ignorar líneas vacías
		if line == "" {
			continue
		}

		// Si encuentra otra imagen o elemento especial, no es texto descriptivo
		if strings.HasPrefix(line, "![") || strings.HasPrefix(line, "```") ||
			strings.HasPrefix(line, ":::") || strings.HasPrefix(line, "---") {
			return false
		}

		// Si encuentra texto normal (no es encabezado ni lista), es contenido descriptivo
		if !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "-") &&
			!strings.HasPrefix(line, "*") && !strings.HasPrefix(line, "1.") {
			return true
		}
	}

	return false
}

// strictElementKeywords son las palabras clave que abren un nuevo elemento en
// modo strict (mismo conjunto que despacha parser/strict.go). Se usan para
// detener el bucle de continuación de caption/label de una IMAGE.
var strictElementKeywords = []string{
	"TEXT", "POINTS", "CODE", "IMAGE", "TABLE", "QUOTE",
	"CHECKLIST", "MERMAID", "PLANTUML", "CHART", "MAP", "MATH",
}

// startsNewStrictElement reporta si trimmed (una línea ya sin espacios al
// inicio) abre un nuevo elemento en modo strict: sea por palabra clave
// (IMAGE, TEXT, …) o por marcador simbólico —@ directiva, ::: bloque especial,
// << diagrama/chart/map/math, | tabla Markdown—. Las líneas legítimas de
// continuación (caption:/label:) no empiezan con ninguno, así que devuelven
// false y siguen consumiéndose como propiedades de la imagen.
func startsNewStrictElement(trimmed string) bool {
	if trimmed == "" {
		return false
	}
	if trimmed == "SECTION" || strings.HasPrefix(trimmed, "SECTION ") {
		return true
	}
	switch trimmed[0] {
	case '@', '|':
		return true
	case ':':
		return strings.HasPrefix(trimmed, ":::")
	case '<':
		return strings.HasPrefix(trimmed, "<<")
	}
	for _, kw := range strictElementKeywords {
		if strings.HasPrefix(trimmed, kw) {
			return true
		}
	}
	return false
}

// strictImageKeys son las propiedades que lee el cuerpo de un IMAGE strict.
const strictImageKeys = "caption:, title:, label:, fit:, focus:, context: and bleed:"

// parseStrictImage parsea la sintaxis IMAGE de strict mode
func (p *ImageParser) parseStrictImage(ctx *ParseContext, startIndex int) (string, string, string, string, string, string, string, string, bool, int, []diagnostics.Diagnostic) {
	lines := ctx.Lines
	line := strings.TrimSpace(lines[startIndex])
	consumed := 1
	var diags []diagnostics.Diagnostic

	// Parse arguments from IMAGE line: IMAGE "source" "alt"
	parts := p.parseImageArguments(line)

	// Lo que la cabecera trae de más no se lee (STRICT004): un tercer
	// argumento, o letras pegadas a la palabra clave ("IMAGEN"), que el
	// despacho por prefijo lee como IMAGE.
	if len(parts) > 0 && parts[0] != "IMAGE" && parts[0] != "IMAGE:" {
		diags = append(diags, keywordRestDiagnostic(ctx, startIndex, "IMAGE", "image-parser",
			strings.TrimPrefix(parts[0], "IMAGE"), true,
			`IMAGE takes the source and the alt text as quoted strings, as in IMAGE "photo.png" "A dog"`))
	}
	if len(parts) > 3 {
		diags = append(diags, keywordRestDiagnostic(ctx, startIndex, "IMAGE", "image-parser",
			strings.Join(parts[3:], " "), false,
			`IMAGE takes only the source and the alt text on its line; the caption goes below it as caption: "…"`))
	}

	source := ""
	alt := ""
	caption := ""
	title := ""
	label := ""
	fit := ""
	focus := ""
	declaredContext := ""
	bleed := false

	if len(parts) >= 2 {
		source = parts[1]
	}
	if len(parts) >= 3 {
		alt = parts[2]
	}
	// Una propiedad repetida pisa a la anterior; la anterior se avisa
	// (IMG005).
	repeated := newRepeatedKeys(ctx, ImageLineRuleID, "image-parser", "IMAGE")
	// Look for additional properties (like caption) in indented lines
	expectedIndent := -1 // Auto-detect indentation level
	for i := startIndex + 1; i < len(lines); i++ {
		line := lines[i]
		currentIndent := CalculateIndentLevel(line)
		trimmed := strings.TrimSpace(line)

		// Skip empty lines
		if trimmed == "" {
			consumed++
			continue
		}

		// El SLIDE o SECTION siguiente (ctx.IsBlockBoundary) termina la
		// imagen en cualquiera de sus formas, como el de columna 0.
		if ctx.Mode == "strict" && ctx.IsBlockBoundary(line) {
			break
		}

		// Detener el bucle si esta línea abre un nuevo elemento strict (otra
		// IMAGE, TEXT, POINTS, <<chart>>, ::: bloque, etc.). Sin esto, el
		// bucle de continuación de caption/label se tragaba silenciosamente
		// los elementos hermanos al mismo nivel de indentación —p. ej. tres
		// IMAGE consecutivas en un slide colapsaban a una sola.
		if startsNewStrictElement(trimmed) {
			break
		}

		// Auto-detect expected indentation from first non-empty line
		if expectedIndent == -1 && currentIndent > 0 {
			expectedIndent = currentIndent
		}

		// If we haven't detected indentation yet and line has no indentation, break
		if expectedIndent == -1 && currentIndent == 0 {
			break
		}

		// Check if this line should be part of the image block
		if expectedIndent > 0 && currentIndent < expectedIndent {
			break
		}
		if key, _, _ := strings.Cut(trimmed, ":"); !strings.Contains(trimmed, ":") || strings.TrimSpace(key) == "" {
			// Sin "clave:" la línea no es ninguna propiedad (IMG005).
			diags = append(diags, ignoredLineWarning(ctx, i, ImageLineRuleID, "image-parser",
				"This line of the IMAGE is not a property and was ignored: %q. IMAGE reads %s; the alt text is the second quoted string on the IMAGE line.",
				trimmed, strictImageKeys))
		}
		if key, _, _ := strings.Cut(trimmed, ":"); strings.Contains(trimmed, ":") && strings.TrimSpace(key) != "" {
			propParts := strings.SplitN(trimmed, ":", 2)
			if len(propParts) == 2 {
				key := strings.TrimSpace(propParts[0])
				value := strings.Trim(strings.TrimSpace(propParts[1]), "\"")

				switch key {
				case "caption":
					caption = value
					repeated.read(key, i, i)
				case "title":
					// El título del destino Markdown (image-title-v1), para
					// que fmt strict conserve el de una imagen flex.
					title = value
					repeated.read(key, i, i)
				case "label":
					// issue #239: identificador de referencia cruzada (p. ej. "fig:arquitectura").
					label = value
					repeated.read(key, i, i)
				case "fit":
					fit = value
					repeated.read(key, i, i)
				case "focus":
					focus = value
					repeated.read(key, i, i)
				case "context":
					declaredContext = value
					repeated.read(key, i, i)
				case "bleed":
					parsed, err := strconv.ParseBool(value)
					if err == nil {
						bleed = parsed
						repeated.read(key, i, i)
					} else {
						diags = append(diags, ignoredLineWarning(ctx, i, ImageLineRuleID, "image-parser",
							"The bleed: value of this IMAGE is not true or false and was ignored: %q.", trimmed))
					}
				case "alt", "src", "source":
					// El texto alternativo y la fuente no son propiedades: van
					// entrecomillados en la línea IMAGE.
					diags = append(diags, ignoredLineWarning(ctx, i, ImageLineRuleID, "image-parser",
						"IMAGE has no %s: property, so this line was ignored: %q. Write the source and the alt text as quoted strings on the IMAGE line, as in IMAGE \"photo.png\" \"A dog\".",
						key, trimmed))
				default:
					diags = append(diags, ignoredLineWarning(ctx, i, ImageLineRuleID, "image-parser",
						"IMAGE has no %s: property, so this line was ignored: %q. IMAGE reads %s.",
						key, trimmed, strictImageKeys))
				}
			}
		}
		consumed++
	}

	diags = append(diags, repeated.diags...)
	return source, alt, title, caption, label, fit, focus, declaredContext, bleed, consumed, diags
}

// spacedMarkdownImage dice si el destino de la imagen de bloque line se leyó
// con la regla de compatibilidad (ruta suelta con espacios, ver
// renderer.ScanLinkDestination).
func spacedMarkdownImage(line string) bool {
	altEnd := strings.Index(line, "](")
	if !strings.HasPrefix(line, "![") || altEnd < 0 {
		return false
	}
	d, ok := renderer.ParseLinkDestination(line[altEnd+2:])
	return ok && d.Spaced
}

// IsMarkdownImageLine dice si line (sin espacios alrededor) es exactamente
// una imagen Markdown ![alt](destino), opcionalmente seguida de sus atributos
// {fit=... focus=... bleed=...}: la forma de una imagen de bloque.
func IsMarkdownImageLine(line string) bool {
	if !strings.HasPrefix(line, "![") || !strings.Contains(line, "](") {
		return false
	}
	_, _, _, _, _, _, ok := (&ImageParser{}).parseMarkdownImage(line)
	return ok
}

// parseMarkdownImage parsea la sintaxis ![alt](destino "título"){attrs} de
// Markdown. ok es false cuando la línea no es exactamente una imagen.
func (p *ImageParser) parseMarkdownImage(line string) (source, alt, title, fit, focus string, bleed, ok bool) {
	if !strings.HasPrefix(line, "![") {
		return
	}

	// Find the closing ]
	altEnd := strings.Index(line, "](")
	if altEnd == -1 {
		return
	}

	alt = line[2:altEnd] // Extract alt text (skip ![)

	// El destino lo lee el mismo escáner que las imágenes y enlaces inline
	// (CommonMark): paréntesis balanceados, <...> para rutas con espacios y
	// un título opcional, que no es parte de la ruta.
	srcStart := altEnd + 2
	d, valid := renderer.ParseLinkDestination(line[srcStart:])
	if !valid {
		return "", alt, "", "", "", false, false
	}
	source, title, consumed := d.Dest, d.Title, d.Consumed

	rest := strings.TrimSpace(line[srcStart+consumed:])
	if rest == "" {
		return source, alt, title, "", "", false, true
	}
	if !strings.HasPrefix(rest, "{") || !strings.HasSuffix(rest, "}") || strings.Count(rest, "{") != 1 {
		return "", alt, "", "", "", false, false
	}
	for _, match := range imageAttributePattern.FindAllStringSubmatch(rest[1:len(rest)-1], -1) {
		key := match[1]
		value := strings.Trim(match[2], "\"")
		switch key {
		case "fit":
			fit = value
		case "focus":
			focus = value
		case "bleed":
			bleed, _ = strconv.ParseBool(value)
		}
	}

	return source, alt, title, fit, focus, bleed, true
}

var imageAttributePattern = regexp.MustCompile(`([a-zA-Z]+)=("[^"]*"|[^\s}]+)`)

func validateImageFrame(fit, focus string) error {
	if fit != "" && fit != "cover" && fit != "contain" {
		return fmt.Errorf("invalid image fit %q; expected cover or contain", fit)
	}
	if focus == "" {
		return nil
	}
	if fit != "cover" {
		return fmt.Errorf("image focus requires fit: cover")
	}
	parts := strings.Fields(focus)
	if len(parts) != 2 {
		return fmt.Errorf("invalid image focus %q; expected two percentages", focus)
	}
	for _, part := range parts {
		if !strings.HasSuffix(part, "%") {
			return fmt.Errorf("invalid image focus %q; expected percentages", focus)
		}
		value, err := strconv.ParseFloat(strings.TrimSuffix(part, "%"), 64)
		if err != nil || value < 0 || value > 100 {
			return fmt.Errorf("invalid image focus %q; percentages must be between 0%% and 100%%", focus)
		}
	}
	return nil
}

// parseImageArguments parses arguments from an IMAGE line (handles quoted strings)
func (p *ImageParser) parseImageArguments(line string) []string {
	var parts []string
	var current strings.Builder
	inQuotes := false
	escaped := false

	for _, char := range line {
		if escaped {
			current.WriteRune(char)
			escaped = false
			continue
		}

		if char == '\\' {
			escaped = true
			continue
		}

		if char == '"' {
			if inQuotes {
				// End of quoted string
				parts = append(parts, current.String())
				current.Reset()
				inQuotes = false
			} else {
				// Start of quoted string
				inQuotes = true
			}
			continue
		}

		if inQuotes {
			current.WriteRune(char)
		} else if char == ' ' {
			// Separator outside quotes
			if current.Len() > 0 {
				parts = append(parts, current.String())
				current.Reset()
			}
		} else {
			current.WriteRune(char)
		}
	}

	// Add last token if exists
	if current.Len() > 0 {
		parts = append(parts, current.String())
	}

	return parts
}

// Función helper para min/max (Go < 1.21 compatibility)
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

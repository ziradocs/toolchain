// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package enhancement

import (
	"regexp"
	"sort"
	"strings"

	"go.ziradocs.com/core/v2/internal/normalize/normalizer/base"
)

// mermaidCodeBlockPattern se compila una sola vez a nivel de paquete en vez
// de en cada llamada a Apply (ver docs/SECURITY_AUDIT_2026-07.md, BA-9).
var mermaidCodeBlockPattern = regexp.MustCompile(`(?s)` + "`" + `{3}mermaid\s*\n(.*?)\n` + "`" + `{3}`)

// MermaidRule convierte bloques de código Mermaid de formato markdown (```mermaid) al formato SlideLang (<<mermaid>>)
//
// Un bloque que empieza o sigue en una fórmula en bloque se queda como se
// escribió (#571): en un $$, un "```mermaid" es de la fórmula.
type MermaidRule struct {
	base.MathSource
}

// NewMermaidRule crea una nueva instancia de la regla
func NewMermaidRule() *MermaidRule {
	return &MermaidRule{}
}

func (r *MermaidRule) Apply(content string) (string, error) {
	// Buscar todas las coincidencias de bloques mermaid de markdown
	// (```mermaid\n[contenido]\n```)
	matches := mermaidCodeBlockPattern.FindAllStringSubmatch(content, -1)
	if len(matches) == 0 {
		return content, nil
	}
	if spans := r.blocksInFormulas(content); spans != nil {
		return r.applyOutsideFormulas(content, spans), nil
	}

	result := content

	// Procesar cada bloque mermaid encontrado (en orden inverso para mantener índices)
	for i := len(matches) - 1; i >= 0; i-- {
		match := matches[i]
		if len(match) >= 2 {
			fullMatch := match[0]      // Todo el bloque ```mermaid...```
			mermaidContent := match[1] // Solo el contenido interno

			// Limpiar y formatear el contenido mermaid
			cleanContent := r.cleanMermaidContent(mermaidContent)

			// Crear el bloque en formato SlideLang
			slideLangBlock := "<<mermaid>>"
			if strings.TrimSpace(cleanContent) != "" {
				slideLangBlock += "\n" + cleanContent
			}

			// Reemplazar en el contenido
			result = strings.Replace(result, fullMatch, slideLangBlock, 1)
		}
	}

	return result, nil
}

// blocksInFormulas da, para cada bloque ```mermaid de content, si alguna de
// sus líneas es de una fórmula, o nil si ninguno lo es.
func (r *MermaidRule) blocksInFormulas(content string) []bool {
	lines := strings.Split(content, "\n")
	math := r.FormulaMarks(lines)
	if !base.AnyMarked(math) {
		return nil
	}
	starts := make([]int, len(lines)) // el byte donde empieza cada línea
	for i, off := 1, 0; i < len(lines); i++ {
		off += len(lines[i-1]) + 1
		starts[i] = off
	}
	lineAt := func(off int) int {
		return sort.Search(len(starts), func(i int) bool { return starts[i] > off }) - 1
	}
	var out []bool
	inFormula := false
	for _, m := range mermaidCodeBlockPattern.FindAllStringIndex(content, -1) {
		marked := base.FirstMarked(math, lineAt(m[0]), lineAt(m[1]-1)+1) >= 0
		inFormula = inFormula || marked
		out = append(out, marked)
	}
	if !inFormula {
		return nil
	}
	return out
}

// applyOutsideFormulas es Apply cuando algún bloque es de una fórmula: los
// demás se convierten igual, en su lugar.
func (r *MermaidRule) applyOutsideFormulas(content string, inFormula []bool) string {
	var b strings.Builder
	last := 0
	for k, m := range mermaidCodeBlockPattern.FindAllStringSubmatchIndex(content, -1) {
		if inFormula[k] {
			continue
		}
		slideLangBlock := "<<mermaid>>"
		if cleanContent := r.cleanMermaidContent(content[m[2]:m[3]]); strings.TrimSpace(cleanContent) != "" {
			slideLangBlock += "\n" + cleanContent
		}
		b.WriteString(content[last:m[0]])
		b.WriteString(slideLangBlock)
		last = m[1]
	}
	b.WriteString(content[last:])
	return b.String()
}

// cleanMermaidContent limpia y formatea correctamente el contenido mermaid
func (r *MermaidRule) cleanMermaidContent(content string) string {
	// Si está vacío o solo espacios, retornar vacío
	if strings.TrimSpace(content) == "" {
		return ""
	}

	lines := strings.Split(content, "\n")
	var cleanLines []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			// Cada línea con contenido debe tener exactamente 2 espacios de indentación
			cleanLines = append(cleanLines, "  "+trimmed)
		} else if len(cleanLines) > 0 {
			// Preservar líneas vacías que separan secciones del diagrama
			cleanLines = append(cleanLines, "")
		}
	}

	// Eliminar líneas vacías al final
	for len(cleanLines) > 0 && strings.TrimSpace(cleanLines[len(cleanLines)-1]) == "" {
		cleanLines = cleanLines[:len(cleanLines)-1]
	}

	return strings.Join(cleanLines, "\n")
}

func (r *MermaidRule) Description() string {
	return "Convierte bloques de código Mermaid de formato markdown (```mermaid) al formato SlideLang (<<mermaid>>)"
}

func (r *MermaidRule) Priority() int {
	return 4 // Prioridad 4 - Mejoras de formato específicas
}

func (r *MermaidRule) Category() base.RuleCategory {
	return base.CategoryEnhancement
}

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
// mermaidCodeBlockPattern es un bloque ```mermaid: la apertura, el cuerpo (grupo
// 1) y la cerca que lo cierra al principio de una línea. El cuerpo es opcional
// y perezoso (`??`): una cerca vacía, ```mermaid y ``` en la línea siguiente,
// cierra ahí. Antes el cuerpo exigía su propio salto de línea antes del
// cierre, así que una cerca vacía no cerraba en su ``` y el bloque llegaba
// hasta la siguiente línea que empezara con ``` del documento, tragándose el
// texto, los encabezados y las cercas de en medio (y fmt escribía otra cosa
// en la segunda pasada).
var mermaidCodeBlockPattern = regexp.MustCompile(`(?s)` + "`" + `{3}mermaid\s*\n(?:(.*?)\n)??` + "`" + `{3}`)

// mermaidBlocks son los bloques ```mermaid de content que la regla convierte,
// como FindAllStringSubmatchIndex (el grupo 1 en -1 si la cerca está vacía).
// Deja fuera un match pegado a otro backtick: es una cerca de cuatro o más
// (````mermaid, o un cierre ````), que el patrón leería desde su segundo
// backtick o hasta la mitad de su cierre, dejando un backtick suelto de cada
// lado; esas las lee el parser, que cierra en ``` o ````.
func mermaidBlocks(content string) [][]int {
	var out [][]int
	for _, m := range mermaidCodeBlockPattern.FindAllStringSubmatchIndex(content, -1) {
		if m[0] > 0 && content[m[0]-1] == '`' || m[1] < len(content) && content[m[1]] == '`' {
			continue
		}
		out = append(out, m)
	}
	return out
}

// mermaidBody es el cuerpo del bloque m de content: "" en una cerca vacía.
func mermaidBody(content string, m []int) string {
	if m[2] < 0 {
		return ""
	}
	return content[m[2]:m[3]]
}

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
	matches := mermaidBlocks(content)
	if len(matches) == 0 {
		return content, nil
	}
	// Cada bloque se reemplaza en su lugar, por posición. Antes se
	// reemplazaba la primera aparición de su texto, que podía ser otra: el
	// "```mermaid\n```" de una cerca vacía también está dentro de una
	// ````mermaid vacía de más arriba.
	return r.replaceBlocks(content, matches, r.blocksInFormulas(content, matches)), nil
}

// blocksInFormulas da, para cada bloque ```mermaid de content, si alguna de
// sus líneas es de una fórmula, o nil si ninguno lo es.
func (r *MermaidRule) blocksInFormulas(content string, blocks [][]int) []bool {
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
	for _, m := range blocks {
		marked := base.FirstMarked(math, lineAt(m[0]), lineAt(m[1]-1)+1) >= 0
		inFormula = inFormula || marked
		out = append(out, marked)
	}
	if !inFormula {
		return nil
	}
	return out
}

// replaceBlocks convierte cada bloque de blocks en su lugar, salvo los que
// inFormula marca (un bloque de una fórmula se queda como se escribió; nil
// si ninguno lo es).
func (r *MermaidRule) replaceBlocks(content string, blocks [][]int, inFormula []bool) string {
	var b strings.Builder
	last := 0
	for k, m := range blocks {
		if inFormula != nil && inFormula[k] {
			continue
		}
		slideLangBlock := "<<mermaid>>"
		if cleanContent := r.cleanMermaidContent(mermaidBody(content, m)); strings.TrimSpace(cleanContent) != "" {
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

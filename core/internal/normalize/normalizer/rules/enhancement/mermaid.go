// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package enhancement

import (
	"strings"

	"go.ziradocs.com/core/v2/internal/fence"
	"go.ziradocs.com/core/v2/internal/normalize/normalizer/base"
)

// MermaidRule convierte bloques de código Mermaid de formato markdown
// (```mermaid) al formato SlideLang (<<mermaid>> … <<end>>).
//
// Lee las cercas con la regla del parser (internal/fence), de arriba abajo:
// convierte una cerca que el parser lee como mermaid (```mermaid, ````mermaid,
// ~~~mermaid: el info string empieza con "mermaid") y que cierra, y no toca
// nada dentro de otra cerca de código (un ```mermaid dentro de una
// ````markdown es parte de ese código) ni en una fórmula en bloque (#571: en
// un $$, un "```mermaid" es de la fórmula). Todas se convierten igual: si una
// quedara para el parser, conservaría su sangría y fmt, al escribirla como
// <<mermaid>>, la vería recortada en la segunda pasada. El bloque convertido
// cierra con <<end>>: sin él, el cuerpo del <<mermaid>> terminaba por
// sangría, y un párrafo que lo seguía con algo como "A-->B" quedaba dentro del
// diagrama.
//
// Antes buscaba los bloques con un regex sobre todo el texto: entraba en
// las cercas de código, en las fórmulas que FormulaLines no marcaba después
// de una cerca de cuatro, y quitaba la línea de cierre.
type MermaidRule struct {
	base.MathSource
}

// NewMermaidRule crea una nueva instancia de la regla
func NewMermaidRule() *MermaidRule {
	return &MermaidRule{}
}

func (r *MermaidRule) Apply(content string) (string, error) {
	if !strings.Contains(content, "mermaid") {
		return content, nil
	}
	lines := strings.Split(content, "\n")
	math := r.FormulaMarks(lines)
	if !base.AnyMarked(math) {
		math = nil
	}
	inFormula := func(from, to int) bool {
		return math != nil && base.FirstMarked(math, from, to+1) >= 0
	}
	ix := fence.NewIndex()
	var out []string
	changed := false
	// Los bloques ::: abiertos, para saber si una línea está en una columna
	// cruda de grid (::: column sin typed), cuyo cuerpo el parser no lee como
	// elementos: ahí un <<end>> sería texto de la columna y fmt --strict no lo
	// podría escribir, así que el bloque convertido va sin él, como antes.
	var blocks []bool // true: una columna cruda
	for i := 0; i < len(lines); i++ {
		if t := strings.TrimSpace(lines[i]); strings.HasPrefix(t, ":::") && !inFormula(i, i) {
			if t == ":::" || t == "::::" {
				if len(blocks) > 0 {
					blocks = blocks[:len(blocks)-1]
				}
			} else if !strings.HasSuffix(t, ":::") || len(t) == 3 {
				kind := strings.TrimSpace(strings.TrimLeft(t, ":"))
				blocks = append(blocks, kind == "column")
			}
			out = append(out, lines[i])
			continue
		}
		rawColumn := len(blocks) > 0 && blocks[len(blocks)-1]
		// El cuerpo de un <<mermaid>> es del diagrama: hasta su <<end>> o
		// hasta la primera línea con texto sangrada como la etiqueta o menos,
		// como lo lee el parser. Un ```mermaid ahí adentro (de una cerca
		// ~~~mermaid sin cierre que fmt escribió como <<mermaid>>) no se
		// convierte.
		if end := tagMermaidEnd(lines, i); end > i {
			out = append(out, lines[i:end+1]...)
			i = end
			continue
		}
		// Una línea de una fórmula no abre una cerca: es de la fórmula.
		f, ok := ix.At(lines, i)
		if !ok || inFormula(i, i) {
			out = append(out, lines[i])
			continue
		}
		end, closed, _ := ix.End(lines, i, f)
		if strings.HasPrefix(f.Info, "mermaid") && closed && !inFormula(i, end) {
			indent := lines[i][:len(lines[i])-len(strings.TrimLeft(lines[i], " \t"))]
			out = append(out, indent+"<<mermaid>>")
			if clean := r.cleanMermaidContent(strings.Join(lines[i+1:end], "\n")); strings.TrimSpace(clean) != "" {
				out = append(out, strings.Split(clean, "\n")...)
			}
			if !rawColumn {
				out = append(out, indent+"<<end>>")
			}
			changed = true
		} else {
			out = append(out, lines[i:end+1]...)
		}
		i = end
	}
	if !changed {
		return content, nil
	}
	return strings.Join(out, "\n"), nil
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

// tagMermaidEnd es la última línea del <<mermaid>> que abre en lines[i], o i
// si lines[i] no abre uno o no tiene cuerpo sangrado: su <<end>>, o la última
// línea antes de la primera con texto sangrada como la etiqueta o menos.
func tagMermaidEnd(lines []string, i int) int {
	t := strings.TrimSpace(lines[i])
	if !strings.HasPrefix(t, "<<mermaid") || !strings.HasSuffix(t, ">>") {
		return i
	}
	indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " \t"))
	end := i
	for j := i + 1; j < len(lines); j++ {
		tj := strings.TrimSpace(lines[j])
		if tj == "<<end>>" {
			return j
		}
		if tj == "" {
			continue
		}
		if len(lines[j])-len(strings.TrimLeft(lines[j], " \t")) <= indent {
			break
		}
		end = j
	}
	return end
}

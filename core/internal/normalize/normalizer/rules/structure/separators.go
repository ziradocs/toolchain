// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package structure

import (
	"strings"

	"go.ziradocs.com/core/v2/internal/elements"
	"go.ziradocs.com/core/v2/internal/normalize/normalizer/base"
)

// SeparatorsRule normaliza separadores Markdown y maneja estructura de slides
type SeparatorsRule struct {
	base.MathSource
	dialect base.Dialect
}

// SetDialect dice si se normaliza una presentación o un documento.
func (r *SeparatorsRule) SetDialect(d base.Dialect) { r.dialect = d }

func (r *SeparatorsRule) Apply(content string) (string, error) {
	// Solo hacer normalización básica de separadores Markdown estándar. Un
	// "***" de una fórmula es de la fórmula: como "---" la terminaba (#571).
	processedLines, modified := r.RewriteSeparatorsOutsideFormulas(strings.Split(content, "\n"), func(lines []string, math func(int) bool) bool {
		modified := false
		for i, originalLine := range lines {
			trimmedLine := strings.TrimSpace(originalLine)

			// Si ya es el separador correcto, preservar la línea original
			if trimmedLine == "---" || math(i) {
				continue
			}

			// Detectar separadores horizontales de Markdown
			if r.isMarkdownSeparator(trimmedLine) {
				// Convertir a separador slidelang estándar
				lines[i] = "---"
				if r.dialect == base.DialectDocuments && strings.Trim(trimmedLine, "-") != "" {
					// "***", "___" y "- - -" no subrayan un título.
					lines[i] = elements.RuleSeparator
				}
				modified = true
			}
		}
		return modified
	})

	if modified {
		return strings.Join(processedLines, "\n"), nil
	}
	return content, nil
}

// isMarkdownSeparator detecta si una línea es un separador horizontal de Markdown
func (r *SeparatorsRule) isMarkdownSeparator(line string) bool {
	if len(line) < 3 {
		return false
	}

	firstChar := line[0]
	if firstChar != '-' && firstChar != '*' && firstChar != '_' {
		return false
	}

	count := 0
	for _, char := range line {
		if char == rune(firstChar) {
			count++
		} else if char != ' ' {
			return false
		}
	}

	return count >= 3
}

func (r *SeparatorsRule) Description() string {
	return "Normaliza separadores Markdown estándar (---, ***, ___) y maneja estructura de slides"
}

func (r *SeparatorsRule) Priority() int {
	return 2
}

func (r *SeparatorsRule) Category() base.RuleCategory {
	return base.CategoryStructure
}

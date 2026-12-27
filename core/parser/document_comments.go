// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"fmt"
	"strconv"
	"strings"

	"go.ziradocs.com/core/v2/internal/fence"
	"go.ziradocs.com/core/v2/internal/htmlcomment"
	"go.ziradocs.com/core/v2/internal/normalize"
	"go.ziradocs.com/core/v2/internal/normalize/normalizer"
	"go.ziradocs.com/core/v2/internal/normalize/normalizer/base"
	"go.ziradocs.com/core/v2/util"
)

// normalizeDocument aplica la normalización de flex a un documento. Las líneas
// de un comentario HTML no las ve ninguna regla: lo que hay en él no se lee ni
// se reescribe. bodyOffset son las líneas del frontmatter.
func normalizeDocument(content string, bodyOffset int, detection normalizer.DetectionResult, log util.Logger) (string, normalize.ProcessingReport) {
	masked, lines := maskComments(content, bodyOffset)
	out, report := normalize.ProcessWithDetection(masked, detection, base.DialectDocuments, log)
	if lines == nil || !report.WasModified {
		if !report.WasModified {
			out = content
		}
		return out, report
	}
	restored, ok := lines.restore(out)
	if !ok {
		// Una regla se llevó una línea de un comentario: se queda el texto del
		// autor.
		report.WasModified = false
		return content, report
	}
	report.WasModified = restored != content
	return restored, report
}

// commentLines son las líneas de comentario que maskComments cambió por
// marcas, en orden.
type commentLines struct {
	mark  string
	lines []string
}

// maskComments cambia cada línea de un comentario de bloque por un comentario
// de una línea que no dice nada. nil si content no tiene ninguno.
func maskComments(content string, bodyOffset int) (string, *commentLines) {
	if !strings.Contains(content, "<!--") {
		return content, nil
	}
	mark := "<!-- zira"
	for n := 0; strings.Contains(content, mark); n++ {
		mark = fmt.Sprintf("<!-- zira%d", n)
	}
	mark += "_"
	masked := &commentLines{mark: mark}
	source := strings.Split(content, "\n")
	out := append([]string(nil), source...)
	fences, comments := fence.NewIndex(), &htmlcomment.Index{}
	for i := bodyOffset; i < len(source); i++ {
		if f, ok := fences.At(source, i); ok {
			i, _, _ = fences.End(source, i, f)
			continue
		}
		end, ok := comments.Block(source, i)
		if !ok {
			continue
		}
		for ; i <= end; i++ {
			out[i] = mark + strconv.Itoa(len(masked.lines)) + " -->"
			masked.lines = append(masked.lines, source[i])
		}
		i = end
	}
	if len(masked.lines) == 0 {
		return content, nil
	}
	return strings.Join(out, "\n"), masked
}

// restore repone las líneas en text, o false si falta alguna.
func (c *commentLines) restore(text string) (string, bool) {
	lines := strings.Split(text, "\n")
	next := 0
	for i, line := range lines {
		if !strings.Contains(line, c.mark) {
			continue
		}
		if next == len(c.lines) || strings.TrimSpace(line) != c.mark+strconv.Itoa(next)+" -->" {
			return "", false
		}
		lines[i] = c.lines[next]
		next++
	}
	return strings.Join(lines, "\n"), next == len(c.lines)
}

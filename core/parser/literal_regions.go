// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"strings"

	"go.ziradocs.com/core/v2/internal/elements"
	"go.ziradocs.com/core/v2/internal/fence"
)

// Tipos de región literal que reconoce literalScanner: el cuerpo de un CODE
// strict, una cerca ``` (o ````), un :::code-group, un diagrama <<…>>, un
// bloque $$ y un @startuml.
const (
	literalCode     = "code"
	literalFence    = "fence"
	literalGroup    = "group"
	literalDiagram  = "diagram"
	literalMath     = "math"
	literalPlantUML = "plantuml"
)

// literalScanner recorre una fuente línea por línea y dice en qué región
// literal está cada una. Una región literal es contenido que el parser guarda
// tal cual —el cuerpo de un CODE, una cerca, un diagrama—, así que una línea
// dentro de ella nunca es una anotación ni una directiva. La línea que abre o
// cierra una región cuenta como parte de ella.
//
// Es el recorrido del pre-pase de anotaciones `<!-- node-id -->`
// (stripNodeIDDirectives), que corre antes de parsear y por eso no le puede
// preguntar al parser. Qué @include son código lo decide core/include sobre el
// AST del parser.
type literalScanner struct {
	// strict: la cabecera CODE se reconoce con el mismo CanParse que usa el
	// despacho strict. flexCodeHeaders mantiene, fuera de strict, la regla
	// histórica del pre-pase de node-id (una línea `CODE` o `CODE …` también
	// abre un cuerpo literal en flex).
	strict, flexCodeHeaders bool

	literal          string
	codeHeaderIndent int
	diagramIndent    int
	// groupFence: una pestaña de un :::code-group está abierta. fenceEnd es
	// la línea donde cierra la cerca abierta (de código o de una pestaña),
	// con la regla del parser (internal/fence); -1 si llega al final.
	groupFence bool
	fenceEnd   int

	lines []string
	index *fence.Index
}

func newLiteralScanner(strict, flexCodeHeaders bool) literalScanner {
	return literalScanner{strict: strict, flexCodeHeaders: flexCodeHeaders, codeHeaderIndent: -1, diagramIndent: -1, fenceEnd: -1, index: fence.NewIndex()}
}

// fenceAt dice si la línea i abre una cerca de código con la regla del parser
// (una de tildes, solo si cierra) y dónde cierra (-1: llega al final).
func (s *literalScanner) fenceAt(i int) (bool, int) {
	f, ok := s.index.At(s.lines, i)
	if !ok {
		return false, -1
	}
	end, closed, _ := s.index.End(s.lines, i, f)
	if !closed {
		return true, -1
	}
	return true, end
}

// step consume la línea i de s.lines y devuelve la región literal en la que
// está ("" si en ninguna).
func (s *literalScanner) step(i int) string {
	line := s.lines[i]
	trimmed := strings.TrimSpace(line)
	indent := len(line) - len(strings.TrimLeft(line, " \t"))
	// El cuerpo de un CODE son las líneas con más sangría que su cabecera
	// (elements.CodeParser.parseStrictCode): termina en la primera línea con
	// texto que no pasa de ella.
	if s.literal == literalCode && trimmed != "" && elements.CalculateIndentLevel(line) <= s.codeHeaderIndent {
		s.literal = ""
	}
	// Un diagrama (<<mermaid>>, <<plantuml>>, <<chart:…>>, <<map>>,
	// <<math>>) no exige <<end>>: el parser también lo cierra cuando una
	// línea vuelve a la indentación de la apertura o menos (siguiente
	// elemento, SLIDE/SECTION, encabezado de flex). El recorrido tiene que
	// cerrarlo en el mismo punto; si esperaba solo a <<end>>, el pre-pase de
	// node-id se tragaba el `<!-- node-id -->` del elemento siguiente y el
	// build fallaba con un node-id huérfano.
	if s.literal == literalDiagram && trimmed != "" && trimmed != "<<end>>" && indent <= s.diagramIndent {
		s.literal = ""
	}
	if s.literal != "" {
		current := s.literal
		switch s.literal {
		case literalFence:
			if i == s.fenceEnd {
				s.literal = ""
			}
		case literalDiagram:
			if trimmed == "<<end>>" {
				s.literal = ""
			}
		case literalMath:
			if trimmed == "$$" {
				s.literal = ""
			}
		case literalPlantUML:
			if trimmed == "@enduml" {
				s.literal = ""
			}
		case literalGroup:
			switch {
			case s.groupFence:
				if i == s.fenceEnd {
					s.groupFence = false
				}
			case trimmed == ":::":
				s.literal = ""
			default:
				if ok, end := s.fenceAt(i); ok {
					s.groupFence, s.fenceEnd = true, end
				}
			}
		}
		if s.literal != "" || current == literalFence || trimmed == "<<end>>" || trimmed == ":::" || trimmed == "$$" || trimmed == "@enduml" {
			return current
		}
	}
	if ok, end := s.fenceAt(i); ok {
		s.literal = literalFence
		s.fenceEnd = end
		return s.literal
	}
	if trimmed == "$$" {
		s.literal = literalMath
		return s.literal
	}
	if strings.HasPrefix(trimmed, "@startuml") {
		s.literal = literalPlantUML
		return s.literal
	}
	if isDiagramOpener(trimmed) {
		s.literal = literalDiagram
		s.diagramIndent = indent
		return s.literal
	}
	if strings.HasPrefix(trimmed, ":::code-group") {
		s.literal = literalGroup
		s.groupFence = false
		return s.literal
	}
	codeHeader := false
	if s.strict {
		// Match dispatch, including strings.Fields whitespace, without
		// broadening the verbatim attribute's grammar.
		codeHeader = (&elements.CodeParser{}).CanParse(trimmed, "strict")
	} else if s.flexCodeHeaders {
		codeHeader = trimmed == "CODE" || strings.HasPrefix(trimmed, "CODE ") ||
			trimmed == "CODE"+elements.CodeVerbatimMarker || strings.HasPrefix(trimmed, "CODE"+elements.CodeVerbatimMarker+" ")
	}
	if codeHeader {
		s.literal = literalCode
		s.codeHeaderIndent = elements.CalculateIndentLevel(line)
		return s.literal
	}
	return ""
}

// literalLineKinds aplica literalScanner a lines desde from: el elemento i es
// la región de la línea i ("" antes de from).
func literalLineKinds(lines []string, from int, strict, flexCodeHeaders bool) []string {
	kinds := make([]string, len(lines))
	s := newLiteralScanner(strict, flexCodeHeaders)
	s.lines = lines
	for i := from; i < len(lines); i++ {
		kinds[i] = s.step(i)
	}
	return kinds
}

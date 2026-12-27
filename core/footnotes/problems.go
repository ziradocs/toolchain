// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package footnotes

import (
	"strings"
	"unicode"

	"go.ziradocs.com/core/v2/diagnostics"
)

// ProblemKind says why a mark stays as text.
type ProblemKind int

const (
	// UndefinedReference is a reference with no definition. Only marks that
	// look like one are reported: `[^0-9]+` or `[^abc]` in a document without
	// footnotes is a pattern, not a mistake.
	UndefinedReference ProblemKind = iota
	// UnusedDefinition is a definition with no reference that counts.
	UnusedDefinition
	// DuplicateDefinition is a definition whose label is already taken.
	DuplicateDefinition
	// ReferenceInNote is a reference in the text of a definition.
	ReferenceInNote
	// UnsupportedReference is a reference in a plain text field, such as the
	// caption of an image or the author of a quote.
	UnsupportedReference
	// MisplacedDefinition is a definition outside the paragraphs of a
	// section: in a list, a table, a quote, a `:::` block or a column.
	MisplacedDefinition
)

// Problem is a mark that the document does not turn into a note.
type Problem struct {
	Kind ProblemKind
	// Label is the label as it is written.
	Label string
	// Position is where its element starts.
	Position diagnostics.Position
}

// Problems returns what the document writes as a footnote and is not one, in
// source order.
func (s *Set) Problems() []Problem {
	if s == nil {
		return nil
	}
	return s.problems
}

func (s *Set) report(kind ProblemKind, label string, pos diagnostics.Position) {
	s.problems = append(s.problems, Problem{Kind: kind, Label: label, Position: pos})
}

// looksLikeNote dice si una marca sin definición parece una nota y no una
// clase de caracteres como `[^abc]`, `[^0-9]+` o `[^\\s]`. Un número siempre lo
// parece. Un nombre, sólo si el documento ya define alguna nota y lo que sigue
// no es un cuantificador.
func looksLikeNote(m mark, text string, hasNotes bool) bool {
	if m.end < len(text) && strings.IndexByte("+*?{", text[m.end]) >= 0 {
		return false
	}
	digits := true
	for _, r := range m.label {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && r != '-' && r != '_' && r != '.' {
			return false
		}
		digits = digits && unicode.IsDigit(r)
	}
	isRange := len(m.label) == 3 && m.label[1] == '-'
	return digits || hasNotes && !isRange
}

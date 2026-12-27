// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

// Package footnotes pairs the footnote references of a document, `[^x]`, with
// their definitions, `[^x]: text`, and numbers them. The HTML renderer, the
// linter and the other generators all read the same Set, so a note has the
// same number in every output.
//
// A document has no footnote node in its AST: the parser leaves each
// definition as a paragraph of its own (a TextElement whose Content starts
// with `[^x]:`) and each reference as text. A Set says which of those make a
// note. Only a complete pair does: a reference without a definition, or a
// definition without a reference, stays in the document as text, and Problems
// reports it.
//
// A generator typically does this:
//
//	set := footnotes.Resolve(doc)
//	for each element el {
//		if set.NoteOf(el) != nil {
//			continue // drawn as a note, not in the body
//		}
//		for _, ref := range set.References(text, footnotes.Lines) {
//			// text[ref.Start:ref.End] is the mark of ref.Note
//		}
//	}
//
// The methods of a nil *Set are safe and find nothing, so a generator with
// footnotes turned off can use one.
//
// Everything here reads source text, before {{variables}} are substituted: a
// `[^1]` that comes from the value of a variable is text.
package footnotes

import (
	"sort"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/internal/footnote"
)

// Note is a definition with at least one reference.
type Note struct {
	// Number is the position of the note in the document, from 1, in the
	// order of the first reference to each note.
	Number int
	// Label is the label as the definition writes it, without `[^` and `]`.
	// It is author text: escape it before writing it to an output.
	Label string
	// Paragraphs is the text of the note, without its mark. There is at
	// least one. Each is inline Markdown, and a `[^x]` in it is text.
	Paragraphs []string
	// Element is the paragraph that defines the note.
	Element *ast.TextElement
	// References is how many references the note has.
	References int
}

// Reference is the mark of a note in a text.
type Reference struct {
	// Start and End delimit the mark, brackets included, in the text.
	Start, End int
	// Label is the label as the mark writes it. Like Note.Label, it is author
	// text.
	Label string
	// Note is the note it refers to.
	Note *Note
	// InLink says that the mark is in the text of a link.
	InLink bool
}

// Set holds the notes of a document. Build it with Resolve.
type Set struct {
	notes    []*Note
	byKey    map[string]*Note
	byDef    map[*ast.TextElement]*Note
	problems []Problem
	keys     map[string]string
}

// Resolve reads the notes of doc. It does not modify doc, and the Set does not
// follow later changes to it.
//
// Definitions count only as paragraphs of a section, not in a list, a table, a
// quote, a `:::` block or a column. When two have the same label the first one
// wins. Labels are compared without regard to case or to how an accent is
// encoded. References count in the titles of sections and callouts, headings,
// paragraphs, lists, tables, quotes, callouts and columns. They do not count
// in a definition, nor where the field is plain text: the alt and caption of
// an image, or the author and source of a quote.
func Resolve(doc *ast.AST) *Set {
	s := &Set{byKey: map[string]*Note{}, byDef: map[*ast.TextElement]*Note{}, keys: map[string]string{}}
	if doc == nil {
		return s
	}
	defined := map[string]*Note{}
	// key guarda cada etiqueta que ve; después de Resolve el Set no cambia.
	key := func(label string) string {
		k, ok := s.keys[label]
		if !ok {
			k = foldLabel(label)
			s.keys[label] = k
		}
		return k
	}
	var definitions []*Note
	for i := range doc.ContentBlocks {
		for _, el := range doc.ContentBlocks[i].Elements {
			label, paragraphs, ok := definitionOf(el)
			if !ok {
				continue
			}
			note := &Note{Label: label, Paragraphs: paragraphs, Element: el.(*ast.TextElement)}
			if defined[key(label)] != nil {
				s.report(DuplicateDefinition, label, el.GetPosition())
				continue
			}
			defined[key(label)] = note
			definitions = append(definitions, note)
		}
	}
	walk(doc, func(f field) {
		if f.role == copyField {
			return
		}
		refs, openings := scan(*f.text, f.kind)
		if f.role == definitionField {
			openings = nil // la suya
		}
		for _, m := range openings {
			s.report(MisplacedDefinition, m.label, f.pos)
		}
		for _, m := range refs {
			note := defined[key(m.label)]
			switch {
			case m.inDefinition:
				if note != nil || looksLikeNote(m, *f.text, len(defined) > 0) {
					s.report(ReferenceInNote, m.label, f.pos)
				}
			case note == nil:
				if looksLikeNote(m, *f.text, len(defined) > 0) {
					s.report(UndefinedReference, m.label, f.pos)
				}
			case f.role == plainField:
				s.report(UnsupportedReference, m.label, f.pos)
			default:
				if note.References == 0 {
					s.notes = append(s.notes, note)
					note.Number = len(s.notes)
					s.byKey[key(m.label)] = note
					s.byDef[note.Element] = note
				}
				note.References++
			}
		}
	})
	for _, note := range definitions {
		if note.References == 0 {
			s.report(UnusedDefinition, note.Label, note.Element.GetPosition())
		}
	}
	sort.SliceStable(s.problems, func(i, j int) bool {
		return s.problems[i].Position.Before(s.problems[j].Position)
	})
	return s
}

// Notes returns the notes in the order of their numbers.
func (s *Set) Notes() []*Note {
	if s == nil {
		return nil
	}
	return s.notes
}

// NoteOf returns the note that el defines, or nil. An element that defines a
// note belongs with the notes and not in the body of the document.
func (s *Set) NoteOf(el ast.Element) *Note {
	if s == nil {
		return nil
	}
	t, ok := el.(*ast.TextElement)
	if !ok {
		return nil
	}
	return s.byDef[t]
}

// References finds in text the marks that refer to a note, in order. text is
// the source of one field of the document and kind how that field reads its
// Markdown.
//
// A mark in code, in the alt text of an image or in the destination of a link
// is not a reference, and neither are `[^x](url)`, `[^x]{.danger}` or the mark
// that opens a definition or one in the text of a definition.
//
// Call it only with the fields where Resolve counts references; otherwise the
// text can mention a note that has no other reference.
func (s *Set) References(text string, kind Kind) []Reference {
	if s == nil || len(s.notes) == 0 || !strings.Contains(text, "[^") {
		return nil
	}
	marks, _ := scan(text, kind)
	var out []Reference
	for _, m := range marks {
		if note := s.byKey[s.key(m.label)]; note != nil && !m.inDefinition {
			out = append(out, Reference{Start: m.start, End: m.end, Label: m.label, Note: note, InLink: m.inLink})
		}
	}
	return out
}

// Plain returns a title without its references, for the places that repeat it
// outside the body: a table of contents, the title of the page, a bookmark. A
// space that separated the mark from the text goes with it.
func (s *Set) Plain(title string) string {
	return s.ReplaceText(title, Line, nil)
}

// ReplaceText returns text with each of its references replaced with what mark
// returns for it. With a nil mark it removes them, as Plain does.
func (s *Set) ReplaceText(text string, kind Kind, mark func(Reference) string) string {
	refs := s.References(text, kind)
	if len(refs) == 0 {
		return text
	}
	out := make([]byte, 0, len(text))
	last := 0
	for _, r := range refs {
		out = append(out, text[last:r.Start]...)
		last = r.End
		if mark != nil {
			out = append(out, mark(r)...)
			continue
		}
		if last == len(text) || strings.IndexByte(" \t.,;:!?)", text[last]) >= 0 {
			for len(out) > 0 && (out[len(out)-1] == ' ' || out[len(out)-1] == '\t') {
				out = out[:len(out)-1]
			}
		}
	}
	return string(append(out, text[last:]...))
}

// key es la etiqueta tal como se compara.
func (s *Set) key(label string) string {
	if k, ok := s.keys[label]; ok {
		return k
	}
	return foldLabel(label)
}

func foldLabel(label string) string {
	return norm.NFC.String(cases.Fold().String(norm.NFC.String(label)))
}

// definitionOf lee un elemento de una sección como definición de una nota.
func definitionOf(el ast.Element) (label string, paragraphs []string, ok bool) {
	t, isText := el.(*ast.TextElement)
	if !isText || t.IsRawHTML || t.Level > 0 {
		return "", nil, false
	}
	return ParseDefinition(t.Content)
}

// ParseDefinition reads the Content of a paragraph as the definition of a
// note: its label and its paragraphs, without the mark. ok is false when it is
// not one, or when it has no text.
func ParseDefinition(content string) (label string, paragraphs []string, ok bool) {
	label, at, ok := footnote.Definition(content)
	if !ok {
		return "", nil, false
	}
	return label, strings.Split(content[at:], footnote.ParagraphBreak), true
}

// Source returns the Content of a paragraph as it is written in a Markdown
// file: the paragraphs of a note after the first one get back the indentation
// that keeps them in the note. Any other text is returned as it is.
func Source(content string) string {
	return footnote.Source(content)
}

// Relabel changes labels in doc, in the definitions and in the references, so
// that documents joined into one keep their notes apart. rename gets the
// position of the element and the label without `[^` and `]`, and returns the
// label to write; the same one leaves the mark as it is. A mark that is not a
// reference (see References) is not touched.
//
// The id of a section comes from its title, so a label with more letters or
// digits changes the id of a section that refers to it. Adding only
// punctuation, as in `1'`, does not.
//
// It modifies doc. heading rebuilds the HTML of a heading from its new text;
// pass renderer.HeadingHTML.
func Relabel(doc *ast.AST, rename func(pos diagnostics.Position, label string) string, heading func(level int, text, anchor string) string) {
	walk(doc, func(f field) {
		if f.role == plainField {
			return
		}
		refs, marks := scan(*f.text, f.kind)
		if f.role == definitionField {
			marks = marks[:min(1, len(marks))] // otro párrafo de la nota también puede empezar así
		}
		for _, m := range refs {
			if !m.inDefinition {
				marks = append(marks, m)
			}
		}
		sort.Slice(marks, func(i, j int) bool { return marks[i].start < marks[j].start })
		var b strings.Builder
		last := 0
		for _, m := range marks {
			if to := rename(f.pos, m.label); to != m.label {
				b.WriteString((*f.text)[last:m.start] + "[^" + to + "]")
				last = m.end
			}
		}
		if last > 0 {
			b.WriteString((*f.text)[last:])
			f.set(b.String(), heading)
		}
	})
}

// Replace returns a copy of doc ready to be rendered with its notes apart:
// each reference is replaced with what mark returns, and the paragraphs that
// define a note are gone. doc is not modified.
//
// The titles of the sections stay as they are, because their anchors and
// numbers come from them: use ReplaceText when drawing one. heading is the one
// of Relabel.
func (s *Set) Replace(doc *ast.AST, mark func(Reference) string, heading func(level int, text, anchor string) string) *ast.AST {
	if s == nil || len(s.notes) == 0 {
		return doc
	}
	out := *doc
	out.ContentBlocks = make([]ast.ContentBlock, len(doc.ContentBlocks))
	for i, block := range doc.ContentBlocks {
		elements := make([]ast.Element, 0, len(block.Elements))
		for _, el := range block.Elements {
			if s.NoteOf(el) == nil {
				elements = append(elements, clone(el))
			}
		}
		block.Elements = elements
		out.ContentBlocks[i] = block
	}
	walk(&out, func(f field) {
		if f.role == bodyField || f.role == copyField {
			if text := s.ReplaceText(*f.text, f.kind, mark); text != *f.text {
				f.set(text, heading)
			}
		}
	})
	return &out
}

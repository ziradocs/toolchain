// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

// Package inline reads the inline Markdown of a document that is not
// emphasis: HTML comments, `<br>` and forced line breaks, autolinks,
// character references, backslash escapes and reference links. The HTML
// renderer uses it, and a generator of another format can use it to draw the
// same text. It is for documents only: the slides of a presentation do not
// have this syntax.
//
// There are two steps. Read collects the link reference definitions of a
// document, and Document.Source rewrites a text so that it has no comments and
// its reference links are inline ones, `[text](destination "title")`:
//
//	links := inline.Read(doc)
//	body := links.Body(doc, renderer.HeadingHTML) // every element, or
//	text := links.Source(title, inline.Line)      // one text
//
// Then Scan finds the rest of the syntax in a text whose {{variables}} are
// already substituted:
//
//	for _, tok := range inline.Scan(text, inline.Lines) {
//		// text[tok.Start:tok.End] is drawn as tok.Text
//	}
package inline

import "go.ziradocs.com/core/v2/internal/doctext"

// Kind is how a field splits its text before reading the inline Markdown,
// which decides where a code span or a link can start and end. It is the Kind
// of package footnotes.
type Kind = doctext.Kind

const (
	// Lines reads each line on its own: paragraphs, list items, table cells
	// and columns. A forced line break joins its two lines.
	Lines = doctext.Lines
	// Line reads the text as one line: headings and titles.
	Line = doctext.Line
	// Prose is Lines, except that a list item goes on over its continuation
	// lines: quotes and `:::` blocks.
	Prose = doctext.Prose
)

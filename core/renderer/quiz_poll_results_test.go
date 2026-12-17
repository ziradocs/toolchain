// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

func TestQuizPollResultsHTML(t *testing.T) {
	poll := ast.NewPollElement(diagnostics.NewPosition(1, 1))
	poll.Question, poll.Options, poll.Results = "Q?", []string{"A", "B"}, []float64{40, 60.5}
	n := 1
	poll.Responses = &n
	html := RenderElementToHTML(poll, nil, nil)
	for _, want := range []string{`<span class="result" data-percent="40">40%</span>`, `60.5%`, `<p class="responses" data-responses="1">1 respuesta</p>`} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %q in %s", want, html)
		}
	}
	poll.Results, poll.Responses = nil, nil
	if html := RenderElementToHTML(poll, nil, nil); strings.Contains(html, "result") || strings.Contains(html, "responses") {
		t.Fatalf("legacy poll changed: %s", html)
	}
}

func TestDocumentHTMLQuizPollResponseLanguage(t *testing.T) {
	quiz := ast.NewQuizElement(diagnostics.NewPosition(1, 1))
	poll := ast.NewPollElement(diagnostics.NewPosition(2, 1))
	quiz.Question = "Café **de l'auteur** 日本語"
	singular, plural := 1, 2
	quiz.Responses, poll.Responses = &singular, &plural
	for _, test := range []struct {
		tag, contextLang, quiz, poll, attr string
	}{
		{"en-US", "", "1 response", "2 responses", ""},
		{"fr-CA", "", "1 réponse", "2 réponses", ""},
		{"ja-JP", "", "1 respuesta", "2 respuestas", ` lang="es"`},
		{"es-MX", "en", "1 response", "2 responses", ` lang="en"`},
	} {
		t.Run(test.tag, func(t *testing.T) {
			doc := &ast.AST{
				FrontMatter: &ast.FrontMatterNode{Lang: test.tag},
				ContentBlocks: []ast.ContentBlock{{
					BlockType: "content",
					Elements:  []ast.Element{quiz, poll},
				}},
			}
			for _, viewer := range []bool{false, true} {
				ctx := &RenderContext{Lang: test.contextLang}
				html := GenerateDocumentHTML(doc, DocumentHTMLOptions{TOC: true, InteractiveViewer: viewer}, ctx)
				for _, want := range []string{
					`data-responses="1"` + test.attr + ">" + test.quiz + "</p>",
					`data-responses="2"` + test.attr + ">" + test.poll + "</p>",
					"日本語",
				} {
					if !strings.Contains(html, want) {
						t.Errorf("HTML (viewer %t) missing %q", viewer, want)
					}
				}
			}
		})
	}
	if got := QuizPollResponsesLabel(&plural); got != "2 responses" {
		t.Errorf("legacy response label = %q", got)
	}
}

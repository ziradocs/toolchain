//go:build !js

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

func TestQuizPollResultsInSlideHTML(t *testing.T) {
	doc := parseSlideLang(t, "---\nmode: strict\n---\nSLIDE content\n  title: \"S\"\n  <<poll>>\n    question: \"Plan?\"\n    options: [\"Basic\", \"Pro\"]\n    results: [35, 65]\n    responses: 40\n  <<end>>\n")
	dir := t.TempDir()
	if err := New(util.NewNoop()).GenerateWithOptions(doc, "html", dir, GeneratorOptions{AssetRoot: dir}, renderer.NewDefaultRenderContext()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "deck.html"))
	html := string(data)
	for _, want := range []string{">35%</span>", ">65%</span>", "40 respuestas"} {
		if !strings.Contains(html, want) {
			t.Fatalf("slide HTML lacks %q", want)
		}
	}
}

func TestQuizPollLocalizedCountInSlideHTMLAndPPTX(t *testing.T) {
	doc := parseSlideLang(t, "---\nlang: fr-CA\nmode: strict\n---\nSLIDE content\n  title: \"S\"\n  <<quiz>>\n    question: \"¿Qué dice el autor?\"\n    options: [\"Café\", \"Thé\"]\n    answer: 0\n    explanation: \"Texto original\"\n    responses: 0\n  <<end>>\n  <<poll>>\n    question: \"日本語\"\n    options: [\"A\", \"B\"]\n    responses: 2\n  <<end>>\n")
	html, xml := pptxBuildHTMLAndSlide(t, doc)
	for format, output := range map[string]string{"HTML": html, "PPTX": string(xml)} {
		for _, want := range []string{"0 réponse", "2 réponses", "Café", "Texto original", "日本語"} {
			if !strings.Contains(output, want) {
				t.Errorf("%s missing %q", format, want)
			}
		}
		if strings.Contains(output, "Answer:") {
			t.Errorf("%s contains the removed Answer label", format)
		}
	}
}

func TestSlideHTMLQuizCountFallbackMarksOnlyGeneratedText(t *testing.T) {
	doc := parseSlideLang(t, "---\nlang: ja-JP\nmode: strict\n---\nSLIDE content\n  title: \"S\"\n  <<poll>>\n    question: \"日本語\"\n    options: [\"A\", \"B\"]\n    responses: 1\n  <<end>>\n")
	html, _ := pptxBuildHTMLAndSlide(t, doc)
	for _, want := range []string{`<html lang="ja-JP"`, `<p class="slidelang-question">日本語</p>`, `<p class="slidelang-responses" lang="es">1 respuesta</p>`} {
		if !strings.Contains(html, want) {
			t.Errorf("slide lacks %q", want)
		}
	}
}

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

// Issue #571: además de la de tablas (#557), otras reglas del normalizador
// reescribían líneas de una fórmula que se parecen a su sintaxis. Con el
// normalizador, las fórmulas de cada caso son las que el parser lee sin
// normalizar, en las fuentes en las que corre cada regla.
func TestNormalizerRulesKeepFormulasAsTheParserReadsThem(t *testing.T) {
	const (
		slides        = "---\ntitle: T\n---\n\n# S\n\n"
		literalSlides = "---\ntitle: T\nast_capabilities:\n  - math-source-v1\n---\n\n# S\n\n"
		document      = "# S\n\n"
		literalDoc    = "---\nast_capabilities:\n  - math-source-v1\n---\n# Action Items\n\n"
		flexDoc       = "---\ntitle: T\n---\n\n# S\n\n" // el detector no la puntúa
	)
	for _, tc := range []struct{ rule, src, file string }{
		{"SeparatorsRule", document + "Texto.\n\n$$\nx\n***\n$$\n", "d.md"},
		{"SeparatorsRule", document + "Texto.\n\n$$\nx\n***\n", "d.md"},
		{"SeparatorsRule", document + "~~~math\nx\n___\n~~~\n", "d.md"},
		{"SeparatorsRule", document + "<<math>>\nx\n\n* * *\n<<end>>\n", "d.md"},
		{"SeparatorsRule", slides + "$$\nx\n***\n$$\n\nmas\n", "s.slidelang"},
		{"SeparatorsRule", literalDoc + "$$\nx\n***\n$$\n", "d.doclang"},
		// Con math-source-v1, "$$ x $$  " no cierra (el cierre literal no
		// recorta la línea): el "***" es de la fórmula. Sin la capacidad,
		// sería una fórmula de una línea y el "***" quedaría afuera. En una
		// presentación, el cuerpo llega a la regla sin el frontmatter.
		{"SeparatorsRule", literalDoc + "$$ x $$  \n***\n$$\n", "d.doclang"},
		{"SeparatorsRule", literalSlides + "$$ x $$  \n***\n$$\n", "s.slidelang"},
		{"HeadersRule", literalSlides + "## A\n\n$$ x $$  \n## B\n$$\n", "s.slidelang"},
		{"HeadersRule", slides + "## A\n\n$$\nq\n## B\n$$\n", "s.slidelang"},
		{"MarkdownSlideStructureRule", slides + "## A\n\nuno\ndos\ntres\ncuatro\n\n$$\nq\n## B\n$$\n\n## C\n\ncinco\n", "s.slidelang"},
		{"InlineHTMLTagsRule", document + "$$\na<sub>2</sub>\n$$\n", "d.md"},
		{"InlineHTMLTagsRule", flexDoc + "$$\na<sub>2</sub>\n$$\n", "d.doclang"},
		{"CodeGroupFormatterRule", document + "$$\n::::code-group\n$$\n", "d.md"},
		{"CodeGroupFormatterRule", flexDoc + "$$\n::::code-group\n$$\n", "d.doclang"},
		{"GraphicsRule", document + "$$\nGraph: G\n$$\n", "d.md"},
		{"MermaidRule", document + "$$\n```mermaid\ngraph TD\n```\n$$\n", "d.md"},
		{"ChartJSONRule", document + "$$\n<<chart: bar>>\n{\"a\": 1, // c\n}\n$$\n", "d.md"},
		{"MermaidFormatterRule", literalSlides + "$$\n<<mermaid>>\ngraph TD\n$$\n", "s.slidelang"},
		{"MermaidFormatterRule", literalDoc + "$$\n<<mermaid>>\ngraph TD\n$$\n", "d.doclang"},
		{"MermaidSyntaxFixerRule", document + "$$\n<<mermaid>>\ngantt\n    t :a1, 2024-01, 2024-02\n$$\n", "d.md"},
		{"ChartFormatterRule", literalSlides + "$$\n<<chart: bar>>\n- a\n$$\n", "s.slidelang"},
		{"MapFormatterRule", literalSlides + "$$\n<<map>>\ntype: x\n$$\n", "s.slidelang"},
		{"ChartFormatterRule", literalSlides + "<<chart: bar>>\n- a\n\n- b\n$$\n- c\n$$\n", "s.slidelang"},
		{"MapFormatterRule", literalSlides + "<<map>>\ntype: x\n\n- b\n$$\n- c\n$$\n", "s.slidelang"},
		{"ImagesRule", slides + "$$\n![a](x.png)\n$$\n", "s.slidelang"},
		{"BackticksCleanupRule", slides + "Intro.\n\n$$\nx\n```\n---\na: b\n---\n```\n\nmas\n", "s.slidelang"},
	} {
		for _, crlf := range []bool{false, true} {
			name := tc.rule + "/" + tc.file
			src := tc.src
			if crlf {
				name += "/CRLF"
				src = strings.ReplaceAll(src, "\n", "\r\n")
			}
			t.Run(name, func(t *testing.T) {
				assertFormulasAsParsed(t, src, tc.file)
			})
		}
	}
}

// Lo que una regla reescribe justo arriba de una fórmula puede hacer que el
// parser ya no la lea: HeadersRule convierte en "**B**" un "## B" pegado a un
// "$$", y el "$$" queda en un párrafo, igual que antes. HeadersRule reescribe
// como antes las líneas de abajo ("## C" pasa a "**C**"), pero SeparatorsRule,
// que corre antes, ya dejó el "***" como se escribió, como si estuviera
// apagada: el "***" corta el párrafo y el último "$$" abre una fórmula.
func TestNormalizerRuleAboveAFormula(t *testing.T) {
	src := "---\ntitle: T\n---\n\n# S\n\n## A\n\ntexto\n## B\n$$\n## C\n***\n$$\n\nmas\n"
	doc, _ := New(util.NewNoop()).Parse(src, "s.slidelang")
	if doc == nil {
		t.Fatalf("parse failed")
	}
	var texts []string
	_ = ast.Walk(doc, func(n ast.Node) error {
		if e, ok := n.(*ast.TextElement); ok {
			texts = append(texts, e.Content)
		}
		return nil
	})
	if want := "texto **B** $$ **C**"; !contains(texts, want) {
		t.Errorf("texts = %q, want %q among them", texts, want)
	}
	if formulas, _ := formulasAndTables(doc); len(formulas) != 1 || formulas[0] != "mas\n" {
		t.Errorf("formulas = %q, want [\"mas\\n\"]", formulas)
	}
}

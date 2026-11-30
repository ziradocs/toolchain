// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package linter

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/core/v2/xref"
)

// Issue #554: los ids que un documento todavía puede repetir (un `id:` del
// autor igual a una etiqueta, dos etiquetas con el mismo id, dos `id:`
// iguales y una etiqueta sin caracteres para un id) compilan, y siguen
// compilando, pero el linter avisa. Estas pruebas corren lo que corre el CLI
// antes del lint: el parser, xref.Transform y el linter por defecto con el
// dialecto de cada CLI.

// anchorFindings devuelve los avisos ANCHOR* de src como "REGLA línea:columna",
// en orden, y falla si el parser o xref dan un error.
func anchorFindings(t *testing.T, src string, document bool) ([]string, []diagnostics.Diagnostic) {
	t.Helper()
	p := parser.New(util.NewNoop())
	var doc *ast.AST
	var parseDiags []diagnostics.Diagnostic
	l := New()
	if document {
		doc, parseDiags = p.ParseDocument(src, "t.doclang")
		l = l.WithDialect(DialectDocuments)
	} else {
		doc, parseDiags = p.Parse(src, "t.slidelang")
	}
	for _, d := range parseDiags {
		if d.IsError() {
			t.Fatalf("parse error: %s\n%s", d.Message, src)
		}
	}
	doc, err := xref.Transform(doc)
	if err != nil {
		t.Fatalf("xref: %v", err)
	}
	before, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	var diags []diagnostics.Diagnostic
	for _, d := range l.LintUnfiltered(doc) {
		if strings.HasPrefix(d.RuleID, "ANCHOR") {
			got = append(got, fmt.Sprintf("%s %d:%d", d.RuleID, d.Position.Line, d.Position.Column))
			diags = append(diags, d)
			if d.Severity != diagnostics.Warning {
				t.Errorf("%s is %s, want a warning", d.RuleID, d.Severity)
			}
		}
	}
	after, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("the lint changed the AST")
	}
	return got, diags
}

const anchorStrictFront = "---\nmode: strict\n---\n\n"

func anchorMath(label string) string {
	return "<<math>>\nx = 1\nlabel: \"" + label + "\"\n<<end>>\n\n"
}

func anchorStrictMath(label string) string {
	return "  <<math>>\n  x = 1\n  label: \"" + label + "\"\n  <<end>>\n\n"
}

func TestAnchorCollisionRule_Documents(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want []string
		msg  []string // fragmentos del mensaje del primer aviso
	}{
		{
			name: "id del autor igual a una etiqueta posterior",
			src: anchorStrictFront +
				"SECTION \"Intro\"\n\n" + // 5
				"SECTION \"Euler\"\n  level: 2\n  id: eq-euler\n\n" + // 7
				anchorStrictMath("eq:euler") + // 11
				"  TEXT\n    Ver \\ref{eq:euler}.\n",
			want: []string{"ANCHOR001 11:1"},
			msg:  []string{`Label "eq:euler"`, `"eq-euler"`, `the heading "Euler" earlier in the document`, `id="eq-euler"`, "change the label: or the heading's id:"},
		},
		{
			name: "id del autor igual a una etiqueta anterior",
			src: anchorStrictFront +
				"SECTION \"Intro\"\n\n" + // 5
				anchorStrictMath("eq:euler") + // 7
				"SECTION \"Euler\"\n  level: 2\n  id: eq-euler\n", // 12
			want: []string{"ANCHOR001 12:1"},
			msg:  []string{`Heading id "eq-euler"`, `equation labeled "eq:euler" earlier in the document`, "never this heading", "the heading's id:"},
		},
		{
			name: "id del autor igual a una tabla etiquetada",
			src: anchorStrictFront +
				"SECTION \"Doc\"\n\n" +
				"SECTION \"Notas\"\n  level: 2\n  id: notas\n\n" +
				"  TABLE\n    headers: [\"A\", \"B\"]\n    rows: [\n      [\"1\", \"2\"]\n    ]\n    label: notas\n",
			want: []string{"ANCHOR001 11:1"},
			msg:  []string{"not this table"},
		},
		{
			name: "dos etiquetas con el mismo id",
			src:  "# Intro\n\n" + anchorMath("fig:a") + anchorMath("Fig: A!") + "Ver \\ref{fig:a} y \\ref{Fig: A!}.\n",
			want: []string{"ANCHOR002 8:1"},
			msg:  []string{`Label "Fig: A!"`, `"fig-a"`, `label "fig:a" earlier in the document`, `\ref{Fig: A!} reaches the equation labeled "fig:a"`},
		},
		{
			name: "tres etiquetas con el mismo id nombran a la primera",
			src:  "# Intro\n\n" + anchorMath("fig:a") + anchorMath("Fig: A!") + anchorMath("FIG A"),
			want: []string{"ANCHOR002 8:1", "ANCHOR002 13:1"},
			msg:  []string{`label "fig:a" earlier in the document`},
		},
		{
			name: "dos id del autor iguales",
			src: anchorStrictFront +
				"SECTION \"Intro\"\n\n" +
				"SECTION \"Uno\"\n  level: 2\n  id: notas\n\n" + // 7
				"SECTION \"Dos\"\n  level: 3\n  id: notas\n", // 11
			want: []string{"ANCHOR003 11:1"},
			msg:  []string{`Heading id "notas"`, `the heading "Uno" earlier in the document`, "one of the id: values"},
		},
		{
			name: "encabezados tipados: id del autor igual a una etiqueta",
			src: "---\nmode: strict\nast_capabilities: [typed-headings-v1]\n---\n\n" +
				"SECTION \"Intro\"\n\n" + // 6
				"SECTION \"Euler\"\n  level: 2\n  id: eq-euler\n\n" + // 8
				anchorStrictMath("eq:euler"), // 12
			want: []string{"ANCHOR001 12:1"},
			msg:  []string{`the heading "Euler" earlier in the document`},
		},
		{
			name: "etiqueta sin caracteres para un id",
			src:  "# Intro\n\n" + anchorMath("日本") + "Ver \\ref{日本}.\n",
			want: []string{"ANCHOR004 3:1"},
			msg:  []string{`Label "日本"`, `id=""`, `links to "#"`},
		},
		{
			name: "dos etiquetas sin caracteres no son además un id repetido",
			src:  "# Intro\n\n" + anchorMath("日本") + anchorMath("中国"),
			want: []string{"ANCHOR004 3:1", "ANCHOR004 8:1"},
		},
		{
			// AnchorID quita los - de las puntas: "---" no deja nada, y el
			// mensaje no puede decir que - basta.
			name: "etiqueta de solo guiones",
			src:  "# Intro\n\n" + anchorMath("---"),
			want: []string{"ANCHOR004 3:1"},
			msg:  []string{`Label "---" has no letter or digit`, "a-z and 0-9, joined by -"},
		},
		{
			name: "etiqueta dentro de una columna tipada con el id de otra",
			src:  "# Intro\n\n" + anchorMath("fig:a") + "::: grid\n::: column typed\n" + anchorMath("Fig: A!") + ":::\n:::\n",
			want: []string{"ANCHOR002 10:1"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, diags := anchorFindings(t, tc.src, true)
			if strings.Join(got, ", ") != strings.Join(tc.want, ", ") {
				t.Fatalf("got %v, want %v\n%s", got, tc.want, tc.src)
			}
			for _, frag := range tc.msg {
				if !strings.Contains(diags[0].Message, frag) {
					t.Errorf("message %q lacks %q", diags[0].Message, frag)
				}
			}
		})
	}
}

// Un documento sin ids repetidos no recibe ningún aviso, aunque sus
// encabezados derivarían el id de una etiqueta (el parser los mueve) o se
// repitan (el parser les da sufijo), y aunque una sección se llame como una
// etiqueta (el renderer le da sufijo).
func TestAnchorCollisionRule_NoCollisionNoWarning(t *testing.T) {
	for _, tc := range []struct {
		name     string
		src      string
		document bool
	}{
		{"flex", "# Notas\n\n## Eq Euler\n\n## Notas\n\n## Notas\n\n" + anchorMath("eq:euler") + anchorMath("notas") + anchorMath("notas-2") + anchorMath("fig:b") + "Ver \\ref{eq:euler} y \\ref{notas}.\n", true},
		{"strict", anchorStrictFront +
			"SECTION \"Notas\"\n\n" +
			"SECTION \"Eq Euler\"\n  level: 2\n\n" +
			"SECTION \"Otra\"\n  level: 2\n  id: otra-id\n\n" +
			anchorStrictMath("eq:euler") + anchorStrictMath("notas") + anchorStrictMath("eq:otra"), true},
		{"slides", "---\ntitle: Deck\nmode: flex\n---\n\n# Uno\n\n### Intro\n\n" + anchorMath("eq:intro") + anchorMath("fig:a") + "Ver \\ref{eq:intro}.\n", false},
		// El generador de slides dibuja un bloque ::: desde su Content: el
		// ### de adentro sale como texto, sin id, aunque el AST lo traiga
		// como encabezado. Tampoco dentro de una columna tipada.
		{"slides, encabezado dentro de :::", "---\ntitle: Deck\nmode: flex\n---\n\n# Uno\n\n:::info\n### Tres\n:::\n\n" + anchorMath("heading:tres") + "Ver \\ref{heading:tres}.\n", false},
		{"slides, ::: dentro de una columna tipada", "---\ntitle: Deck\n---\n\n# Uno\n\n::: grid\n::: column typed\n:::warning\n#### Deeper\n:::\n:::\n::: column\nx\n:::\n:::\n\n" + anchorMath("heading-deeper"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, _ := anchorFindings(t, tc.src, tc.document); len(got) > 0 {
				t.Errorf("got %v, want none", got)
			}
		})
	}
}

// En SlideLang una figura, una tabla o una ecuación numerada lleva el id de
// su etiqueta, como en un documento, pero los encabezados del deck no evitan
// esos ids: un encabezado y una etiqueta con el mismo id (heading-…), o dos
// etiquetas, repiten el id en el HTML, y un vínculo llega al primero. El
// aviso va siempre en la etiqueta.
func TestAnchorCollisionRule_Slides(t *testing.T) {
	const front = "---\ntitle: Deck\nmode: flex\n---\n\n# Uno\n\n"
	headingFirst := []string{`Label "heading:intro"`, `"heading-intro"`, `the heading "Intro" earlier in the deck`, `id="heading-intro"`, `a \ref{heading:intro} reaches that heading, not this equation`, "change the label: so the ids differ"}
	labelFirst := []string{`Label "heading:intro"`, `"heading-intro"`, `the heading "Intro" later in the deck`, `id="heading-intro"`, `a \ref{heading:intro} reaches this equation`, "a link to #heading-intro meant for the heading", "change the label: so the ids differ"}
	for _, tc := range []struct {
		name string
		src  string
		want []string
		msg  []string
	}{
		{"encabezado antes", front + "### Intro\n\n" + anchorMath("heading:intro") + "Ver \\ref{heading:intro}.\n", []string{"ANCHOR001 10:1"}, headingFirst},
		{"encabezado después", front + anchorMath("heading:intro") + "### Intro\n\nVer \\ref{heading:intro}.\n", []string{"ANCHOR001 8:1"}, labelFirst},
		{"sin \\ref", front + "### Intro\n\n" + anchorMath("heading:intro"), []string{"ANCHOR001 10:1"}, headingFirst},
		// Con typed-headings-v1 el ### del ::: sigue sin id; el de la lámina
		// sí lo lleva.
		{"encabezados tipados, uno dentro de :::", "---\ntitle: Deck\nast_capabilities: [typed-headings-v1]\n---\n\n# Uno\n\n:::info\n### Tres\n:::\n\n### Intro\n\n" + anchorMath("heading:tres") + anchorMath("heading:intro"), []string{"ANCHOR001 19:1"}, headingFirst},
		// Dos etiquetas con el mismo id, en láminas distintas: el \ref de la
		// segunda llega a la primera.
		{"dos etiquetas", front + anchorMath("fig:a") + "# Dos\n\n" + anchorMath("Fig: A!") + "Ver \\ref{Fig: A!}.\n", []string{"ANCHOR002 15:1"},
			[]string{`Label "Fig: A!"`, `"fig-a"`, `label "fig:a" earlier in the deck`, `id="fig-a"`, `a \ref{Fig: A!} reaches the equation labeled "fig:a"`}},
		// Una etiqueta sin caracteres para un id: el deck la dibuja sin id y
		// su \ref lleva a "#".
		{"etiqueta sin caracteres para un id", front + anchorMath("fig:a") + anchorMath("日本") + "Ver \\ref{日本}.\n", []string{"ANCHOR004 13:1"},
			[]string{`Label "日本"`, "draws the equation without an id", `a \ref{日本} links to "#"`, "change the label:"}},
		// Tres etiquetas y un encabezado con el mismo id: un aviso por cada
		// etiqueta que no es la primera, y el de la primera por el
		// encabezado de más abajo.
		{"etiquetas y encabezado", front + anchorMath("heading:intro") + anchorMath("Heading Intro") + "### Intro\n\n", []string{"ANCHOR001 8:1", "ANCHOR002 13:1"}, labelFirst},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, diags := anchorFindings(t, tc.src, false)
			if strings.Join(got, ", ") != strings.Join(tc.want, ", ") {
				t.Fatalf("got %v, want %v\n%s", got, tc.want, tc.src)
			}
			for _, frag := range tc.msg {
				if !strings.Contains(diags[0].Message, frag) {
					t.Errorf("message %q lacks %q", diags[0].Message, frag)
				}
			}
			for _, d := range diags {
				for _, wrong := range []string{"start with", "draw no id", "heading's id:", `id=""`} {
					if strings.Contains(d.Message, wrong) {
						t.Errorf("message %q says %q, which is not true of a deck", d.Message, wrong)
					}
				}
			}
		})
	}
}

// Una etiqueta que un --filter agrega después de xref no lleva número ni id:
// no cuenta. Y un aviso se apaga con la política como cualquier otro.
func TestAnchorCollisionRule_UnnumberedLabelAndPolicy(t *testing.T) {
	pos := diagnostics.NewPosition(3, 1)
	doc := ast.NewAST(pos)
	block := ast.NewContentBlock(pos, "content")
	first := ast.NewMathElement(pos, "x")
	first.Label, first.Number = "fig:a", 1
	second := ast.NewMathElement(diagnostics.NewPosition(7, 1), "y")
	second.Label = "Fig: A!" // sin Number: la agregó un filtro
	block.Elements = []ast.Element{first, second}
	doc.ContentBlocks = []ast.ContentBlock{*block}

	rule := &AnchorCollisionRule{}
	rule.setDialect(DialectDocuments)
	if diags := rule.Check(doc); len(diags) != 0 {
		t.Fatalf("an unnumbered label counted: %v", diags)
	}
	second.Number = 2
	diags := rule.Check(doc)
	if len(diags) != 1 || diags[0].RuleID != "ANCHOR002" {
		t.Fatalf("got %v, want one ANCHOR002", diags)
	}
	if rule.Check(block) != nil {
		t.Errorf("the rule ran on a block: the linter would report each collision twice")
	}

	policy := &PolicyConfig{Rules: map[string]RulePolicy{"ANCHOR002": {Enabled: boolPtr(false)}}}
	if got := policy.applyTo(diags, "", time.Now()); len(got) != 0 {
		t.Errorf("the policy did not turn ANCHOR002 off: %v", got)
	}
}

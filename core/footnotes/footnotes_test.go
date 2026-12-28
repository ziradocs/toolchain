// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package footnotes_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/footnotes"
	"go.ziradocs.com/core/v2/formatter"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

func parse(t *testing.T, source string) *ast.AST {
	t.Helper()
	doc, diags := parser.New(util.NewNoop()).ParseDocument(source, "x.doclang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("%s", d.Message)
		}
	}
	return doc
}

// notesOf resume las notas: número, etiqueta, veces que se cita y párrafos.
func notesOf(s *footnotes.Set) []string {
	var out []string
	for _, n := range s.Notes() {
		out = append(out, fmt.Sprintf("%d %s x%d %s", n.Number, n.Label, n.References, strings.Join(n.Paragraphs, "|")))
	}
	return out
}

func problemsOf(s *footnotes.Set) []string {
	names := []string{"sin definición", "sin uso", "duplicada", "dentro de nota", "texto plano", "fuera de lugar"}
	var out []string
	for _, p := range s.Problems() {
		out = append(out, fmt.Sprintf("%d %s %s", p.Position.Line, p.Label, names[p.Kind]))
	}
	return out
}

func TestResolve(t *testing.T) {
	for _, c := range []struct {
		name, in        string
		notes, problems []string
	}{
		{"orden de la primera referencia", "Dos[^b], uno[^a], dos[^b].\n\n[^a]: A.\n[^b]: B.\n",
			[]string{"1 b x2 B.", "2 a x1 A."}, nil},
		{"definición antes, varios párrafos", "[^1]: Uno.\n\n    Dos.\n\nTexto[^1].\n",
			[]string{"1 1 x1 Uno.|Dos."}, nil},
		{"mayúsculas y acentos", "A[^NOTA] b[^CAFE\u0301].\n\n[^nota]: Una.\n[^café]: Otra.\n",
			[]string{"1 nota x1 Una.", "2 café x1 Otra."}, nil},
		{"duplicada", "A[^1].\n\n[^1]: Uno.\n[^1]: Dos.\n",
			[]string{"1 1 x1 Uno."}, []string{"4 1 duplicada"}},
		{"sin pareja", "A[^1] b[^2].\n\n[^2]: Dos.\n\n[^3]: Tres.\n",
			[]string{"1 2 x1 Dos."}, []string{"1 1 sin definición", "5 3 sin uso"}},
		{"escapes y comentarios", "\\[^1] [^1\\] <!-- [^1] --> `\\`[^1].\n\n[^1]: Uno.\n",
			[]string{"1 1 x1 Uno."}, nil},
		{"patrones", "El patrón [^abc], [^0-9]+ y [^a-z].\n", nil, nil},
		{"patrones junto a notas", "A[^x]. El patrón [^0-9]+ y [^a-z] y [^\\s].\n\n[^x]: X.\n", []string{"1 x x1 X."}, nil},
		{"nota dentro de nota", "A[^1].\n\n[^1]: Ver [^2].\n[^2]: Dos.\n",
			[]string{"1 1 x1 Ver [^2]."}, []string{"3 2 dentro de nota", "4 2 sin uso"}},
		{"se cita a sí misma", "Texto.\n\n[^1]: Ver [^1].\n", nil, []string{"3 1 dentro de nota", "3 1 sin uso"}},
		{"título, encabezado, lista, tabla, cita y bloque",
			"# T[^1]\n\n## S[^2]\n\n- i[^3]\n  - j[^4]\n\n| a[^5] | b |\n|---|---|\n| c[^6] | d |\n\n> q[^7]\n\n::: info Aviso[^8]\nt[^9]\n:::\n\n" +
				"[^9]: 9\n[^8]: 8\n[^7]: 7\n[^6]: 6\n[^5]: 5\n[^4]: 4\n[^3]: 3\n[^2]: 2\n[^1]: 1\n",
			[]string{"1 1 x1 1", "2 2 x1 2", "3 3 x1 3", "4 4 x1 4", "5 5 x1 5", "6 6 x1 6", "7 7 x1 7", "8 8 x1 8", "9 9 x1 9"}, nil},
		{"fuera de lugar", "A[^1].\n\n> [^1]: cita.\n\n- [^2]: lista.\n\n::: info\n[^3]: bloque.\n:::\n\n[^1]: Uno.\n",
			[]string{"1 1 x1 Uno."}, []string{"3 1 fuera de lugar", "5 2 fuera de lugar", "7 3 fuera de lugar"}},
		{"definida dentro de un elemento", "1. A[^1]\n   [^1]: nota\n", nil, []string{"1 1 fuera de lugar"}},
		{"definida dentro de un elemento y citada fuera", "A[^1] y b[^1].\n\n- c\n  - d\n    [^1]: nota\n\nE[^1] f[^2].\n", nil,
			[]string{"4 1 fuera de lugar", "7 2 sin definición"}},
		{"definida dentro de un elemento y también fuera", "1. A[^1]\n   [^1]: nota\n\n[^1]: Uno.\n", []string{"1 1 x2 Uno."}, nil},
		{"dos puntos después de una referencia", "- Según [^1]: algo.\n\nSegún[^2] y [^2]: algo.\n", nil,
			[]string{"1 1 sin definición", "3 2 sin definición", "3 2 sin definición"}},
		{"definida en dos elementos", "- A[^1]\n  [^1]: nota\n- B\n  [^1]: otra\n", nil, []string{"1 1 fuera de lugar"}},
		{"dos puntos pegados a la palabra", "- Uno[^1]: algo.\n- Dos[^1]: más.\n", nil, []string{"1 1 sin definición", "2 1 sin definición"}},
		{"texto plano", "![alt[^1]](a.png)\n\n[^1]: Uno.\n", nil, []string{"1 1 texto plano", "3 1 sin uso"}},
		{"código y ecuación", "`[^1]`\n\n```\n[^1]\n```\n\n$$\nx[^1]\n$$\n\n[^1]: Uno.\n", nil, []string{"11 1 sin uso"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := footnotes.Resolve(parse(t, c.in))
			if got := notesOf(s); !slices.Equal(got, c.notes) {
				t.Errorf("notas:\n%q\nse esperaban\n%q", got, c.notes)
			}
			if got := problemsOf(s); !slices.Equal(got, c.problems) {
				t.Errorf("problemas:\n%q\nse esperaban\n%q", got, c.problems)
			}
		})
	}
}

func TestNilSet(t *testing.T) {
	var s *footnotes.Set
	doc := &ast.AST{}
	if s.Notes() != nil || s.Problems() != nil || s.NoteOf(&ast.TextElement{}) != nil ||
		s.References("a[^1]", footnotes.Lines) != nil || s.Plain("a[^1]") != "a[^1]" || s.Replace(doc, nil, nil) != doc {
		t.Error("un Set nil encontró algo")
	}
	if footnotes.Resolve(nil).Notes() != nil {
		t.Error("un documento nil tiene notas")
	}
}

func TestPlain(t *testing.T) {
	s := footnotes.Resolve(parse(t, "a[^1]\n\n[^1]: Uno.\n"))
	for in, want := range map[string]string{
		"Informe[^1]":           "Informe",
		"Informe [^1]":          "Informe",
		"Uno [^1], dos":         "Uno, dos",
		"Uno [^1] dos[^1] tres": "Uno dos tres",
		"[^1] Uno":              " Uno",
		"`[^1]` y [^2]":         "`[^1]` y [^2]",
	} {
		if got := s.Plain(in); got != want {
			t.Errorf("Plain(%q) = %q, se esperaba %q", in, got, want)
		}
	}
}

const everyField = "---\ntitle: X\n---\n\n# T[^1]\n\n## S[^1]\n\nP[^1] `[^1]`\n\n- i[^1]\n  - j[^1]\n\n- [ ] c[^1]\n\n| a[^1] | b |\n|---|---|\n| c[^1] | d |\n\n> q[^1]\n\n::: info A[^1]\nt[^1]\n\n- k[^1]\n:::\n\n![alt [^1]](a.png)\n\n[^1]: Uno, ver [^1].\n"

// Replace cambia una copia; Relabel, el documento.
func TestReplaceKeepsTheDocument(t *testing.T) {
	doc := parse(t, strings.Replace(everyField, "![alt", "::: grid\n::: column\nm[^1]\n:::\n::: column typed\nn[^1]\n:::\n:::\n\n![alt", 1))
	before, _ := json.Marshal(doc)
	s := footnotes.Resolve(doc)
	out := s.Replace(doc, func(r footnotes.Reference) string { return fmt.Sprintf("<<%d>>", r.Note.Number) }, renderer.HeadingHTML)
	if after, _ := json.Marshal(doc); string(after) != string(before) {
		t.Error("Replace cambió el documento")
	}
	got, _ := json.Marshal(out)
	text := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(string(got))
	// Quedan el título, el código y el alt; la definición no va.
	if n := strings.Count(text, "[^1]"); n != 3 {
		t.Errorf("quedaron %d marcas: %s", n, text)
	}
	if n, want := strings.Count(text, "<<1>>"), s.Notes()[0].References-1; n < want {
		t.Errorf("se sustituyeron %d marcas de %d", n, want)
	}
	if !strings.Contains(text, `S&lt;&lt;1&gt;&gt;</h2>`) && !strings.Contains(text, `S\u0026lt;`) {
		t.Errorf("el HTML del encabezado no cambió: %s", text)
	}
}

func TestRelabel(t *testing.T) {
	doc := parse(t, everyField)
	if err := footnotes.Relabel(doc, func(pos diagnostics.Position, label string) string {
		if !pos.IsValid() {
			t.Errorf("%s sin posición", label)
		}
		return "a-" + label
	}, renderer.HeadingHTML); err != nil {
		t.Fatal(err)
	}
	source, err := formatter.FormatDocument(doc)
	if err != nil {
		t.Fatal(err)
	}
	want := parse(t, strings.NewReplacer("`[^1]`", "`[^1]`", "alt [^1]", "alt [^1]", "ver [^1]", "ver [^1]", "[^1]", "[^a-1]").Replace(everyField))
	wantSource, _ := formatter.FormatDocument(want)
	if source != wantSource {
		t.Errorf("quedó\n%s\nse esperaba\n%s", source, wantSource)
	}
	s := footnotes.Resolve(doc)
	if got := notesOf(s); len(got) != 1 || !strings.HasPrefix(got[0], "1 a-1 x12") {
		t.Errorf("notas: %q", got)
	}
}

// Dos archivos con su propio [^1]: se renombra el del segundo.
func TestRelabelByPosition(t *testing.T) {
	doc := parse(t, "Uno[^1].\n\n[^1]: A.\n\n# Dos[^1]\n\n[^1]: B.\n")
	if err := footnotes.Relabel(doc, func(pos diagnostics.Position, label string) string {
		if pos.Line >= 5 {
			return label + "'"
		}
		return label
	}, renderer.HeadingHTML); err != nil {
		t.Fatal(err)
	}
	if got := renderer.DocumentSectionAnchors(doc, true)[1]; got != "dos1" {
		t.Errorf("el id de la sección cambió a %q", got)
	}
	s := footnotes.Resolve(doc)
	if got, want := notesOf(s), []string{"1 1 x1 A.", "2 1' x1 B."}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

// Un patrón no es una referencia aunque lo parezca: sólo se renombra lo que
// alguna definición del documento nombra.
func TestRelabelOnlyDefinedLabels(t *testing.T) {
	const source = "El patrón [^abc] y [^0-9]+ con nota[^Nota] y [^2].\n\n- [^nota]: texto\n\n[^nota]: Una, ver [^2].\n"
	doc := parse(t, source)
	seen := map[string]bool{}
	if err := footnotes.Relabel(doc, func(_ diagnostics.Position, label string) string {
		seen[label] = true
		return "z." + label
	}, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := formatter.FormatDocument(doc)
	want := "El patrón [^abc] y [^0-9]+ con nota[^z.Nota] y [^2].\n\n- [^nota]: texto\n\n[^z.nota]: Una, ver [^2].\n"
	if got != want || len(seen) != 2 {
		t.Errorf("quedó %q, con %v", got, seen)
	}
}

// Con una etiqueta que no se puede escribir, el documento queda como estaba.
func TestRelabelInvalidLabel(t *testing.T) {
	for _, bad := range []string{"", "a b", "a]", "a]: b", "[a", "`", "a\n", "\u200b"} {
		doc := parse(t, "A[^1] b[^2].\n\n[^1]: Uno.\n[^2]: Dos.\n")
		before, _ := json.Marshal(doc)
		err := footnotes.Relabel(doc, func(_ diagnostics.Position, label string) string {
			if label == "2" {
				return bad
			}
			return "x"
		}, nil)
		if err == nil {
			t.Errorf("%q no dio error", bad)
		}
		if after, _ := json.Marshal(doc); string(after) != string(before) {
			t.Errorf("%q cambió el documento", bad)
		}
	}
}

// El error de un párrafo tampoco deja a medias los que ya se leyeron.
func TestRelabelIsAtomic(t *testing.T) {
	doc := parse(t, "A[^1].\n\nB[^1].\n\n[^1]: Uno.\n")
	before, _ := json.Marshal(doc)
	var lines []int
	err := footnotes.Relabel(doc, func(pos diagnostics.Position, _ string) string {
		lines = append(lines, pos.Line)
		if pos.Line == 3 {
			return "no válida"
		}
		return "x"
	}, nil)
	if err == nil || !slices.Equal(lines, []int{1, 3}) {
		t.Errorf("error %v, leídos %v", err, lines)
	}
	if after, _ := json.Marshal(doc); string(after) != string(before) {
		t.Errorf("cambió el documento: %s", after)
	}
}

// Sin heading cambia la fuente de un encabezado y no su HTML.
func TestNilHeading(t *testing.T) {
	const source = "## S[^1]\n\n[^1]: Uno.\n"
	doc := parse(t, source)
	if err := footnotes.Relabel(doc, func(_ diagnostics.Position, label string) string { return "b" }, nil); err != nil {
		t.Fatal(err)
	}
	h := doc.ContentBlocks[0].Elements[0].(*ast.TextElement)
	if h.HeadingSource != "S[^b]" || !strings.Contains(h.Content, "S[^1]") {
		t.Errorf("%q %q", h.HeadingSource, h.Content)
	}
	doc = parse(t, source)
	out := footnotes.Resolve(doc).Replace(doc, func(footnotes.Reference) string { return "!" }, nil)
	if h := out.ContentBlocks[0].Elements[0].(*ast.TextElement); h.HeadingSource != "S!" {
		t.Errorf("%q", h.HeadingSource)
	}
}

// NoteOf reconoce una copia de la definición, también con otro texto, y no la
// confunde con una duplicada.
func TestNoteOfCopy(t *testing.T) {
	doc := parse(t, "A[^1].\n\n[^1]: Uno {{v}}.\n[^1]: Uno {{v}}.\n[^2]: Dos.\n")
	s := footnotes.Resolve(doc)
	elements := doc.ContentBlocks[0].Elements
	for i, want := range []*footnotes.Note{nil, s.Notes()[0], nil, nil} {
		copied := *elements[i].(*ast.TextElement)
		for _, content := range []string{copied.Content, strings.Replace(copied.Content, "Uno {{v}}.", "", 1)} {
			copied.Content = content
			if got := s.NoteOf(&copied); got != want {
				t.Errorf("elemento %d con %q: %v", i, content, got)
			}
		}
	}
	unplaced := *elements[1].(*ast.TextElement)
	unplaced.Position = diagnostics.Position{}
	if s.NoteOf(&unplaced) != nil {
		t.Error("reconoció un párrafo sin posición")
	}
}

// Dos documentos leídos aparte y juntos en un AST repiten etiqueta y posición.
// El texto de la repetida nunca se pierde, tampoco en una copia, que ya no dice
// de cuál de las dos es.
func TestNoteOfJoinedDocuments(t *testing.T) {
	join := func(second string) *ast.AST {
		doc := parse(t, "Cap A[^1].\n\n[^1]: Nota de A.\n")
		doc.ContentBlocks = append(doc.ContentBlocks, parse(t, second).ContentBlocks...)
		return doc
	}
	copyOf := func(doc *ast.AST) *ast.AST {
		out := *doc
		out.ContentBlocks = slices.Clone(doc.ContentBlocks)
		for i := range out.ContentBlocks {
			elements := slices.Clone(out.ContentBlocks[i].Elements)
			for j := range elements {
				if text, ok := elements[j].(*ast.TextElement); ok {
					c := *text
					elements[j] = &c
				}
			}
			out.ContentBlocks[i].Elements = elements
		}
		return &out
	}
	textOf := func(doc *ast.AST) string {
		var out []string
		for _, block := range doc.ContentBlocks {
			for _, el := range block.Elements {
				if text, ok := el.(*ast.TextElement); ok {
					out = append(out, text.Content)
				}
			}
		}
		return strings.Join(out, "|")
	}
	mark := func(footnotes.Reference) string { return "!" }

	for _, second := range []string{"Cap B[^1].\n\n[^1]: Nota de B.\n", "Cap B.\n\n[^1]: Nota de B.\n", "Cap B.\n\n[^1]:\n"} {
		doc := join(second)
		s := footnotes.Resolve(doc)
		if got := notesOf(s); len(got) != 1 || !strings.HasSuffix(got[0], "Nota de A.") {
			t.Fatalf("notas: %q", got)
		}
		kept := doc.ContentBlocks[len(doc.ContentBlocks)-1].Elements[1].(*ast.TextElement).Content
		if got := textOf(s.Replace(doc, mark, nil)); strings.Contains(got, "Nota de A.") || !strings.HasSuffix(got, "|"+kept) {
			t.Errorf("con el documento quedó %q", got)
		}
		if got := textOf(s.Replace(copyOf(doc), mark, nil)); !strings.Contains(got, "|[^1]: Nota de A.|") || !strings.HasSuffix(got, "|"+kept) {
			t.Errorf("con una copia quedó %q", got)
		}
		// Copiado antes de Resolve es un documento más.
		for _, d := range []*ast.AST{doc, copyOf(doc)} {
			html := renderer.GenerateDocumentHTML(d, renderer.DocumentHTMLOptions{Footnotes: true}, nil)
			for _, text := range []string{"Nota de A.", strings.TrimPrefix(kept, "[^1]: ")} {
				if n := strings.Count(html, text); n != 1 {
					t.Errorf("%q sale %d veces en el HTML", text, n)
				}
			}
		}
	}

	// Un documento repetido entero son los mismos elementos.
	doc := join("Cap B.\n")
	doc.ContentBlocks = append(doc.ContentBlocks, doc.ContentBlocks[0])
	if got := textOf(footnotes.Resolve(doc).Replace(doc, mark, nil)); got != "Cap A!.|Cap B.|Cap A!." {
		t.Errorf("repetido quedó %q", got)
	}
	// En otra posición no hay duda de cuál es la copia.
	doc = join("Cap B.\n\nOtro.\n\n[^1]: Nota de B.\n")
	if got := textOf(footnotes.Resolve(doc).Replace(copyOf(doc), mark, nil)); got != "Cap A!.|Cap B.|Otro.|[^1]: Nota de B." {
		t.Errorf("en otra posición quedó %q", got)
	}
}

func TestLabelKey(t *testing.T) {
	for _, pair := range [][2]string{{"Nota", "nota"}, {"CAFE\u0301", "café"}, {"STRASSE", "straße"}} {
		if footnotes.LabelKey(pair[0]) != footnotes.LabelKey(pair[1]) {
			t.Errorf("%q y %q son distintas", pair[0], pair[1])
		}
	}
	if footnotes.LabelKey("1") == footnotes.LabelKey("1'") {
		t.Error("1 y 1' son iguales")
	}
}

func TestDefinitionSource(t *testing.T) {
	label, paragraphs, ok := footnotes.ParseDefinition("[^x]: Uno.\n\nDos.")
	if !ok || label != "x" || !slices.Equal(paragraphs, []string{"Uno.", "Dos."}) {
		t.Errorf("%q %q %v", label, paragraphs, ok)
	}
	if got := footnotes.Source("[^x]: Uno.\n\nDos."); got != "[^x]: Uno.\n\n    Dos." {
		t.Errorf("%q", got)
	}
}

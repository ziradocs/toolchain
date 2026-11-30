// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/internal/elements"
	"go.ziradocs.com/core/v2/util"
)

// flexBlock es lo que estas pruebas leen de un bloque: su título y sus
// elementos, cada uno como "tipo:contenido".
type flexBlock struct {
	title    string
	elements []string
}

func flexBlocks(doc *ast.AST) []flexBlock {
	var out []flexBlock
	for _, b := range doc.ContentBlocks {
		fb := flexBlock{title: b.Title + b.Heading}
		for _, el := range b.Elements {
			switch e := el.(type) {
			case *ast.MathElement:
				fb.elements = append(fb.elements, "math:"+e.Content)
			case *ast.TextElement:
				fb.elements = append(fb.elements, "text:"+e.Content)
			default:
				fb.elements = append(fb.elements, string(el.GetType()))
			}
		}
		out = append(out, fb)
	}
	return out
}

func parseFlexSource(t *testing.T, src, file string, normalize bool) (*ast.AST, []diagnostics.Diagnostic) {
	t.Helper()
	p := New(util.NewNoop())
	p.SetNormalization(normalize)
	var doc *ast.AST
	var diags []diagnostics.Diagnostic
	if strings.HasSuffix(file, ".slidelang") {
		doc, diags = p.Parse(src, file)
	} else {
		doc, diags = p.ParseDocument(src, file)
	}
	if doc == nil {
		t.Fatalf("%s: parse returned nil", file)
	}
	return doc, diags
}

// flexSources arma la misma fuente como presentación (auto y flex), como
// Markdown sin front matter y como documento con front matter, en LF y CRLF.
func flexSources(body string) map[string]string {
	out := map[string]string{
		"auto.slidelang": "---\ntitle: T\n---\n\n" + body,
		"flex.slidelang": "---\ntitle: T\nmode: flex\n---\n\n" + body,
		"doc.md":         body,
		"doc.doclang":    "---\ntitle: T\n---\n\n" + body,
	}
	all := map[string]string{}
	for name, src := range out {
		all[name] = src
		all["crlf-"+name] = strings.ReplaceAll(src, "\n", "\r\n")
	}
	return all
}

// Una línea que abre con "$$" y tiene otro "$$" es una fórmula de una línea,
// que cierra en su último "$$"; lo que sigue es un párrafo, como en Markdown y
// en MathJax. Hasta v2.63.0 tenía que terminar en "$$", y "$$E = mc^2$$." (lo
// que escribe un modelo al generar una presentación) abría una fórmula sin
// cierre que se tragaba las láminas de abajo, sin aviso, y fmt fallaba.
func TestFlexOneLineFormulaWithTextAfter(t *testing.T) {
	for _, tc := range []struct{ line, text string }{
		{"$$E = mc^2$$.", "."},
		{"$$E = mc^2$$,", ","},
		{"$$E = mc^2$$;", ";"},
		{"$$E = mc^2$$ y texto", "y texto"},
		{"$$ E = mc^2 $$ .", "."},
	} {
		body := "# Energía\n\nLa ecuación:\n\n" + tc.line + "\n\n# Fuerza\n\nTexto.\n"
		for file, src := range flexSources(body) {
			for _, normalize := range []bool{true, false} {
				doc, diags := parseFlexSource(t, src, file, normalize)
				blocks := flexBlocks(doc)
				if len(blocks) != 2 || blocks[1].title != "Fuerza" {
					t.Errorf("%q in %s (normalize=%v): blocks %+v", tc.line, file, normalize, blocks)
					continue
				}
				got := strings.Join(blocks[0].elements, " | ")
				if want := "text:La ecuación: | math:E = mc^2 | text:" + tc.text; got != want {
					t.Errorf("%q in %s (normalize=%v): elements %q, want %q", tc.line, file, normalize, got, want)
				}
				for _, d := range diags {
					if d.RuleID == elements.UnclosedMathRuleID || d.IsError() {
						t.Errorf("%q in %s (normalize=%v): %s", tc.line, file, normalize, d.Message)
					}
				}
			}
		}
	}
}

// El texto después del "$$" de cierre es el principio de un párrafo, que sigue
// en la línea de abajo como cualquier otro.
func TestFlexOneLineFormulaTextContinuesOnTheNextLine(t *testing.T) {
	body := "# Energía\n\n$$E = mc^2$$, donde $E$ es\nla energía.\n\nFin.\n"
	for file, src := range flexSources(body) {
		doc, _ := parseFlexSource(t, src, file, true)
		blocks := flexBlocks(doc)
		got := strings.Join(blocks[0].elements, " | ")
		if want := "math:E = mc^2 | text:, donde $E$ es la energía. | text:Fin."; got != want {
			t.Errorf("%s: elements %q, want %q", file, got, want)
		}
	}
}

// Lo que ya era una fórmula de una línea lee lo mismo: el último "$$" la
// cierra, y "$$$$" sigue abriendo una sin math-source-v1.
func TestFlexOneLineFormulaKeepsTheOldForms(t *testing.T) {
	for line, want := range map[string]string{
		"$$x$$":            "math:x",
		"$$ x $$":          "math:x",
		"$$a$$ + $$b$$":    "math:a$$ + $$b",
		"$$$$$$":           "math:$$",
		"$$$$\nx\n$$":      "math:$$\nx",
		"$$ a\nb $$":       "math:a\nb",
		"$$\n\nx\n\ny\n$$": "math:x\n\ny",
	} {
		doc, _ := parseFlexSource(t, "# S\n\n"+line+"\n\nFin.\n", "d.md", false)
		blocks := flexBlocks(doc)
		if got := strings.Join(blocks[0].elements, " | "); got != want+" | text:Fin." {
			t.Errorf("%q: elements %q, want %q", line, got, want+" | text:Fin.")
		}
	}
}

// Con math-source-v1 la línea se lee como se escribió: "$$x$$." no cierra
// (como una línea de cierre "x $$." tampoco), y es el error de una fórmula sin
// cierre, que ya no se traga la lámina siguiente.
func TestFlexLiteralOneLineFormulaWithTextAfter(t *testing.T) {
	src := "---\ntitle: T\nast_capabilities:\n  - math-source-v1\n---\n\n# Energía\n\n$$E = mc^2$$.\n\n# Fuerza\n\nTexto.\n"
	for _, crlf := range []bool{false, true} {
		in := src
		if crlf {
			in = strings.ReplaceAll(in, "\n", "\r\n")
		}
		doc, diags := parseFlexSource(t, in, "s.slidelang", true)
		blocks := flexBlocks(doc)
		if len(blocks) != 2 || blocks[1].title != "Fuerza" || strings.Join(blocks[0].elements, " | ") != "math:E = mc^2$$." {
			t.Errorf("crlf=%v: blocks %+v", crlf, blocks)
		}
		found := false
		for _, d := range diags {
			if d.IsError() && strings.Contains(d.Message, "literal math requires a closing delimiter") && d.Position.Line == 9 {
				found = true
			}
		}
		if !found {
			t.Errorf("crlf=%v: no closing-delimiter error on line 9: %+v", crlf, diags)
		}
	}
}

// Una fórmula $$ o <<math>> de flex que no llega a su cierre ya no se traga
// las láminas o secciones de abajo: termina antes del primer "# " o "## " (en
// una presentación abren la lámina siguiente; en un documento la sección o la
// subsección), sin las líneas en blanco de antes, y avisa MATH002 en la línea
// que la abre. Hasta v2.63.0 llegaba al siguiente "---" o al final, sin aviso.
// Una fórmula que llega a su cierre conserva sus líneas, como un cuerpo strict
// que cierra (#582).
func TestFlexUnclosedFormulaStopsAtTheNextSlideOrSection(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		formula    string
		where      string
	}{
		{"$$ before #", "# Energía\n\n$$\nE = mc^2\n\n# Fuerza\n\nTexto.\n", "math:E = mc^2", "the next heading (# Fuerza)"},
		{"$$ x before #", "# Energía\n\n$$ E\n= mc^2\n\n# Fuerza\n\nTexto.\n", "math:E\n= mc^2", "the next heading (# Fuerza)"},
		{"<<math>> before #", "# Energía\n\n<<math>>\nE = mc^2\n\n# Fuerza\n\nTexto.\n", "math:E = mc^2", "the next heading (# Fuerza)"},
	} {
		for file, src := range flexSources(tc.body) {
			for _, normalize := range []bool{true, false} {
				doc, diags := parseFlexSource(t, src, file, normalize)
				blocks := flexBlocks(doc)
				if len(blocks) != 2 || blocks[1].title != "Fuerza" || strings.Join(blocks[1].elements, " | ") != "text:Texto." {
					t.Errorf("%s in %s (normalize=%v): blocks %+v", tc.name, file, normalize, blocks)
					continue
				}
				if got := strings.Join(blocks[0].elements, " | "); got != tc.formula {
					t.Errorf("%s in %s (normalize=%v): elements %q, want %q", tc.name, file, normalize, got, tc.formula)
				}
				var warnings []diagnostics.Diagnostic
				for _, d := range diags {
					if d.RuleID == elements.UnclosedMathRuleID {
						warnings = append(warnings, d)
					}
				}
				line := 0
				for i, l := range strings.Split(src, "\n") {
					if l = strings.TrimSpace(l); line == 0 && (strings.HasPrefix(l, "$$") || l == "<<math>>") {
						line = i + 1
					}
				}
				if len(warnings) != 1 || warnings[0].Position.Line != line || warnings[0].Severity != diagnostics.Warning ||
					!strings.Contains(warnings[0].Message, tc.where) {
					t.Errorf("%s in %s (normalize=%v): want one MATH002 on line %d naming %q, got %+v", tc.name, file, normalize, line, tc.where, warnings)
				}
			}
		}
	}
}

// En una presentación un "## " también abre la lámina siguiente, y en un
// documento la subsección: la fórmula sin cierre termina ahí en los dos.
func TestFlexUnclosedFormulaStopsAtASubheading(t *testing.T) {
	body := "# Energía\n\n$$\nE = mc^2\n\n## Fuerza\n\nTexto.\n"
	for file, src := range flexSources(body) {
		doc, _ := parseFlexSource(t, src, file, true)
		var all []string
		for _, b := range flexBlocks(doc) {
			all = append(all, b.title+"{"+strings.Join(b.elements, " | ")+"}")
		}
		got := strings.Join(all, " ")
		want := "Energía{math:E = mc^2} Fuerza{text:Texto.}"
		if !strings.HasSuffix(file, ".slidelang") {
			want = `Energía{math:E = mc^2 | text:<h2 id="fuerza">Fuerza</h2> | text:Texto.}`
		}
		if got != want {
			t.Errorf("%s: %s, want %s", file, got, want)
		}
	}
}

// Sin un límite antes, la fórmula sin cierre llega al "---" o al final, como
// antes, sin las líneas en blanco del final, y también avisa.
func TestFlexUnclosedFormulaAtTheEndOrBeforeASeparator(t *testing.T) {
	for body, where := range map[string]string{
		"# Energía\n\n$$\nE = mc^2\n\n":                  "the end of what contains it",
		"# Energía\n\n$$\nE = mc^2\n\n---\n\nTexto.\n":   "the next ---",
		"# Energía\n\n<<math>>\nE = mc^2\n\n":            "the end of what contains it",
		"# Energía\n\n<<math>>\nE = mc^2\n---\nTexto.\n": "the next ---",
	} {
		doc, diags := parseFlexSource(t, body, "d.md", false)
		blocks := flexBlocks(doc)
		if got := blocks[0].elements[0]; got != "math:E = mc^2" {
			t.Errorf("%q: first element %q", body, got)
		}
		n := 0
		for _, d := range diags {
			if d.RuleID == elements.UnclosedMathRuleID && strings.Contains(d.Message, where) && d.Position.Line == 3 {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%q: want one MATH002 naming %q on line 3, got %+v", body, where, diags)
		}
	}
}

// Una fórmula que llega a su cierre conserva sus líneas aunque haya un "# " o
// un "## " adentro, y no avisa.
func TestFlexClosedFormulaKeepsItsHeadingLines(t *testing.T) {
	for _, body := range []string{
		"# S\n\n$$\nq\n## B\n$$\n\nFin.\n",
		"# S\n\n$$\nq\n# B\nr $$\n\nFin.\n",
		"# S\n\n<<math>>\nq\n## B\n<<end>>\n\nFin.\n",
	} {
		for file, src := range flexSources(body) {
			doc, diags := parseFlexSource(t, src, file, false)
			blocks := flexBlocks(doc)
			if len(blocks) != 1 || len(blocks[0].elements) != 2 || !strings.HasPrefix(blocks[0].elements[0], "math:q\n") {
				t.Errorf("%q in %s: blocks %+v", body, file, blocks)
			}
			for _, d := range diags {
				if d.RuleID == elements.UnclosedMathRuleID {
					t.Errorf("%q in %s: %s", body, file, d.Message)
				}
			}
		}
	}
}

// Dos fórmulas seguidas con puntuación: el párrafo del texto de la primera
// termina en la línea que abre con "$$", que es la segunda fórmula. Lo que
// sigue al "$$" y abre otro elemento es ese elemento; un "---" o un "***" no
// queda.
func TestFlexOneLineFormulaTextBeforeAnotherFormulaOrElement(t *testing.T) {
	for line, want := range map[string]string{
		"$$a = b$$,\n$$c = d$$.": "math:a = b | text:, | math:c = d | text:. | text:Fin.",
		"$$x$$ - a":              "math:x | points | text:Fin.",
		"$$x$$ > q":              "math:x | quote | text:Fin.",
		"$$x$$ | a | b |":        "math:x | table | text:Fin.",
		"$$x$$ 1. uno":           "math:x | points | text:Fin.",
		"$$x$$ ***":              "math:x | text:Fin.",
		"$$x$$ ---":              "math:x | text:Fin.",
		// El último "$$" de la línea la cierra, como "$$a$$ + $$b$$".
		"$$x$$ $$y": "math:x$$ | text:y | text:Fin.",
	} {
		for file, src := range flexSources("# S\n\n" + line + "\n\nFin.\n") {
			doc, _ := parseFlexSource(t, src, file, true)
			blocks := flexBlocks(doc)
			if got := strings.Join(blocks[0].elements, " | "); got != want {
				t.Errorf("%q in %s: elements %q, want %q", line, file, got, want)
			}
		}
	}
}

// Una línea de cierre que empieza con "$$" cierra el bloque, y lo que sigue al
// "$$" se lee como lo que sigue a una fórmula de una línea: "$$." y "$$,"
// cerraban solo si la línea terminaba en "$$", y si no, el bloque llegaba a la
// línea que abría una fórmula de más abajo y se tragaba las láminas de en
// medio, sin aviso. Una fórmula de una línea más abajo ("$$ F $$") detiene un
// bloque sin cierre en vez de cerrarlo.
func TestFlexClosingLineWithTextAfter(t *testing.T) {
	for body, want := range map[string]string{
		"# A\n\n$$\nE = mc^2\n$$.\n\n# B\n\nTexto B.\n\n# C\n\n$$\nF = ma\n$$\n": "A{math:E = mc^2 | text:.} B{text:Texto B.} C{math:F = ma}",
		"# A\n\n$$\nE = mc^2\n$$,\n\n# B\n\nTexto B.\n\n# C\n\n$$F = ma$$\n":     "A{math:E = mc^2 | text:,} B{text:Texto B.} C{math:F = ma}",
		"# A\n\n$$\nE = mc^2\n$$, donde E\nes la energía.\n\nFin.\n":             "A{math:E = mc^2 | text:, donde E es la energía. | text:Fin.}",
		"# A\n\n$$x$$.\n\n$$\ny\n\n# B\n\nTexto B.\n\n# C\n\n$$ F $$\n":          "A{math:x | text:. | math:y} B{text:Texto B.} C{math:F}",
		"# A\n\n$$\ny\n$$ F $$\n\nFin.\n":                                        "A{math:y | math:F | text:Fin.}",
	} {
		for file, src := range flexSources(body) {
			doc, diags := parseFlexSource(t, src, file, true)
			var all []string
			for _, b := range flexBlocks(doc) {
				all = append(all, b.title+"{"+strings.Join(b.elements, " | ")+"}")
			}
			got := strings.Join(all, " ")
			if got != want {
				t.Errorf("%q in %s:\n got %s\nwant %s", body, file, got, want)
			}
			closed := !strings.Contains(body, "$$\ny\n")
			for _, d := range diags {
				if d.RuleID == elements.UnclosedMathRuleID && closed {
					t.Errorf("%q in %s: %s", body, file, d.Message)
				}
			}
		}
	}
}

// El texto después de una fórmula de una línea no se traga un "---" ni un
// "# " o "## " de la línea de abajo: en una presentación son la lámina
// siguiente.
func TestFlexTextAfterFormulaStopsAtTheNextSlide(t *testing.T) {
	for _, next := range []string{"---\n# B", "# B", "## B"} {
		body := "# A\n\n$$E = mc^2$$.\n" + next + "\n\nTexto B.\n"
		src := "---\ntitle: T\n---\n\n" + body
		doc, _ := parseFlexSource(t, src, "s.slidelang", true)
		var all []string
		for _, b := range flexBlocks(doc) {
			all = append(all, b.title+"{"+strings.Join(b.elements, " | ")+"}")
		}
		if got, want := strings.Join(all, " "), "A{math:E = mc^2 | text:.} B{text:Texto B.}"; got != want {
			t.Errorf("%q: %s, want %s", next, got, want)
		}
	}
}

// MATH002 va en la columna del "$$" o del "<<math>>", que puede ir sangrado.
func TestFlexUnclosedFormulaWarningColumn(t *testing.T) {
	_, diags := parseFlexSource(t, "# A\n\n  $$\n  x\n\n# B\n\nT.\n", "d.md", false)
	for _, d := range diags {
		if d.RuleID == elements.UnclosedMathRuleID {
			if d.Position.Line != 3 || d.Position.Column != 3 {
				t.Errorf("MATH002 at %d:%d, want 3:3", d.Position.Line, d.Position.Column)
			}
			return
		}
	}
	t.Errorf("no MATH002: %+v", diags)
}

// Un <!-- node-id --> encima de "$$E = mc^2$$." es de la fórmula: lo que sigue
// al "$$" empieza en la misma línea, en otra columna, y queda sin identidad.
// Antes de esto el build fallaba con "ambiguous node-id".
func TestFlexNodeIDAboveAFormulaWithTextAfter(t *testing.T) {
	for file, src := range flexSources("# Doc\n\n<!-- node-id: n1 -->\n$$E = mc^2$$.\n\n## Sec\n\nTexto.\n") {
		if strings.Contains(file, "auto") {
			// En modo auto el front matter normalizado ya rechaza un node-id,
			// también sin fórmula ("ambiguous after source normalization").
			continue
		}
		doc, diags := parseFlexSource(t, src, file, true)
		for _, d := range diags {
			if d.IsError() {
				t.Errorf("%s: %s", file, d.Message)
			}
		}
		var ids []string
		_ = ast.Walk(doc, func(n ast.Node) error {
			if m, ok := n.(*ast.MathElement); ok {
				ids = append(ids, "math:"+m.GetNodeID())
			}
			if x, ok := n.(*ast.TextElement); ok && x.Content == "." {
				ids = append(ids, "text:"+x.GetNodeID())
			}
			return nil
		})
		if got := strings.Join(ids, " "); got != "math:n1 text:" {
			t.Errorf("%s: ids %q", file, got)
		}
	}
}

// Dentro de un bloque $$ abierto, una línea que empieza con "$$" lo cierra
// siempre, y lo que sigue es el texto de después de la fórmula, sea prosa o
// no: ni la primera palabra ni los caracteres distinguen "$$ E = energía, m =
// masa." (prosa) de "$$ E = mc^2" (una fórmula), y en la revisión de #595 una
// regla que intentaba distinguirlas abría fórmulas que se tragaban láminas.
// Solo una fórmula de una línea ("$$ F $$") detiene el bloque (MATH002).
func TestFlexDollarLineAlwaysClosesAnOpenBlock(t *testing.T) {
	tails := []string{
		"$$.", "$$, donde $\\alpha$ es la constante", "$$ y $x_i$ son las muestras", "$$ (1)", "$$ (ecuación 1)",
		"$$ — fin", "$$ en unidades del SI", "$$ 100% de las veces", "$$ donde $E$ es la energía",
		"$$ con $c = 3 \\times 10^8$ m/s.", "$$ donde E = energía y m = masa.", "$$ donde x_i es la muestra",
		"$$ (donde E > 0)", "$$ -> resultado", "$$ <- ojo", "$$ … | importante", "$$ = 42", "$$ \\quad",
		// Las siete de la segunda revisión de #595, que una regla por la
		// primera palabra o por LaTeX abría.
		"$$ E = energía, m = masa.", "$$ x_i es la muestra.", "$$ \\text{donde } E \\text{ es la energía}",
		"$$ \\text{(1)}", "$$ \\tag{1}", "$$ \\quad x = 1", "$$ a + b",
		// Y las que abren una fórmula en una línea propia: también cierran.
		"$$ \\begin{aligned}", "$$x = 1", "$$ E = mc^2", "$$ ROI = \\frac{a}{b}", "$$ f(x) = x^2",
	}
	for _, tail := range tails {
		body := "# A\n\n$$\nE = mc^2\n" + tail + "\n\n# B\n\nTexto B.\n\n# C\n\n$$\nF = ma\n$$\n\nFin.\n"
		want := "A{math:E = mc^2 | text:" + strings.TrimSpace(tail[2:]) + "} B{text:Texto B.} C{math:F = ma | text:Fin.}"
		if tail == "$$ … | importante" {
			// "… | importante" es una fila de tabla para TextParser: sigue
			// siendo lo de después de la fórmula, y no se pierde.
			want = ""
		}
		for file, src := range flexSources(body) {
			doc, diags := parseFlexSource(t, src, file, true)
			var all []string
			for _, b := range flexBlocks(doc) {
				all = append(all, b.title+"{"+strings.Join(b.elements, " | ")+"}")
			}
			got := strings.Join(all, " ")
			if want != "" && got != want || want == "" && !strings.HasSuffix(got, "B{text:Texto B.} C{math:F = ma | text:Fin.}") {
				t.Errorf("%q in %s:\n got %s\nwant %s", tail, file, got, want)
			}
			for _, d := range diags {
				if d.RuleID == elements.UnclosedMathRuleID {
					t.Errorf("%q in %s: %s", tail, file, d.Message)
				}
			}
		}
	}
	for t2, want := range map[string]bool{
		"$$.": true, "$$ \\begin{aligned}": true, "$$ E = energía, m = masa.": true,
		"$$ $$": false, "$$$$": false, "$$": false, "$$ x $$": false, "$$x$$.": false,
	} {
		if _, got := elements.DollarClosingTail(t2); got != want {
			t.Errorf("DollarClosingTail(%q) = %v, want %v", t2, got, want)
		}
	}
}

// q1 y q2 de la segunda revisión de #590 se leen como en a9c7037: el "$$" que
// abre la fórmula B cierra la A, que no tenía cierre, y lo que sigue es texto.
// Hace falta un "$$" sin cierre arriba, que ya es una entrada rota.
func TestFlexDollarLineWithLatexClosesTheBlockAbove(t *testing.T) {
	for body, want := range map[string]string{
		"# A\n\n$$\nE = mc^2\n\nTexto.\n\n$$ \\begin{aligned}\na &= b \\\\\nc &= d\n\\end{aligned} $$\n\nFin.\n": "math:E = mc^2\n\nTexto.\n | text:\\begin{aligned} a &= b \\\\ c &= d \\end{aligned} $$ | text:Fin.",
	} {
		for file, src := range flexSources(body) {
			doc, _ := parseFlexSource(t, src, file, false)
			if got := strings.Join(flexBlocks(doc)[0].elements, " | "); got != want {
				t.Errorf("%s: elements %q, want %q", file, got, want)
			}
		}
	}
}

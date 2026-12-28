// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"fmt"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// markdownCase es un documento, los elementos que da y cómo lo escribe fmt.
type markdownCase struct {
	name, source, outline, flex string
}

func parseMarkdown(t *testing.T, source string) *ast.AST {
	t.Helper()
	doc, diags := parser.New(util.NewNoop()).ParseDocument(source, "x.doclang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("%s\n%s", d, source)
		}
	}
	return doc
}

// runMarkdownCases comprueba cada caso, y que las dos salidas de fmt, la flex y
// la strict, se releen como el mismo documento y ya no cambian.
func runMarkdownCases(t *testing.T, cases []markdownCase) {
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := parseMarkdown(t, c.source)
			want := outline(doc)
			if want != c.outline {
				t.Errorf("elementos:\n%s\nquiero:\n%s", want, c.outline)
			}
			flex, err := FormatDocument(doc)
			if err != nil {
				t.Fatal(err)
			}
			if flex != c.flex {
				t.Errorf("fmt:\n%s\nquiero:\n%s", flex, c.flex)
			}
			strict, err := FormatDocumentStrict(doc)
			if err != nil {
				t.Fatal(err)
			}
			for _, out := range []struct {
				text   string
				format func(*ast.AST) (string, error)
			}{{flex, FormatDocument}, {strict, FormatDocumentStrict}} {
				again := parseMarkdown(t, out.text)
				if got := outline(again); got != want {
					t.Errorf("releído:\n%s\nquiero:\n%s\nfmt:\n%s", got, want, out.text)
				}
				if twice, err := out.format(again); err != nil || twice != out.text {
					t.Errorf("la segunda pasada cambia (%v):\n%s\nantes:\n%s", err, twice, out.text)
				}
			}
		})
	}
}

// outline resume los elementos de doc, uno por línea.
func outline(doc *ast.AST) string {
	var out []string
	var points func(items []ast.PointItem) string
	points = func(items []ast.PointItem) string {
		var parts []string
		for _, it := range items {
			s := fmt.Sprintf("%q", it.Content)
			if it.Task {
				s = "task:" + s
			}
			if it.Ordinal != nil {
				s = fmt.Sprintf("%d:%s", *it.Ordinal, s)
			}
			if len(it.SubPoints) > 0 {
				s += points(it.SubPoints)
			}
			parts = append(parts, s)
		}
		return "[" + strings.Join(parts, " ") + "]"
	}
	var tasks func(items []ast.ChecklistItem) string
	tasks = func(items []ast.ChecklistItem) string {
		var parts []string
		for _, it := range items {
			s := fmt.Sprintf("%v:%q", it.Checked, it.Content)
			if len(it.SubItems) > 0 {
				s += tasks(it.SubItems)
			}
			parts = append(parts, s)
		}
		return "[" + strings.Join(parts, " ") + "]"
	}
	for _, block := range doc.ContentBlocks {
		if title := block.Heading + block.Title; title != "" {
			out = append(out, "# "+title)
		}
		for _, el := range block.Elements {
			switch e := el.(type) {
			case *ast.PointsElement:
				out = append(out, e.ListType+points(e.Items))
			case *ast.ChecklistElement:
				out = append(out, "tasks"+tasks(e.Items))
			case *ast.TextElement:
				out = append(out, fmt.Sprintf("text%d %q", e.Level, e.Content))
			case *ast.QuoteElement:
				out = append(out, fmt.Sprintf("quote %q %q", e.Content, e.Author))
			case *ast.SpecialBlockElement:
				out = append(out, fmt.Sprintf("%s %q +%d", e.BlockType, e.Content, len(e.Elements)))
			case *ast.CodeElement:
				out = append(out, fmt.Sprintf("code %q", e.Content))
			default:
				out = append(out, string(el.GetType()))
			}
		}
	}
	return strings.Join(out, "\n")
}

// Un item menos sangrado que el primero es su hermano, como en CommonMark.
func TestFormatDocument_LessIndentedItem(t *testing.T) {
	runMarkdownCases(t, []markdownCase{
		{"números", "   1. uno\n2. dos\n   1. tres\n", `ordered[1:"uno" 2:"dos"[1:"tres"]]`, "1. uno\n2. dos\n   1. tres\n"},
		{"viñetas tras una línea en blanco", "  - uno\n\n- dos\n", `unordered["uno" "dos"]`, "- uno\n- dos\n"},
		{"tareas", "   - [ ] uno\n- [x] dos\n", `tasks[false:"uno" true:"dos"]`, "- [ ] uno\n- [x] dos\n"},
		{"tareas tras una línea en blanco", "  - [ ] uno\n\n- [x] dos\n  - [ ] tres\n", `tasks[false:"uno" true:"dos"[false:"tres"]]`, "- [ ] uno\n- [x] dos\n  - [ ] tres\n"},
	})
}

// Dos listas seguidas del mismo tipo se escriben con dos líneas en blanco: con
// una sola, al releerlas serían una lista.
func TestFormatDocument_AdjacentLists(t *testing.T) {
	runMarkdownCases(t, []markdownCase{
		{"números", "1. a\n\n\n1. b\n", "ordered[1:\"a\"]\nordered[1:\"b\"]", "1. a\n\n\n1. b\n"},
		{"viñetas y un separador", "- a\n\n---\n\n- b\n", "unordered[\"a\"]\nunordered[\"b\"]", "- a\n\n\n- b\n"},
		{"tareas", "- [ ] a\n\n\n- [ ] b\n", "tasks[false:\"a\"]\ntasks[false:\"b\"]", "- [ ] a\n\n\n- [ ] b\n"},
		{"otro delimitador", "1. a\n1) b\n", "ordered[1:\"a\"]\nordered[1:\"b\"]", "1. a\n\n1) b\n"},
		{"otro marcador", "1. a\n- b\n", "ordered[1:\"a\"]\nunordered[\"b\"]", "1. a\n\n- b\n"},
		{"una letra después", "1. a\n\n\na. b\n", "ordered[1:\"a\"]\ntext0 \"a. b\"", "1. a\n\n\na. b\n"},
	})
}

// Una lista con y sin casillas conserva el orden y los niveles: cada tramo de
// items que sólo tienen tareas es una lista de tareas. Una tarea que cuelga de
// una viñeta, o al revés, se queda en la lista de viñetas.
func TestFormatDocument_MixedTasks(t *testing.T) {
	runMarkdownCases(t, []markdownCase{
		{"empieza en tarea", "- [ ] a\n- b\n- [x] c\n", "tasks[false:\"a\"]\nunordered[\"b\"]\ntasks[true:\"c\"]", "- [ ] a\n- b\n- [x] c\n"},
		{"empieza en viñeta", "- a\n\n- [ ] b\n- [X] c\n  - [ ] d\n", "unordered[\"a\"]\ntasks[false:\"b\" true:\"c\"[false:\"d\"]]", "- a\n- [ ] b\n- [x] c\n  - [ ] d\n"},
		{"tarea bajo viñeta", "- a\n  - [ ] b\n  - c\n- [x] d\n", "unordered[\"a\"[task:\"[ ] b\" \"c\"]]\ntasks[true:\"d\"]", "- a\n  - [ ] b\n  - c\n- [x] d\n"},
		{"viñeta y número bajo tarea", "- [ ] a\n  - b\n- [ ] c\n  1. [x] d\n", `unordered[task:"[ ] a"["b"] task:"[ ] c"[1:task:"[x] d"]]`, "- [ ] a\n  - b\n- [ ] c\n  1. [x] d\n"},
		{"numerada", "1. [ ] a\n2. b\n", `ordered[1:task:"[ ] a" 2:"b"]`, "1. [ ] a\n2. b\n"},
		{"sigue en otra línea", "- [ ] a\n  sigue\n- [ ] b\nperezosa\n", `tasks[false:"a sigue" false:"b perezosa"]`, "- [ ] a sigue\n- [ ] b perezosa\n"},
		{"sin espacio", "-[ ] a\n-[x]b\n", `tasks[false:"a" true:"b"]`, "- [ ] a\n- [x] b\n"},
		{"un enlace no es una casilla", "- [x](u)\n- [x][r]\n- [ ]\n", `unordered["[x](u)" "[x][r]" "[ ]"]`, "- [x](u)\n- [x][r]\n- [ ]\n"},
		{"notas", "- [ ] a[^1]\n    [^1]: nota\n- b\n", "tasks[false:\"a[^1]\"]\nunordered[\"b\"]\ntext0 \"[^1]: nota\"", "- [ ] a[^1]\n- b\n\n[^1]: nota\n"},
	})
}

// Con nested-list-types-v1 las tareas se leen y se parten igual.
func TestFormatDocument_MixedTasksWithListTypes(t *testing.T) {
	const front = "---\nschema_version: 2.15.0\nast_capabilities: [nested-list-types-v1]\n---\n\n"
	for source, want := range map[string]string{
		"- [ ] a\n- b\n  1. c\n- [x] d\n": "tasks[false:\"a\"]\nunordered[\"b\"[1:\"c\"]]\ntasks[true:\"d\"]",
		"- a\n- [ ] b\n":                  "unordered[\"a\"]\ntasks[false:\"b\"]",
		" - [ ] a\n- [ ] b\n":             `tasks[false:"a" false:"b"]`,
		"-[ ] a\n- b\n":                   "tasks[false:\"a\"]\nunordered[\"b\"]",
	} {
		doc := parseMarkdown(t, front+source)
		if got := outline(doc); got != want {
			t.Errorf("%q:\n%s\nquiero:\n%s", source, got, want)
		}
		out, err := FormatDocument(doc)
		if err != nil {
			t.Fatal(err)
		}
		if got := outline(parseMarkdown(t, out)); got != want {
			t.Errorf("%q, releído:\n%s\nquiero:\n%s", source, got, want)
		}
		strict, err := FormatDocumentStrict(doc)
		if err != nil {
			t.Fatal(err)
		}
		if got := outline(parseMarkdown(t, strict)); got != want {
			t.Errorf("%q, releído en strict:\n%s\nquiero:\n%s", source, got, want)
		}
	}
}

// Un POINTS de un documento strict lee las tareas como la misma lista en flex.
// En una presentación son texto.
func TestStrictPointsTasks(t *testing.T) {
	const body = "  POINTS\n    - a\n      - [x] b\n    - [ ] c\n    - [x](u)\n  TEXT\n    d\n"
	doc := parseMarkdown(t, "---\nmode: strict\n---\n\nSECTION \"s\"\n"+body)
	want := "# s\nunordered[\"a\"[task:\"[x] b\"]]\ntasks[false:\"c\"]\nunordered[\"[x](u)\"]\ntext0 \"d\""
	if got := outline(doc); got != want {
		t.Errorf("%s\nquiero:\n%s", got, want)
	}
	deck, _ := parser.New(util.NewNoop()).Parse("---\nmode: strict\n---\n\nSLIDE content\n"+body, "x.slidelang")
	want = "unordered[\"a\"[\"[x] b\"] \"[ ] c\" \"[x](u)\"]\ntext0 \"d\""
	if got := outline(deck); got != want {
		t.Errorf("presentación:\n%s\nquiero:\n%s", got, want)
	}
}

// Un comentario de bloque es un solo elemento, con las líneas que ocupe, y lo
// que hay adentro no se lee.
func TestFormatDocument_BlockComments(t *testing.T) {
	const inside = "<!--\n# Título\n\n## Otro\n\n- a\n  - [ ] b\n\n```\ncerca\n\n[^1]: nota\n\n---\n:::\n| a | b |\nSECTION \"x\"\n-->"
	runMarkdownCases(t, []markdownCase{
		{"una línea", "Antes.\n<!-- c -->\nDespués.\n", "text0 \"Antes.\"\ntext0 \"<!-- c -->\"\ntext0 \"Después.\"", "Antes.\n\n<!-- c -->\n\nDespués.\n"},
		{"nada se lee adentro", "# T\n\nAntes.\n\n" + inside + "\n\nDespués[^1].\n\n[^1]: Nota.\n",
			"# T\ntext0 \"Antes.\"\n" + fmt.Sprintf("text0 %q", inside) + "\ntext0 \"Después[^1].\"\ntext0 \"[^1]: Nota.\"",
			"# T\n\nAntes.\n\n" + inside + "\n\nDespués[^1].\n\n[^1]: Nota.\n"},
		{"sangrado", "  <!--\n    a\n  -->\n", "text0 \"<!--\\n  a\\n-->\"", "<!--\n  a\n-->\n"},
		{"texto después del cierre", "<!-- a\nb --> c\nd\n", "text0 \"<!-- a\\nb --> c\"\ntext0 \"d\"", "<!-- a\nb --> c\n\nd\n"},
		{"a media línea es texto", "<!-- a --> b\nc <!-- d -->\n", "text0 \"<!-- a --> b c <!-- d -->\"", "<!-- a --> b c <!-- d -->\n"},
		{"sin cierre es texto", "<!-- a\n\n# T\n", "text0 \"<!-- a\"\n# T", "<!-- a\n\n# T\n"},
		{"en código", "```\n<!-- a\n```\n\nb -->\n", "code \"<!-- a\"\ntext0 \"b -->\"", "```\n<!-- a\n```\n\nb -->\n"},
	})
}

// Un comentario pegado a los items de una lista no la parte: sale después de
// ella, como una nota. Con una línea en blanco a cada lado separa dos listas.
func TestFormatDocument_CommentsInLists(t *testing.T) {
	runMarkdownCases(t, []markdownCase{
		{"entre números", "1. a\n<!-- c -->\n2. b\n", "ordered[1:\"a\" 2:\"b\"]\ntext0 \"<!-- c -->\"", "1. a\n2. b\n\n<!-- c -->\n"},
		{"blanco arriba", "1. a\n\n<!-- c -->\n2. b\n", "ordered[1:\"a\" 2:\"b\"]\ntext0 \"<!-- c -->\"", "1. a\n2. b\n\n<!-- c -->\n"},
		{"blanco abajo", "1. a\n<!-- c\n\nd -->\n\n2. b\n", "ordered[1:\"a\" 2:\"b\"]\ntext0 \"<!-- c\\n\\nd -->\"", "1. a\n2. b\n\n<!-- c\n\nd -->\n"},
		{"dentro del item", "1. a\n\n   <!-- c -->\n\n2. b\n", "ordered[1:\"a\" 2:\"b\"]\ntext0 \"<!-- c -->\"", "1. a\n2. b\n\n<!-- c -->\n"},
		{"sublista y tareas", "- [ ] a\n  <!-- c -->\n  - [ ] b\n<!-- d -->\n- [x] e\n", "tasks[false:\"a\"[false:\"b\"] true:\"e\"]\ntext0 \"<!-- c -->\"\ntext0 \"<!-- d -->\"", "- [ ] a\n  - [ ] b\n- [x] e\n\n<!-- c -->\n\n<!-- d -->\n"},
		{"separa dos listas", "- a\n\n<!-- c -->\n\n- b\n", "unordered[\"a\"]\ntext0 \"<!-- c -->\"\nunordered[\"b\"]", "- a\n\n<!-- c -->\n\n- b\n"},
		{"después de la lista", "- a\n<!-- c -->\nb\n", "unordered[\"a\"]\ntext0 \"<!-- c -->\"\ntext0 \"b\"", "- a\n\n<!-- c -->\n\nb\n"},
		{"con texto en su línea", "- a\n  <!-- c --> b\n- d\n", `unordered["a <!-- c --> b" "d"]`, "- a <!-- c --> b\n- d\n"},
		{"junto a una nota", "- a[^1]\n[^1]: nota\n<!-- c -->\n- b\n", "unordered[\"a[^1]\" \"b\"]\ntext0 \"[^1]: nota\"\ntext0 \"<!-- c -->\"", "- a[^1]\n- b\n\n[^1]: nota\n\n<!-- c -->\n"},
	})
}

// En un bloque ::: el comentario se queda en su Content, y no lo cierra lo que
// trae adentro.
func TestFormatDocument_CommentsInBlocks(t *testing.T) {
	runMarkdownCases(t, []markdownCase{
		{"prosa", ":::note\na\n<!--\n  :::\n\n## b\n---\n-->\nc\n:::\n", "note \"a\\n<!--\\n  :::\\n\\n## b\\n---\\n-->\\nc\" +0", ":::note\na\n<!--\n  :::\n\n## b\n---\n-->\nc\n:::\n"},
	})
}

// La normalización, que sólo corre completa cuando el documento parece escrito
// por una IA, no toca lo que hay en un comentario, y no comenta una línea del
// autor: un comentario no se dibuja.
func TestParseDocument_NormalizationAndComments(t *testing.T) {
	const comment = "<!--\n**Título:**\n\n\n\nSlide 1: a\n* b\n+ c\n[Imagen: d]\nCHART: e\n-->"
	source := "Slide 1: Introducción\n\n" + comment + "\n\nCHART: Ventas por región\n\nSlide 2: Cierre\n\n[Image: foto]\n"
	doc, _ := parser.New(util.NewNoop()).ParseDocument(source, "x.md")
	got := outline(doc)
	for _, want := range []string{fmt.Sprintf("text0 %q", comment), `text0 "CHART: Ventas por región"`} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %s en:\n%s", want, got)
		}
	}
}

// Dos espacios o una diagonal al final de una línea parten ahí su párrafo: el
// Content lleva "\\\n", y es lo que escribe fmt.
func TestFormatDocument_HardBreaks(t *testing.T) {
	runMarkdownCases(t, []markdownCase{
		{"dos espacios", "uno  \ndos\ntres   \ncuatro\n", "text0 \"uno\\\\\\ndos tres\\\\\\ncuatro\"", "uno\\\ndos tres\\\ncuatro\n"},
		{"diagonal", "uno\\\ndos\n", "text0 \"uno\\\\\\ndos\"", "uno\\\ndos\n"},
		{"al final del párrafo", "uno  \n\ndos\\\n\ntres\n", "text0 \"uno\"\ntext0 \"dos\\\\\"\ntext0 \"tres\"", "uno\n\ndos\\\n\ntres\n"},
		{"diagonal escapada", "uno\\\\\ndos\\\\  \ntres\n", "text0 \"uno\\\\\\\\ dos\\\\\\\\\\\\\\ntres\"", "uno\\\\ dos\\\\\\\ntres\n"},
		{"en un code span", "a `b  \nc\\\nd` e  \nf\n", "text0 \"a `b c\\\\ d` e\\\\\\nf\"", "a `b c\\ d` e\\\nf\n"},
		{"antes de otro bloque", "uno  \n- dos  \n\n> tres  \n", "text0 \"uno\"\nunordered[\"dos\"]\nquote \"tres\" \"\"", "uno\n\n- dos\n\n> tres\n"},
		{"br del autor", "uno<br>dos\n", "text0 \"uno<br>dos\"", "uno<br>dos\n"},
		{"items", "1. uno  \n   dos\n   - tres\\\n     cuatro\n2. cinco  \nseis\n", "ordered[1:\"uno\\\\\\ndos\"[\"tres\\\\\\ncuatro\"] 2:\"cinco\\\\\\nseis\"]",
			"1. uno\\\n   dos\n   - tres\\\n     cuatro\n2. cinco\\\n   seis\n"},
		{"tareas", "- [ ] uno  \n  dos\n  - [x] tres\\\n    cuatro\n", "tasks[false:\"uno\\\\\\ndos\"[true:\"tres\\\\\\ncuatro\"]]", "- [ ] uno\\\n  dos\n  - [x] tres\\\n    cuatro\n"},
		{"cita", "> uno  \n> dos\\\n> tres\n>\n> cuatro  \n", "quote \"uno\\\\\\ndos\\\\\\ntres\\n\\ncuatro\" \"\"", "> uno\\\n> dos\\\n> tres\n> \n> cuatro\n"},
		{"cita con lista y código", "> - uno  \n>   dos  \n> - tres\n>\n> ```\n> a  \n> b\n> ```\n", "quote \"- uno\\\\\\ndos\\n- tres\\n\\n```\\na\\nb\\n```\" \"\"", "> - uno\\\n> dos\n> - tres\n> \n> ```\n> a\n> b\n> ```\n"},
		{"nota", "a[^1]\n\n[^1]: uno  \n    dos\n\n    tres\\\n    cuatro\n", "text0 \"a[^1]\"\ntext0 \"[^1]: uno\\\\\\ndos\\n\\ntres\\\\\\ncuatro\"", "a[^1]\n\n[^1]: uno\\\n    dos\n\n    tres\\\n    cuatro\n"},
	})
}

// Con tipos de lista (nested-list-types-v1) y en strict, un item sólo sigue en
// la línea de abajo después de un salto forzado.
func TestParseDocument_HardBreaksInOneLineItems(t *testing.T) {
	typed := "---\nmode: flex\nschema_version: 2.15.0\nast_capabilities: [nested-list-types-v1]\n---\n\n"
	strict := "---\nmode: strict\n---\n\nSECTION \"s\"\n"
	for _, c := range []struct{ name, source, want string }{
		{"con tipos", typed + "- uno  \n  dos\n  1. tres\\\n     cuatro\n- cinco\n", "unordered[\"uno\\\\\\ndos\"[1:\"tres\\\\\\ncuatro\"] \"cinco\"]"},
		{"con tipos, salto suave", typed + "- uno\n  dos\n", "unordered[\"uno\"]\ntext0 \"dos\""},
		{"POINTS", strict + "  POINTS\n    - uno  \n      dos\n    - tres\n", "# s\nunordered[\"uno\\\\\\ndos\" \"tres\"]"},
		{"POINTS y lo que sigue", strict + "  POINTS\n    - uno\\\n  TEXT\n    dos  \n    - tres\n\n    cuatro\n", "# s\nunordered[\"uno\\\\\"]\ntext0 \"dos - tres cuatro\""},
		{"CHECKLIST", strict + "  CHECKLIST\n    [ ] uno  \n      dos\n      tres\n", "# s\ntasks[false:\"uno\\\\\\ndos tres\"]"},
	} {
		if got := outline(parseMarkdown(t, c.source)); got != c.want {
			t.Errorf("%s:\n%s\nquiero:\n%s", c.name, got, c.want)
		}
	}
}

// En strict los comentarios entre items van después de la lista, y entre
// elementos son su propio texto.
func TestFormatDocumentStrict_Comments(t *testing.T) {
	doc := parseMarkdown(t, "---\nmode: strict\n---\n\nSECTION \"s\"\n  <!-- a: b -->\n  POINTS\n    - uno\n    <!--\n      TEXT\n\n    -->\n    - dos\n  CHECKLIST\n    [ ] tres\n    <!-- c -->\n    [x] cuatro\n")
	want := "# s\ntext0 \"<!-- a: b -->\"\nunordered[\"uno\" \"dos\"]\ntext0 \"<!--\\n  TEXT\\n\\n-->\"\ntasks[false:\"tres\" true:\"cuatro\"]\ntext0 \"<!-- c -->\""
	if got := outline(doc); got != want {
		t.Errorf("%s\nquiero:\n%s", got, want)
	}
	out, err := FormatDocumentStrict(doc)
	if err != nil {
		t.Fatal(err)
	}
	if got := outline(parseMarkdown(t, out)); got != want {
		t.Errorf("releído:\n%s\nfmt:\n%s", got, out)
	}
}

// Una presentación une esas líneas con un espacio, como siempre.
func TestParsePresentation_NoCommonMarkdown(t *testing.T) {
	source := "---\nmode: flex\n---\n\n# T\n\nuno  \ndos\\\ntres\n<!-- c -->\n\n- a  \n  b\n\n> c  \n> d\n"
	doc, _ := parser.New(util.NewNoop()).Parse(source, "x.slidelang")
	want := "# T\ntext0 \"uno dos\\\\ tres <!-- c -->\"\nunordered[\"a b\"]\nquote \"c\\nd\" \"\""
	if got := outline(doc); got != want {
		t.Errorf("%s\nquiero:\n%s", got, want)
	}
}

// Un aviso de GitHub es el bloque ::: que le corresponde.
func TestFormatDocument_Alerts(t *testing.T) {
	runMarkdownCases(t, []markdownCase{
		{"los cinco tipos", "> [!NOTE]\n> a\n\n> [!TIP]\n> b\n\n> [!important]\n> c\n\n> [!WARNING]\n> d\n\n> [!CAUTION]\n> e\n",
			"note \"a\" +0\ntip \"b\" +0\ninfo \"c\" +0\nwarning \"d\" +0\ndanger \"e\" +0",
			":::note\na\n:::\n\n:::tip\nb\n:::\n\n:::info\nc\n:::\n\n:::warning\nd\n:::\n\n:::danger\ne\n:::\n"},
		{"varios párrafos y lista", "> [!NOTE]\n>\n> uno\n>\n> - dos\n>   - tres\n>\n", "note \"uno\\n\\n- dos\\n  - tres\" +0", ":::note\nuno\n\n- dos\n  - tres\n:::\n"},
		{"código", "> [!TIP]\n> uno\n> ```sh\n> ls\n> ```\n", "tip \"uno\\n```sh\\nls\\n```\" +2", ":::tip\nuno\n```sh\nls\n```\n:::\n"},
		{"línea vacía antes", ">\n> [!NOTE]\n> a\n", "note \"a\" +0", ":::note\na\n:::\n"},
		{"comentario sin cerrar", "> [!NOTE]\n> <!-- a\n\nb -->\n", "quote \"[!NOTE]\\n<!-- a\" \"\"\ntext0 \"b -->\"", "> [!NOTE]\n> <!-- a\n\nb -->\n"},
		{"tipo desconocido", "> [!OTRO]\n> a\n", "quote \"[!OTRO]\\na\" \"\"", "> [!OTRO]\n> a\n"},
		{"con texto en su línea", "> [!NOTE] a\n> b\n", "quote \"[!NOTE] a\\nb\" \"\"", "> [!NOTE] a\n> b\n"},
		{"sin cuerpo", "> [!NOTE]\n", "quote \"[!NOTE]\" \"\"", "> [!NOTE]\n"},
	})
	// Un cuerpo que cerraría el bloque se queda como cita.
	split := outline(parseMarkdown(t, "> [!NOTE]\n> a\n> :::\n> b\n\n> [!NOTE]\n> a\n> ---\n> b\n"))
	if want := "quote \"[!NOTE]\\na\\n:::\\nb\" \"\"\nquote \"[!NOTE]\\na\\n---\\nb\" \"\""; split != want {
		t.Errorf("%s\nquiero:\n%s", split, want)
	}
	doc := parseMarkdown(t, "uno\n\n> [!NOTE]\n> a\n> ### b\n")
	block := doc.ContentBlocks[0].Elements[1].(*ast.SpecialBlockElement)
	if line := block.Position.Line; line != 3 {
		t.Errorf("el aviso está en la línea %d", line)
	}
	if line := block.Elements[1].GetPosition().Line; line != 5 {
		t.Errorf("su encabezado está en la línea %d", line)
	}
}

// Un título subrayado es el mismo que con almohadillas: === abre una sección y
// --- una subsección.
func TestFormatDocument_UnderlinedHeadings(t *testing.T) {
	h2 := func(text, id string) string { return fmt.Sprintf("text2 %q", `<h2 id="`+id+`">`+text+"</h2>") }
	runMarkdownCases(t, []markdownCase{
		{"los dos niveles", "Uno\n===\n\na\n\nDos\n---\nb\n\nTres\n=\n", "# Uno\ntext0 \"a\"\n" + h2("Dos", "dos") + "\ntext0 \"b\"\n# Tres", "# Uno\n\na\n\n## Dos\n\nb\n\n# Tres\n"},
		{"varias líneas", "Uno  \ndos\\\ntres\n   -----\n", h2("Uno dos tres", "uno-dos-tres"), "## Uno dos tres\n"},
		{"debajo de otra cosa", "a\n\n---\n\n- b\n---\n> c\n---\n| d |\n|---|\n| e |\n---\n\nf\n",
			"text0 \"a\"\nunordered[\"b\"]\nquote \"c\" \"\"\ntable\ntext0 \"f\"", "a\n\n- b\n\n> c\n\n| d |\n|---|\n| e |\n\nf\n"},
		{"sin párrafo arriba", "===\n\n-----\n\na\n", "text0 \"===\"\ntext0 \"a\"", "===\n\na\n"},
		{"cuatro columnas", "a\n    ===\n", "text0 \"a ===\"", "a ===\n"},
		{"debajo de una nota", "a[^1]\n\n[^1]: b\n---\nc\n", "text0 \"a[^1]\"\ntext0 \"[^1]: b\"\ntext0 \"c\"", "a[^1]\n\n[^1]: b\n\nc\n"},
		{"tras un salto en una nota", "a[^1]\n\n[^1]: b  \n===\n", "text0 \"a[^1]\"\ntext0 \"[^1]: b ===\"", "a[^1]\n\n[^1]: b ===\n"},
	})
	doc := parseMarkdown(t, "---\nmode: flex\n---\n\na\n\nUno\n===\nb\n\nDos\ntres\n---\n")
	if p := doc.ContentBlocks[1].Position; p.Line != 7 {
		t.Errorf("la sección está en %v", p)
	}
	if p := doc.ContentBlocks[1].Elements[1].GetPosition(); p.Line != 11 {
		t.Errorf("la subsección está en %v", p)
	}
}

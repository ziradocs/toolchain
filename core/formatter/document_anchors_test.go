// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/formatter"
	"go.ziradocs.com/core/v2/internal/anchors"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/core/v2/xref"
)

// documentAnchors devuelve, en orden de documento, el id de cada sección y
// de cada encabezado de nivel 2-6, también los de un bloque :::.
func documentAnchors(doc *ast.AST) []string {
	sections := renderer.DocumentSectionAnchors(doc, true)
	var out []string
	anchors.WalkDocument(doc,
		func(i int, _ string) { out = append(out, sections[i]) },
		func(el ast.Element) {
			id, _ := anchors.HeadingID(el)
			out = append(out, id)
		})
	return out
}

func parseForFormat(t *testing.T, src string) *ast.AST {
	t.Helper()
	doc, diags := parser.New(util.NewNoop()).ParseDocument(src, "d.doclang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("parse error: %s\n%s", d.String(), src)
		}
	}
	return doc
}

// headingAnchorsOf parsea src y lo numera (xref.Transform), como hace
// doclang antes de dibujar: el id de cada sección cuenta solo las etiquetas
// numeradas (issue #554).
func headingAnchorsOf(t *testing.T, src string) []string {
	t.Helper()
	doc, err := xref.Transform(parseForFormat(t, src))
	if err != nil {
		t.Fatalf("xref: %v\n%s", err, src)
	}
	return documentAnchors(doc)
}

var strictIDLine = regexp.MustCompile(`(?m)^\s*id: (\S+)$`)

// declaredIDs son los `id:` que una salida strict escribe, en orden.
func declaredIDs(out string) []string {
	var ids []string
	for _, m := range strictIDLine.FindAllStringSubmatch(out, -1) {
		ids = append(ids, m[1])
	}
	return ids
}

// formatTwice formatea src, reparsea, vuelve a formatear y exige que la
// segunda salida sea igual a la primera y que los ids no cambien en ninguna
// de las dos vueltas.
func formatTwice(t *testing.T, src string, format func(*ast.AST) (string, error)) string {
	t.Helper()
	want := headingAnchorsOf(t, src)
	out, err := format(parseForFormat(t, src))
	if err != nil {
		t.Fatalf("formatear: %v\n%s", err, src)
	}
	if got := headingAnchorsOf(t, out); !reflect.DeepEqual(got, want) {
		t.Fatalf("ids tras formatear = %v, want %v\nfuente:\n%s\nsalida:\n%s", got, want, src, out)
	}
	again, err := format(parseForFormat(t, out))
	if err != nil {
		t.Fatalf("segunda vuelta: %v\n%s", err, out)
	}
	if again != out {
		t.Fatalf("fmt no es idempotente:\nprimera:\n%s\nsegunda:\n%s", out, again)
	}
	return out
}

// Issue #267: el id de un encabezado repetido (notas-2) es el que el parser
// deriva en esa posición, así que el formatter no lo trata como declarado.
// Strict no escribe un `id:` por él, flex con typed-headings-v1 lo puede
// escribir, y el documento reparseado conserva los mismos ids.
func TestFormatDocumentRepeatedHeadingsRoundTrip(t *testing.T) {
	const legacy = "# A\n\n## Notas\n\n# B\n\n## Notas\n\n# 概要\n\n## 日本語\n"
	const typed = "---\nast_capabilities: [typed-headings-v1]\n---\n" + legacy
	want := []string{"a", "notas", "b", "notas-2", "seccion", "seccion-2"}

	for name, src := range map[string]string{"legado": legacy, "typed": typed} {
		t.Run(name, func(t *testing.T) {
			if got := headingAnchorsOf(t, src); !reflect.DeepEqual(got, want) {
				t.Fatalf("ids del original = %v, want %v", got, want)
			}
			strict := formatTwice(t, src, formatter.FormatDocumentStrict)
			if ids := declaredIDs(strict); len(ids) > 0 {
				t.Errorf("strict escribió id: derivables %v:\n%s", ids, strict)
			}
			formatTwice(t, src, formatter.FormatDocument)
		})
	}
}

// Lo que el autor escribió con `id:` se conserva donde lo escribió, nada
// más, y fmt no cambia los ids ni la salida en una segunda vuelta (revisión
// de #267, P2).
func TestFormatDocumentStrictKeepsAuthorIDsWhereWritten(t *testing.T) {
	const fm = "---\nmode: strict\n---\n\n"
	sec := func(title string, props ...string) string {
		s := "SECTION \"" + title + "\"\n"
		for _, p := range props {
			s += "  " + p + "\n"
		}
		return s + "\n"
	}
	for _, tc := range []struct {
		name     string
		src      string
		ids      []string
		declared []string
	}{
		{"id del autor después de un derivado",
			fm + sec("Doc") + sec("Notas", "level: 2") + sec("Otra", "level: 2", "id: notas"),
			[]string{"doc", "notas-2", "notas"}, []string{"notas"}},
		{"id del autor en el segundo de dos iguales",
			fm + sec("Doc") + sec("Notas", "level: 2") + sec("Notas", "level: 2", "id: notas"),
			[]string{"doc", "notas-2", "notas"}, []string{"notas"}},
		{"dos id del autor iguales",
			fm + sec("Doc") + sec("Notas", "level: 2", "id: notas") + sec("Notas", "level: 2", "id: notas"),
			[]string{"doc", "notas", "notas"}, []string{"notas", "notas"}},
		{"id del autor derivable",
			fm + sec("Doc") + sec("Notas", "level: 2", "id: notas"),
			[]string{"doc", "notas"}, nil},
		{"id del autor no derivable",
			fm + sec("Doc") + sec("Instalación", "level: 2", "id: install"),
			[]string{"doc", "install"}, []string{"install"}},
		{"id del autor contra una sección",
			fm + sec("Notas") + sec("Otra", "level: 2", "id: notas"),
			[]string{"notas-2", "notas"}, []string{"notas"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := headingAnchorsOf(t, tc.src); !reflect.DeepEqual(got, tc.ids) {
				t.Fatalf("ids del original = %v, want %v", got, tc.ids)
			}
			out := formatTwice(t, tc.src, formatter.FormatDocumentStrict)
			if got := declaredIDs(out); !reflect.DeepEqual(got, tc.declared) {
				t.Errorf("id: escritos = %v, want %v\n%s", got, tc.declared, out)
			}
		})
	}
}

// Un AST de antes de #267, que llega por JSON con dos `notas`, se formatea
// como en flex: los dos encabezados se vuelven a derivar y el reparseo los
// desduplica. Un anchor que no se deriva del texto sí se declara.
func TestFormatDocumentStrictDecodedPre267AST(t *testing.T) {
	old := parseForFormat(t, "# A\n\n## Notas\n\n# B\n\n## Notas\n\n## Instalación\n")
	// Así lo dejaba el CLI viejo: el segundo encabezado con el id del
	// primero, y uno con un id que no sale de su texto.
	retarget := func(el ast.Element, id string) {
		h := el.(*ast.TextElement)
		h.Content = strings.Replace(h.Content, `id="`+h.HeadingAnchor+`"`, `id="`+id+`"`, 1)
	}
	retarget(old.ContentBlocks[1].Elements[0], "notas")
	retarget(old.ContentBlocks[1].Elements[1], "install")
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := ast.DecodeAST(raw)
	if err != nil {
		t.Fatal(err)
	}
	for name, format := range map[string]func(*ast.AST) (string, error){
		"strict": formatter.FormatDocumentStrict,
		"flex":   formatter.FormatDocument,
	} {
		t.Run(name, func(t *testing.T) {
			out, err := format(decoded)
			if err != nil {
				t.Fatalf("formatear: %v", err)
			}
			want := []string{"a", "notas", "b", "notas-2", "instalacion"}
			if name == "strict" {
				want[4] = "install"
				if got := declaredIDs(out); !reflect.DeepEqual(got, []string{"install"}) {
					t.Errorf("id: escritos = %v\n%s", got, out)
				}
			}
			if got := headingAnchorsOf(t, out); !reflect.DeepEqual(got, want) {
				t.Errorf("ids tras formatear = %v, want %v\n%s", got, want, out)
			}
		})
	}
}

// Revisión de #267, P1: un bloque ::: con un encabezado adentro se relee
// aislado (con un `# x` de envoltorio), y ahí el anchor del encabezado sale
// de otra cuenta que la del documento. fmt no debe rechazarlo por eso, con o
// sin repetidos, legado o typed. En strict documental el cuerpo de un :::
// es texto (un `### X` adentro no es un encabezado), así que ahí se prueba
// que un bloque así junto a encabezados repetidos y `id:` del autor tampoco
// se rechace; transpilar a strict un bloque de flex con un encabezado
// adentro se rechaza igual que antes de #267.
func TestFormatDocumentSpecialBlockWithHeading(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{"sin repetidos", "# Intro\n\n:::note\n### X\n\ncuerpo\n:::\n"},
		{"repetido con el de afuera", "# A\n\n## Notas\n\n:::note\n### Notas\n\ncuerpo\n:::\n"},
		{"igual al título del envoltorio", "# Doc\n\n:::note\n### X\n\ncuerpo\n:::\n\n## X\n"},
		{"dos bloques", "# A\n\n:::note\n### Notas\n\nuno\n:::\n\n:::tip\n### Notas\n\ndos\n:::\n"},
		{"sin letras", "# 概要\n\n:::note\n### 日本語\n\ncuerpo\n:::\n"},
	} {
		for _, typed := range []bool{false, true} {
			src := tc.src
			name := tc.name
			if typed {
				src = "---\nast_capabilities: [typed-headings-v1]\n---\n" + src
				name += " typed"
			}
			t.Run(name+" flex", func(t *testing.T) {
				out := formatTwice(t, src, formatter.FormatDocument)
				if !typed && out != tc.src {
					t.Errorf("flex cambió el documento:\n%s\nwant:\n%s", out, tc.src)
				}
			})
		}
	}
	for _, tc := range []struct {
		name string
		body string
	}{
		{"sin repetidos", "SECTION \"Intro\"\n  :::note\n  ### X\n\n  cuerpo\n  :::\n"},
		{"repetido con el de afuera", "SECTION \"A\"\n\nSECTION \"Notas\"\n  level: 2\n\n  :::note\n  ### Notas\n\n  cuerpo\n  :::\n"},
		{"repetido con un id del autor", "SECTION \"A\"\n\nSECTION \"Otra\"\n  level: 2\n  id: notas\n\n  :::note\n  ### Notas\n\n  cuerpo\n  :::\n"},
	} {
		for _, typed := range []bool{false, true} {
			src := "---\nmode: strict\n---\n\n" + tc.body
			name := tc.name
			if typed {
				src = "---\nmode: strict\nast_capabilities: [typed-headings-v1]\n---\n\n" + tc.body
				name += " typed"
			}
			t.Run(name+" strict", func(t *testing.T) {
				formatTwice(t, src, formatter.FormatDocumentStrict)
			})
		}
	}
}

// Transpilar a strict un bloque ::: de flex con un encabezado adentro se
// rechaza, como antes de #267: strict no lee un encabezado dentro de un
// bloque sin `typed`.
func TestFormatDocumentStrictRefusesFlexBlockHeading(t *testing.T) {
	_, err := formatter.FormatDocumentStrict(parseForFormat(t, "# Intro\n\n:::note\n### X\n\ncuerpo\n:::\n"))
	if err == nil || !strings.Contains(err.Error(), "special_block") {
		t.Fatalf("err = %v", err)
	}
}

// Ida y vuelta por fmt de documentos flex generados: preámbulo, secciones y
// encabezados de nivel 2-3, bloques ::: con un ### adentro, textos que
// chocan entre sí y con sus sufijos, y ecuaciones etiquetadas cuyo id a veces
// choca con un encabezado (issue #554). fmt no debe fallar, no debe cambiar
// ningún id y una segunda vuelta no debe cambiar nada.
func TestFormatDocumentRoundTripGenerated(t *testing.T) {
	texts := []string{"A", "A 2", "A-2", "Notas", "Notas 2", "x", "概要"}
	seed := uint32(1500)
	next := func(n int) int {
		seed = seed*1664525 + 1013904223
		return int(seed>>16) % n
	}
	failures := 0
	labels := docLabels{seed: 554}
	for round := 0; round < 1500; round++ {
		labels.reset()
		var b strings.Builder
		typed := next(4) == 0
		if typed {
			b.WriteString("---\nast_capabilities: [typed-headings-v1]\n---\n")
		}
		if next(3) == 0 {
			b.WriteString("Preámbulo.\n\n")
			if next(2) == 0 {
				b.WriteString("## " + texts[next(len(texts))] + "\n\n")
			}
		}
		for i, n := 0, 1+next(7); i < n; i++ {
			text := texts[next(len(texts))]
			switch k := next(5); {
			case i == 0 || k == 0:
				b.WriteString("# " + text + "\n\n")
			case k == 1:
				b.WriteString("## " + text + "\n\n")
			case k == 2:
				b.WriteString("### " + text + "\n\n")
			case k == 3:
				b.WriteString(":::note\n### " + text + "\n\ncuerpo\n:::\n\n")
			default:
				b.WriteString("Texto.\n\n")
			}
			labels.maybe(&b, "")
		}
		src := b.String()
		ok := t.Run(fmt.Sprintf("doc %d", round), func(t *testing.T) {
			formatTwice(t, src, formatter.FormatDocument)
			if !strings.Contains(src, ":::") {
				formatTwice(t, src, formatter.FormatDocumentStrict)
			}
		})
		if !ok {
			failures++
			if failures > 5 {
				t.Fatalf("demasiadas fallas")
			}
		}
	}
}

// Lo mismo en strict: secciones, encabezados con y sin `id:` del autor
// (repetidos, derivables y no, también iguales a una etiqueta), bloques :::
// cuyo cuerpo trae un `###` y ecuaciones etiquetadas.
func TestFormatDocumentStrictRoundTripGenerated(t *testing.T) {
	texts := []string{"A", "A 2", "Notas", "Notas 2", "x", "概要"}
	ids := []string{"a", "a-2", "notas", "notas-2", "otro"}
	seed := uint32(500)
	next := func(n int) int {
		seed = seed*1664525 + 1013904223
		return int(seed>>16) % n
	}
	failures := 0
	labels := docLabels{seed: 554}
	for round := 0; round < 500; round++ {
		labels.reset()
		var b strings.Builder
		b.WriteString("---\nmode: strict\n")
		if next(4) == 0 {
			b.WriteString("ast_capabilities: [typed-headings-v1]\n")
		}
		b.WriteString("---\n\n")
		for i, n := 0, 1+next(7); i < n; i++ {
			text := texts[next(len(texts))]
			level := 1
			if i > 0 {
				level = 1 + next(3)
			}
			fmt.Fprintf(&b, "SECTION %q\n", text)
			if level > 1 {
				fmt.Fprintf(&b, "  level: %d\n", level)
				if next(3) == 0 {
					fmt.Fprintf(&b, "  id: %s\n", ids[next(len(ids))])
				}
			}
			labels.maybe(&b, "  ")
			if next(3) == 0 {
				fmt.Fprintf(&b, "\n  :::note\n  ### %s\n\n  cuerpo\n  :::\n", texts[next(len(texts))])
			}
			b.WriteString("\n")
		}
		src := b.String()
		ok := t.Run(fmt.Sprintf("doc %d", round), func(t *testing.T) {
			formatTwice(t, src, formatter.FormatDocumentStrict)
		})
		if !ok {
			failures++
			if failures > 5 {
				t.Fatalf("demasiadas fallas")
			}
		}
	}
}

// Issue #554: un encabezado cuyo id chocaría con el de una etiqueta de
// referencia cruzada toma el sufijo al parsear (eq-euler-2), y el formatter
// repite esa cuenta: flex no lo rechaza por no poder declararlo, strict no
// escribe un `id:` que el autor no escribió, el documento reparseado tiene
// los mismos ids y una segunda vuelta no cambia nada. Un `id:` del autor
// igual a una etiqueta se conserva.
func TestFormatDocumentXrefLabelCollisionsRoundTrip(t *testing.T) {
	math := func(label string) string {
		return "<<math>>\nx = 1\nlabel: \"" + label + "\"\n<<end>>\n\n"
	}
	flex := "# Introducción\n\nVer \\ref{eq:euler}.\n\n## Eq Euler\n\n" + math("eq:euler") +
		"# Notas\n\n" + math("notas") + "## Notas\n\ny\n\n:::note\n### Eq Euler\n\ncuerpo\n:::\n"
	wantFlex := []string{"introduccion", "eq-euler-2", "notas-2", "notas-3", "eq-euler-3"}
	if got := headingAnchorsOf(t, flex); !reflect.DeepEqual(got, wantFlex) {
		t.Fatalf("ids del original = %v, want %v", got, wantFlex)
	}
	formatTwice(t, flex, formatter.FormatDocument)

	noBlock := strings.Split(flex, ":::note")[0]
	out := formatTwice(t, noBlock, formatter.FormatDocumentStrict)
	if ids := declaredIDs(out); len(ids) > 0 {
		t.Errorf("strict escribió id: derivables %v:\n%s", ids, out)
	}

	const strict = "---\nmode: strict\n---\n\nSECTION \"Doc\"\n\n  <<math>>\n    x = 1\n    label: \"notas\"\n  <<end>>\n\n" +
		"SECTION \"Otra\"\n  level: 2\n  id: notas\n\nSECTION \"Notas\"\n  level: 2\n\nSECTION \"Eq X\"\n  level: 3\n\n" +
		"  IMAGE \"a.png\" \"alt\"\n    label: \"eq:x\"\n"
	if got, want := headingAnchorsOf(t, strict), []string{"doc", "notas", "notas-2", "eq-x-2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ids del strict = %v, want %v", got, want)
	}
	out = formatTwice(t, strict, formatter.FormatDocumentStrict)
	if got := declaredIDs(out); !reflect.DeepEqual(got, []string{"notas"}) {
		t.Errorf("id: escritos = %v, want [notas]\n%s", got, out)
	}
}

// Un AST llegado por JSON trae el encabezado con el id de la etiqueta (uno
// de antes de #554). fmt no lo declara: como con el id repetido de un AST de
// antes de #267, el reparseo le da su sufijo.
func TestFormatDocumentDecodedPre554AST(t *testing.T) {
	old := parseForFormat(t, "# Doc\n\n## Eq Euler\n\n<<math>>\nx = 1\nlabel: \"eq:euler\"\n<<end>>\n")
	h := old.ContentBlocks[0].Elements[0].(*ast.TextElement)
	h.Content = strings.Replace(h.Content, `id="`+h.HeadingAnchor+`"`, `id="eq-euler"`, 1)
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := ast.DecodeAST(raw)
	if err != nil {
		t.Fatal(err)
	}
	for name, format := range map[string]func(*ast.AST) (string, error){
		"strict": formatter.FormatDocumentStrict,
		"flex":   formatter.FormatDocument,
	} {
		t.Run(name, func(t *testing.T) {
			out, err := format(decoded)
			if err != nil {
				t.Fatalf("formatear: %v", err)
			}
			if ids := declaredIDs(out); len(ids) > 0 {
				t.Errorf("id: escritos = %v\n%s", ids, out)
			}
			if got, want := headingAnchorsOf(t, out), []string{"doc", "eq-euler-2"}; !reflect.DeepEqual(got, want) {
				t.Errorf("ids tras formatear = %v, want %v\n%s", got, want, out)
			}
		})
	}
}

// docLabels agrega a un documento generado, a veces, una ecuación con una
// etiqueta de referencia cruzada que el documento no usó todavía, cuyo id
// choca o no con un encabezado (issue #554). Sale de su propia secuencia, así
// que los encabezados de cada documento generado son los de antes de #554.
type docLabels struct {
	seed uint32
	used map[string]bool
}

var docLabelNames = []string{"a", "a-2", "notas", "notas-2", "otro", "eq:x", "seccion"}

func (l *docLabels) next(n int) int {
	l.seed = l.seed*1664525 + 1013904223
	return int(l.seed>>16) % n
}

// reset empieza un documento nuevo.
func (l *docLabels) reset() { l.used = map[string]bool{} }

// maybe escribe en b, con sangría indent (strict) o sin ella (flex), una
// ecuación etiquetada una de cada tres veces.
func (l *docLabels) maybe(b *strings.Builder, indent string) {
	if l.next(3) != 0 {
		return
	}
	name := docLabelNames[l.next(len(docLabelNames))]
	if l.used[name] {
		return
	}
	l.used[name] = true
	fmt.Fprintf(b, "\n%[1]s<<math>>\n%[1]sx = 1\n%[1]slabel: %[2]q\n%[1]s<<end>>\n\n", indent, name)
}

// Un `id:` del autor que la cuenta deriva solo porque una etiqueta ocupa un
// lugar anterior de su familia se conserva: con una etiqueta eq-euler, el
// `id: eq-euler-2` de `Eq Euler` es el que la cuenta le daría, pero sin la
// etiqueta no lo sería, y antes de #554 fmt lo escribía. Un `id:` que se
// deriva sin pasar por una etiqueta se sigue omitiendo.
func TestFormatDocumentStrictKeepsAuthorIDDerivedPastLabel(t *testing.T) {
	const fm = "---\nmode: strict\n---\n\n"
	const math = "  <<math>>\n    x = 1\n    label: \"eq:euler\"\n  <<end>>\n\n"
	for _, tc := range []struct {
		name string
		src  string
		want []string
	}{
		{"después de la etiqueta",
			fm + "SECTION \"Doc\"\n\n" + math + "SECTION \"Eq Euler\"\n  level: 2\n  id: eq-euler-2\n",
			[]string{"eq-euler-2"}},
		{"con una etiqueta con sufijo",
			fm + "SECTION \"Doc\"\n\n  <<math>>\n    x = 1\n    label: \"notas-2\"\n  <<end>>\n\n" +
				"SECTION \"Notas\"\n  level: 2\n\nSECTION \"Notas\"\n  level: 2\n  id: notas-3\n",
			[]string{"notas-3"}},
		{"derivable sin la etiqueta",
			fm + "SECTION \"Doc\"\n\n" + math + "SECTION \"Notas\"\n  level: 2\n\nSECTION \"Notas\"\n  level: 2\n  id: notas-2\n",
			nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := formatTwice(t, tc.src, formatter.FormatDocumentStrict)
			if got := declaredIDs(out); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("id: escritos = %v, want %v\n%s", got, tc.want, out)
			}
		})
	}
}

// Límite conocido (revisión de #554): por JSON no llega la marca de un `id:`
// del autor (HeadingAnchorDeclared es `json:"-"`), así que un `id:` igual al
// id de una etiqueta no se distingue del id repetido de un AST de antes de
// #554. fmt no lo escribe y el reparseo le da sufijo, aunque el AST sea de
// después de este cambio. Formateando la fuente, el `id:` se conserva.
func TestFormatDocumentStrictDecodedAuthorIDEqualToLabel(t *testing.T) {
	const src = "---\nmode: strict\n---\n\nSECTION \"Doc\"\n\n  TABLE\n    headers: [\"A\"]\n    rows: [\n      [\"1\"]\n    ]\n    label: notas\n\n" +
		"SECTION \"Notas\"\n  level: 2\n  id: notas\n"
	direct := formatTwice(t, src, formatter.FormatDocumentStrict)
	if got := declaredIDs(direct); !reflect.DeepEqual(got, []string{"notas"}) {
		t.Fatalf("id: escritos desde la fuente = %v, want [notas]", got)
	}
	raw, err := json.Marshal(parseForFormat(t, src))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := ast.DecodeAST(raw)
	if err != nil {
		t.Fatal(err)
	}
	out, err := formatter.FormatDocumentStrict(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if got := declaredIDs(out); len(got) > 0 {
		t.Errorf("id: escritos por JSON = %v, want ninguno (el límite cambió: actualiza la spec)", got)
	}
	if got, want := headingAnchorsOf(t, out), []string{"doc", "notas-2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ids tras formatear por JSON = %v, want %v", got, want)
	}
}

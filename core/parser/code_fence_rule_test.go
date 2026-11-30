// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

// fenceShape describe los elementos de cada bloque de doc: tipo y, para un
// código, un mermaid o una fórmula, su lenguaje y su contenido.
func fenceShape(doc *ast.AST) string {
	var b strings.Builder
	for _, block := range doc.ContentBlocks {
		b.WriteString("[")
		for _, el := range block.Elements {
			switch e := el.(type) {
			case *ast.CodeElement:
				fmt.Fprintf(&b, "code(%s %q) ", e.Language, e.Content)
			case *ast.MermaidElement:
				fmt.Fprintf(&b, "mermaid(%q) ", e.Content)
			case *ast.MathElement:
				fmt.Fprintf(&b, "math(%q) ", e.Content)
			case *ast.TextElement:
				fmt.Fprintf(&b, "text(%q) ", e.Content)
			default:
				j, _ := json.Marshal(el)
				var t struct{ Type string }
				_ = json.Unmarshal(j, &t)
				fmt.Fprintf(&b, "%s ", t.Type)
			}
		}
		b.WriteString("]")
	}
	return b.String()
}

// La regla única de las cercas (internal/fence), en documentos con y sin
// frontmatter (sin él corre el normalizador) y en presentaciones flex.
func TestCodeFenceRule_ReadsLikeCommonMark(t *testing.T) {
	const fm = "---\ntitle: D\n---\n\n"
	cases := []struct {
		name, src, want string
		deck            bool
	}{
		// 1. Una cerca de cuatro backticks cierra en su ````. Antes no cerraba
		// en ``` y el resto del documento quedaba dentro del código.
		{"cuatro backticks", "# Uno\n\n````python\nx = 1\n````\n\nTexto\n\n## Dos\n\nfin\n",
			`[code(python "x = 1") text("Texto") text("<h2 id=\"dos\">Dos</h2>") text("fin") ]`, false},
		{"cuatro backticks que guardan ```", "# Uno\n\n````md\n```js\nz\n```\n````\n\nTexto\n",
			`[code(md "` + "```js\\nz\\n```" + `") text("Texto") ]`, false},
		// 2. Un ```mermaid dentro de una cerca ````markdown es código, también
		// vacío: la regla de mermaid del normalizador no entra en ella.
		{"mermaid dentro de una cerca de código", "# Uno\n\n````markdown\n```mermaid\ngraph TD\n```\n````\n\nfin\n",
			`[code(markdown "` + "```mermaid\\ngraph TD\\n```" + `") text("fin") ]`, false},
		{"mermaid vacío dentro de una cerca de código", "# Uno\n\n````markdown\n```mermaid\n```\n````\n\nfin\n",
			`[code(markdown "` + "```mermaid\\n```" + `") text("fin") ]`, false},
		// 3. Una cerca de cuatro arriba de una fórmula: el ```mermaid vacío
		// dentro del $$ es de la fórmula.
		{"fórmula después de una cerca de cuatro", "# Uno\n\n````js\nx\n````\n\n$$\n```mermaid\n```\n$$\n\nfin\n",
			`[code(js "x") math("` + "```mermaid\\n```" + `") text("fin") ]`, false},
		// 5. Una cerca de tildes es una cerca, como en CommonMark; sin cierre
		// es texto, como antes.
		{"~~~mermaid", "# Uno\n\n~~~mermaid\ngraph TD\n~~~\n\nfin\n", `[mermaid("graph TD") text("fin") ]`, false},
		{"~~~python", "# Uno\n\n~~~python\nx\n~~~~\n\nfin\n", `[code(python "x") text("fin") ]`, false},
		{"~~~ sin cierre", "# Uno\n\n~~~ separador\n\nfin\n", `[text("~~~ separador") text("fin") ]`, false},
		{"una cerca de tildes corta un párrafo", "# Uno\n\ntexto\n~~~js\nx\n~~~\n", `[text("texto") code(js "x") ]`, false},
		// 6. El párrafo que sigue a un ```mermaid no entra en el diagrama.
		{"párrafo después de un mermaid", "# Uno\n\n```mermaid\ngraph TD\nA-->B\n```\n\nEl flujo A-->B es directo.\n",
			`[mermaid("graph TD\nA-->B") text("El flujo A-->B es directo.") ]`, false},
		{"párrafo pegado a un mermaid", "# Uno\n\n```mermaid\ngraph TD\nA-->B\n```\nEl flujo A-->B es directo.\n",
			`[mermaid("graph TD\nA-->B") text("El flujo A-->B es directo.") ]`, false},
		// Lo mismo después de un <<mermaid>> con su cuerpo sangrado (la forma
		// que escribe fmt): el normalizador ya no sangra el párrafo dentro del
		// diagrama.
		{"párrafo después de un <<mermaid>>", "# Uno\n\n<<mermaid>>\n  graph TD\n    A-->B\n\nEl flujo A-->B es directo.\n",
			`[mermaid("graph TD\nA-->B") text("El flujo A-->B es directo.") ]`, false},
		// Con su <<end>>, el autor dijo dónde termina: la línea sin sangría de
		// antes del <<end>> sigue en el diagrama, como antes.
		{"<<mermaid>> con su <<end>>", "# Uno\n\n<<mermaid>>\n  graph TD\n\nA --> B\n<<end>>\n\nfin\n",
			`[mermaid("graph TD\n\nA --> B") text("fin") ]`, false},
		// El respaldo: una cerca de backticks sin cierre de CommonMark cierra
		// en la primera ``` exacta, como antes.
		{"respaldo", "# Uno\n\n````js\nx\n```\n\nfin\n", `[code(js "x") text("fin") ]`, false},
		// Una cerca de cuatro mal cerrada (con ```) que tiene más abajo otra
		// cerca de cuatro: el ```` de abajo es de la otra, y la primera cierra
		// en su ```, como antes. Si no, se tragaba el resto del contenedor,
		// de la lámina o del documento.
		{"cuatro mal cerrada en un code-group", "# Uno\n\n:::code-group\n````js [A]\nx\n```\n:::\n\ntexto\n\n````md\ny\n````\n",
			`[code_group text("texto") code(md "y") ]`, false},
		{"cuatro mal cerrada en un bloque", "# Uno\n\n:::note\n````js\nx\n```\n:::\n\ntexto\n\n````md\ny\n````\n",
			`[special_block text("texto") code(md "y") ]`, false},
		{"deck: cuatro mal cerrada", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n````js\nx\n```\n\n---\n\n## Dos\n\n````md\ny\n````\n",
			`[code(js "x") ][code(md "y") ]`, true},
		// Cierre corto (P2-1 de #601): una ```` sin info cerrada con ```, y
		// más abajo otra ```` con o sin info string. En main salen todas las
		// láminas y las secciones; la cerca cierra en su ```, como en main.
		{"deck: cierre corto, segunda sin info", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n````\na\n```\n\n---\n\n## Dos\n\nTexto\n\n---\n\n## Tres\n\n````\nb\n````\n",
			`[code( "a") ][text("Texto") ][code( "b") ]`, true},
		{"deck: cierre corto, segunda con info", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n````\na\n```\n\n---\n\n## Dos\n\nTexto\n\n---\n\n## Tres\n\n````md\nb\n````\n",
			`[code( "a") ][text("Texto") ][code(md "b") ]`, true},
		{"cierre corto, segunda sin info", "# Uno\n\n````\na\n```\n\n# Dos\n\nTexto\n\n# Tres\n\n````\nb\n````\n",
			`[code( "a") ][text("Texto") ][code( "b") ]`, false},
		{"deck: cierre corto antes de otra cerca con lenguaje", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n````````````````````\n## dentro\n```\n\n---\n\n## Dos\n\n```python\ntexto\n```\n\n---\n\n## Tres\n\n````````````````````\nb\n````````````````````\n",
			`[code( "## dentro") ][code(python "texto") ][code( "b") ]`, true},
		{"deck: cierre corto antes de otra cerca sin lenguaje", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n````\na\n```\n\n---\n\n## Dos\n\n```\nb\n```\n\n---\n\n## Tres\n\n````\nc\n````\n",
			`[code( "a") ][code( "b") ][code( "c") ]`, true},
		{"cierre corto antes de otra cerca sin lenguaje", "# Uno\n\n````\na\n```\n\n# Dos\n\n```\nb\n```\n\n# Tres\n\n````\nc\n````\n",
			`[code( "a") ][code( "b") ][code( "c") ]`, false},
		{"cierre corto antes de otra cerca con lenguaje", "# Uno\n\n````\na\n```\n\n# Dos\n\n```python\ntexto\n```\n\n# Tres\n\n````\nb\n````\n",
			`[code( "a") ][code(python "texto") ][code( "b") ]`, false},
		// Una ```` que abre Markdown anidado, guarda un bloque completo y no
		// cierra: su cierre de CommonMark es la ```` de otra lámina, que con la
		// suya forma una pareja. Cae al respaldo, como main (openCut).
		{"deck: cerca de afuera sin cierre, segunda sin info", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n````markdown\n```python\nprint(1)\n```\n\n---\n\n## Dos\n\nTexto\n\n---\n\n## Tres\n\n````\nb\n````\n```\n",
			`[code(markdown "` + "```python\\nprint(1)" + `") ][text("Texto") ][code( "b") code( "") ]`, true},
		{"deck: cerca de afuera sin cierre, segunda con info", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n````markdown\n```python\nprint(1)\n```\n\n---\n\n## Dos\n\nTexto\n\n---\n\n## Tres\n\n````md\nb\n````\n",
			`[code(markdown "` + "```python\\nprint(1)" + `") ][text("Texto") ][code(md "b") ]`, true},
		{"deck: cerca de afuera sin cierre, un bloque en medio", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n````markdown\n```python\nprint(1)\n```\n\n---\n\n## Dos\n\n```bash\nls\n```\n\n---\n\n## Tres\n\n````\nb\n````\n",
			`[code(markdown "` + "```python\\nprint(1)" + `") ][code(bash "ls") ][code( "b") ]`, true},
		{"deck: cerca de afuera truncada al final de la lámina", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n````markdown\n```python\nprint(1)\n```\n---\n\n## Dos\n\nTexto\n\n---\n\n## Tres\n\n````\nb\n````\n",
			`[code(markdown "` + "```python\\nprint(1)" + `") ][text("Texto") ][code( "b") ]`, true},
		// Sin el cierre del bloque de adentro, la cerca llega a la primera ```
		// exacta, la del bloque de Dos, igual que en main.
		{"deck: bloque de adentro sin cierre", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n````markdown\n```python\nprint(1)\n\n---\n\n## Dos\n\n```bash\nls\n```\n\n---\n\n## Tres\n\n````\nb\n````\n",
			`[code(markdown "` + "```python\\nprint(1)\\n\\n---\\n\\n## Dos\\n\\n```bash\\nls" + `") ][code( "b") ]`, true},
		{"cerca de afuera sin cierre, segunda sin info", "# Uno\n\n````markdown\n```python\nprint(1)\n```\n\n## Dos\n\nTexto\n\n## Tres\n\n````\nb\n````\n",
			`[code(markdown "` + "```python\\nprint(1)" + `") text("<h2 id=\"dos\">Dos</h2>") text("Texto") text("<h2 id=\"tres\">Tres</h2>") code( "b") ]`, false},
		{"cerca de afuera sin cierre, segunda con info", "# Uno\n\n````markdown\n```python\nprint(1)\n```\n\n## Dos\n\nTexto\n\n## Tres\n\n````md\nb\n````\n",
			`[code(markdown "` + "```python\\nprint(1)" + `") text("<h2 id=\"dos\">Dos</h2>") text("Texto") text("<h2 id=\"tres\">Tres</h2>") code(md "b") ]`, false},
		{"cerca de afuera truncada al final de la sección", "# Uno\n\n````markdown\n```python\nprint(1)\n```\n## Dos\n\nTexto\n\n## Tres\n\n````\nb\n````\n",
			`[code(markdown "` + "```python\\nprint(1)" + `") text("<h2 id=\"dos\">Dos</h2>") text("Texto") text("<h2 id=\"tres\">Tres</h2>") code( "b") ]`, false},
		{"cuatro bien cerrada con ``` adentro y otra de cuatro abajo", "# Uno\n\n````markdown\n```python\nprint(1)\n```\n````\n\n## Dos\n\n````\nb\n````\n",
			`[code(markdown "` + "```python\\nprint(1)\\n```" + `") text("<h2 id=\"dos\">Dos</h2>") code( "b") ]`, false},
		{"cierre corto, segunda con info", "# Uno\n\n````\na\n```\n\n# Dos\n\nTexto\n\n# Tres\n\n````md\nb\n````\n",
			`[code( "a") ][text("Texto") ][code(md "b") ]`, false},
		{"deck: cuatro backticks", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n````python\nx = 1\n````\n\nTexto\n\n---\n\n## Dos\n\nfin\n",
			`[code(python "x = 1") text("Texto") ][text("fin") ]`, true},
		{"deck: ~~~mermaid", "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n~~~mermaid\ngraph TD\n~~~\n",
			`[mermaid("graph TD") ]`, true},
	}
	for _, tc := range cases {
		variants := map[string]string{"": tc.src}
		if !tc.deck && !strings.HasPrefix(tc.src, "---") {
			variants["con frontmatter"] = fm + tc.src
		}
		for v, src := range variants {
			t.Run(tc.name+" "+v, func(t *testing.T) {
				var doc *ast.AST
				if tc.deck {
					doc, _ = New(util.NewNoop()).Parse(src, "d.slidelang")
				} else {
					doc, _ = New(util.NewNoop()).ParseDocument(src, "d.doclang")
				}
				if doc == nil {
					t.Fatal("no AST")
				}
				if got := fenceShape(doc); got != tc.want {
					t.Errorf("got  %s\nwant %s", got, tc.want)
				}
			})
		}
	}
}

// Miles de cercas que no cierran con la regla de CommonMark (una de cuatro
// que cierra en el respaldo, ```) no recorren el documento cada una: el
// índice de cercas lo comparten los elementos del parser.
func TestCodeFenceRule_ScalesLinearly(t *testing.T) {
	var srcs []string
	for _, n := range []int{4, 9, 20, 100} {
		var b strings.Builder
		b.WriteString("# Uno\n\n")
		for i := 0; i < 2000; i++ {
			fmt.Fprintf(&b, "%sjs\nx\n```\n\ntexto\n\n", strings.Repeat("`", n))
			fmt.Fprintf(&b, "%s x\n%s\n\n", strings.Repeat("~", n+11), strings.Repeat("~", n))
			fmt.Fprintf(&b, "%spy\n%s\n```\n\n", strings.Repeat("`", n+11), strings.Repeat("`", n))
			fmt.Fprintf(&b, "%smd\n```py\nx\n```\n\ntexto\n\n", strings.Repeat("`", n))
		}
		srcs = append(srcs, b.String(), "---\ntitle: T\nmode: flex\n---\n\n## Uno\n\n"+b.String()[7:])
	}
	// Con una línea larga al final, que es el cierre de CommonMark de todas
	// las cercas de backticks, tampoco: ninguna recorre lo que queda hasta
	// ella. Ahí varias cercas sí llegan hasta esa línea, así que solo se mide
	// el tiempo.
	n := len(srcs)
	for _, src := range srcs[:n] {
		srcs = append(srcs, src+strings.Repeat("`", 300)+"\n")
	}
	for i, src := range srcs {
		start := time.Now()
		var doc *ast.AST
		if strings.HasPrefix(src, "---") {
			doc, _ = New(util.NewNoop()).Parse(src, "d.slidelang")
		} else {
			doc, _ = New(util.NewNoop()).ParseDocument(src, "d.doclang")
		}
		if d := time.Since(start); d > 20*time.Second {
			t.Fatalf("parse took %v", d)
		}
		if i < n && (doc == nil || len(doc.ContentBlocks) == 0 || len(doc.ContentBlocks[0].Elements) < 4000) {
			t.Fatalf("the fences are not read one by one")
		}
	}
}

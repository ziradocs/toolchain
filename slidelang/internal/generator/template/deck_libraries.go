// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package template

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"go.ziradocs.com/core/v2/ast"
)

// LibraryUse dice qué ids de biblioteca puede meter un deck en la página:
// los de mermaid solo aparecen si el deck tiene al menos un diagrama de
// mermaid, el menú de MathJax solo si tiene matemáticas que MathJax dibuje,
// y un flowchart-<nodo>-<n> solo con un nodo de ese nombre en un flowchart
// del deck. Sin eso una etiqueta como database, edge1 o flowchart:login-1 no
// choca con nada y conserva su id.
type LibraryUse struct {
	Mermaid        bool
	MathJax        bool
	FlowchartNodes []string
}

// LibraryUseOf mira el deck entero (láminas y columnas tipadas).
func LibraryUseOf(doc *ast.AST) LibraryUse {
	var use LibraryUse
	if doc == nil {
		return use
	}
	nodes := map[string]bool{}
	_ = ast.Walk(doc, func(n ast.Node) error {
		switch e := n.(type) {
		case *ast.MermaidElement:
			use.Mermaid = true
			for _, id := range flowchartNodeIDs(e.Content) {
				nodes[id] = true
			}
		case *ast.MathElement:
			use.MathJax = true
		}
		return nil
	})
	// MathJax, sin configuración, también dibuja \(…\), \[…\] y $$…$$ en
	// cualquier texto de la página. Se busca en el AST serializado, donde
	// cada "\" es "\\".
	if !use.MathJax {
		if b, err := json.Marshal(doc); err == nil {
			s := string(b)
			use.MathJax = strings.Contains(s, `\\(`) || strings.Contains(s, `\\[`) || strings.Contains(s, "$$")
		}
	}
	for id := range nodes {
		use.FlowchartNodes = append(use.FlowchartNodes, id)
	}
	sort.Strings(use.FlowchartNodes)
	return use
}

var (
	// flowchartHeader es la primera línea de un flowchart de mermaid.
	flowchartHeader = regexp.MustCompile(`^\s*(?:flowchart|graph)\b`)
	// flowchartHeaderWithDir es el encabezado con su dirección.
	flowchartHeaderWithDir = regexp.MustCompile(`^\s*(?:flowchart|graph)(?:\s+(?:TD|TB|BT|LR|RL))?`)
	// flowchartText es lo que no es un id de nodo: la forma y el texto de un
	// nodo ([…], (…), {…}, >…], con lo que lleve adentro), el texto de una
	// arista (|…|), y un texto entre comillas.
	flowchartText = regexp.MustCompile(`"[^"]*"|\|[^|]*\||\[[^\]]*\]|\([^)]*\)|\{[^}]*\}|:::[A-Za-z0-9_-]+`)
	// flowchartFlag es la forma de bandera id>texto], pegada al id: el ">"
	// de una arista va después de un "-" o un "=", no de una letra.
	flowchartFlag = regexp.MustCompile(`([A-Za-z0-9_])>[^\]\n]*\]`)
	// flowchartWord es un id de nodo candidato: letras, dígitos y "_",
	// unidos por un "-" suelto (login-page da flowchart-login-page-0).
	flowchartWord = regexp.MustCompile(`[A-Za-z0-9_]+(?:-[A-Za-z0-9_]+)*`)
	// flowchartEdge es una arista: dos o más de "-", "=", ".", "~", con su
	// punta.
	flowchartEdge = regexp.MustCompile(`<?[-=.~]{2,}[>xo]?`)
	// flowchartEdgeHead es una arista con punta en los dos lados, o--o o
	// x--x, entre espacios. Sin la punta del final, "x-->" es el nodo x.
	flowchartEdgeHead = regexp.MustCompile(`(\s)[xo][-=.]{2,}[xo](\s|$)`)
	// flowchartEdgeText es una arista con texto: "-- texto -->",
	// "== texto ==>", "-. texto .->". Un "---" seguido de un espacio no
	// abre texto.
	flowchartEdgeText = regexp.MustCompile(`(^|[^-=.])(?:--\s[^->]*-->|==\s[^=>]*==>|-\.\s[^.>]*\.->)`)
	// flowchartSkip son las líneas que no declaran nodos.
	flowchartSkip = regexp.MustCompile(`^\s*(?:%%|classDef\b|linkStyle\b|direction\b|accTitle\b|accDescr\b)`)
	// flowchartRefers es una línea que nombra nodos sin dibujar aristas:
	// style <id> … crea el nodo si no existía (mermaid lo dibuja);
	// class <id>,<id> <clase> y click <id> … no.
	flowchartRefers = regexp.MustCompile(`^\s*(?:style)\s+([A-Za-z0-9_-]+)|^\s*(?:class|click)\s+()`)
)

// flowchartKeywords no son nodos.
var flowchartKeywords = map[string]bool{
	"flowchart": true, "graph": true, "subgraph": true, "end": true,
	"TD": true, "TB": true, "BT": true, "LR": true, "RL": true,
}

// flowchartNodeIDs son los ids de nodo de content si es un flowchart (o un
// graph) de mermaid, que mermaid dibuja como flowchart-<id>-<n>: las palabras
// que quedan al quitar el texto de los nodos y de las aristas. Una palabra de
// más solo reserva un flowchart-<palabra>-<n> que no se usa.
func flowchartNodeIDs(content string) []string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	first := 0
	// Antes del encabezado mermaid acepta líneas en blanco, comentarios
	// (%%, también una directiva %%{init: …}%%) y un front matter ---…---.
	for first < len(lines) {
		t := strings.TrimSpace(lines[first])
		switch {
		case t == "" || strings.HasPrefix(t, "%%"):
			first++
			continue
		case t == "---":
			end := first + 1
			for end < len(lines) && strings.TrimSpace(lines[end]) != "---" {
				end++
			}
			first = end + 1
			continue
		}
		break
	}
	if first == len(lines) || !flowchartHeader.MatchString(lines[first]) {
		return nil
	}
	// "graph LR; A --> B" declara nodos en la misma línea del encabezado.
	rest := append([]string{flowchartHeaderWithDir.ReplaceAllString(lines[first], "")}, lines[first+1:]...)
	var out []string
	for _, line := range rest {
		if flowchartSkip.MatchString(line) {
			continue
		}
		if m := flowchartRefers.FindStringSubmatch(line); m != nil {
			for _, id := range strings.Split(m[1]+m[2], ",") {
				if id != "" {
					out = append(out, id)
				}
			}
			continue
		}
		line = flowchartFlag.ReplaceAllString(line, "$1 ")
		line = flowchartText.ReplaceAllString(line, " ")
		// El texto de una arista "-- texto -->" va entre los dos guiones.
		line = flowchartEdgeText.ReplaceAllString(line, "$1 --> ")
		// Las aristas (-->, ---, -.->, ==>, --x, <-->, ~~~) se quitan antes
		// de leer los ids, que pueden llevar un "-" suelto (login-page).
		line = flowchartEdgeHead.ReplaceAllString(line, "$1 $2")
		line = flowchartEdge.ReplaceAllString(line, " ")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "subgraph") {
			continue // el id de un subgrafo no es flowchart-<id>-<n>
		}
		for _, w := range flowchartWord.FindAllString(line, -1) {
			if !flowchartKeywords[w] {
				out = append(out, w)
			}
		}
	}
	return out
}

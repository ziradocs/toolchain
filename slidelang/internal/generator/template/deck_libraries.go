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
	flowchartText = regexp.MustCompile(`"[^"]*"|\|[^|]*\||\[[^\]]*\]|\([^)]*\)|\{[^}]*\}|>[^\]\n]*\]`)
	// flowchartWord es un id de nodo candidato.
	flowchartWord = regexp.MustCompile(`[A-Za-z0-9_]+`)
	// flowchartEdgeText es una arista con texto, "-- texto -->".
	flowchartEdgeText = regexp.MustCompile(`--[^->]*-->`)
	// flowchartSkip son las líneas que no declaran nodos.
	flowchartSkip = regexp.MustCompile(`^\s*(?:%%|classDef\b|class\b|style\b|linkStyle\b|click\b|direction\b|accTitle\b|accDescr\b)`)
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
	lines := strings.Split(content, "\n")
	first := 0
	for first < len(lines) && strings.TrimSpace(lines[first]) == "" {
		first++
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
		line = flowchartText.ReplaceAllString(line, " ")
		// El texto de una arista "-- texto -->" va entre los dos guiones.
		line = flowchartEdgeText.ReplaceAllString(line, " --> ")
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

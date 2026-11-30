// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package template

import (
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Los ids que el visor de slides usa para sí mismo (el contador, los
// botones del menú, cada lámina, cada elemento…) salen de la plantilla y de
// sus scripts, no de una lista escrita a mano:
//
//   - cada id="…" del HTML y de los scripts, y cada getElementById('…') de
//     los scripts, es un id fijo;
//   - un id de la plantilla armado con valores da su forma, no solo su
//     prefijo: slidelang-slide-{{$index}} es slidelang-slide-<n>, y
//     slidelang-element-math-{{.SlideIndex}}-{{.ElementID}} es
//     slidelang-element-math-<n>-<id de elemento>, así que "code block
//     ejemplo" (code-block-ejemplo) no es code-block-{{$i}};
//   - un id que un script arma concatenando da también su forma: un literal
//     es ese texto, una expresión que termina en "id"/"Id" (activeSlide.id,
//     elementId) es otro id del visor, y cualquier otra (index) es un número.
//     Así 'mermaid-diagram-' + elementId solo coincide con
//     mermaid-diagram-slidelang-element-mermaid-<n>-<id>.
//
// A eso se suman los ids que meten las bibliotecas que la plantilla carga
// (library_ids.go). Una etiqueta cuyo id es uno de esos repetía un id del
// visor o de un diagrama: la ecuación tomaba el lugar del contador, el botón
// Siguiente dejaba de responder, o las flechas de un sequenceDiagram (que
// apuntan a url(#arrowhead)) se iban a la tabla. ViewerID dice si un id es
// así; el deck no se lo pone al objeto (gana el visor) y el linter avisa con
// ANCHOR005.

var viewerIDLiteralPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\bid="([^"]*)"`),
	regexp.MustCompile(`getElementById\(\s*['"]([^'"]+)['"]\s*\)`),
}

// viewerIDConcatPattern es el lado derecho de una asignación a un id que un
// script arma concatenando (`const mapId = container.id || activeSlide.id +
// '-map-' + index;`).
var viewerIDConcatPattern = regexp.MustCompile(`[Ii]d\s*=\s*([^;\n]*'[^'\n]*'\s*\+[^;\n]*|[^;\n]*\+\s*'[^'\n]*'[^;\n]*);`)

var templateActionPattern = regexp.MustCompile(`\{\{[^}]*\}\}`)

const (
	numberShape = `[0-9]+`
	// elementIDShape es la forma de ElementID: el índice del elemento, o
	// el de un elemento de una columna tipada (data.nestedElementID,
	// <grid>-c<columna>-<elemento>, a cualquier profundidad).
	elementIDShape = `[0-9]+(?:-c[0-9]+-[0-9]+)*`
)

// viewerIDPattern es una forma de id: el regex anclado y cómo se nombra en
// un aviso.
type viewerIDPattern struct {
	re   *regexp.Regexp
	name string
}

type viewerIDSet struct {
	exact    map[string]bool
	patterns []viewerIDPattern
	// Los de las bibliotecas, que solo cuentan si el deck las usa.
	mermaidExact    map[string]bool
	mermaidPatterns []viewerIDPattern
	mathJaxPatterns []viewerIDPattern
}

func viewerSources() []string {
	tb := NewTemplateBuilder()
	sources := []string{
		tb.buildHTMLHead(""), tb.buildHTMLBody(), tb.GetElementTemplate(),
		GetCoreJS(), GetUtilitiesJS(), GetQuizPollJS(), GetDirectivesJS(), GetInitJS(nil),
	}
	_ = fs.WalkDir(jsModulesFS, ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, err := fs.ReadFile(jsModulesFS, path); err == nil {
				sources = append(sources, string(b))
			}
		}
		return nil
	})
	return sources
}

var viewerIDs = sync.OnceValue(func() viewerIDSet {
	sources := viewerSources()
	set := viewerIDSet{exact: map[string]bool{}, mermaidExact: map[string]bool{}}
	seen := map[string]bool{}
	addPattern := func(expr, name string) {
		if seen[expr] {
			return
		}
		seen[expr] = true
		set.patterns = append(set.patterns, viewerIDPattern{re: regexp.MustCompile(`^(?:` + expr + `)$`), name: name})
	}
	// Ids fijos y formas de la plantilla.
	var templateShapes []string
	for _, src := range sources {
		for _, re := range viewerIDLiteralPatterns {
			for _, m := range re.FindAllStringSubmatch(src, -1) {
				id := m[1]
				switch {
				case id == "" || strings.Contains(id, ".LabelAnchor"):
				case strings.Contains(id, "{{"):
					if expr, name, ok := templateIDShape(id); ok {
						addPattern(expr, name)
						templateShapes = append(templateShapes, expr)
					}
				case strings.ContainsAny(id, "$'+ \""):
					// Un id de un template literal de JS (${…}) o una
					// concatenación dentro de un id="…": lo cubre
					// viewerIDConcatPattern si es una asignación.
				default:
					set.exact[id] = true
				}
			}
		}
	}
	// La forma de "otro id del visor" para una concatenación: uno fijo o uno
	// de la plantilla.
	exacts := make([]string, 0, len(set.exact))
	for id := range set.exact {
		exacts = append(exacts, regexp.QuoteMeta(id))
	}
	sort.Strings(exacts)
	sort.Strings(templateShapes)
	viewerIDShape := `(?:` + strings.Join(append(exacts, templateShapes...), `|`) + `)`
	for _, src := range sources {
		for _, m := range viewerIDConcatPattern.FindAllStringSubmatch(src, -1) {
			if expr, name, ok := concatIDShape(m[1], viewerIDShape); ok {
				addPattern(expr, name)
			}
		}
	}
	for _, id := range mermaidFixedIDs {
		set.mermaidExact[id] = true
	}
	for _, f := range libraryIDFamilies {
		p := viewerIDPattern{re: regexp.MustCompile(`^(?:` + f.pattern + `)$`), name: f.name}
		if f.mathjax {
			set.mathJaxPatterns = append(set.mathJaxPatterns, p)
		} else {
			set.mermaidPatterns = append(set.mermaidPatterns, p)
		}
	}
	return set
})

// templateIDShape convierte un id de la plantilla con acciones {{…}} en su
// forma: ElementID es elementIDShape y cualquier otra acción un número.
func templateIDShape(id string) (expr, name string, ok bool) {
	var b, n strings.Builder
	last := 0
	for _, loc := range templateActionPattern.FindAllStringIndex(id, -1) {
		b.WriteString(regexp.QuoteMeta(id[last:loc[0]]))
		n.WriteString(id[last:loc[0]])
		if strings.Contains(id[loc[0]:loc[1]], "ElementID") {
			b.WriteString(elementIDShape)
			n.WriteString("<element>")
		} else {
			b.WriteString(numberShape)
			n.WriteString("<n>")
		}
		last = loc[1]
	}
	b.WriteString(regexp.QuoteMeta(id[last:]))
	n.WriteString(id[last:])
	return b.String(), n.String(), last > 0
}

// concatIDShape convierte el lado derecho de una concatenación de JS en su
// forma. Con "a || b" cuenta la última alternativa (la que arma el id).
func concatIDShape(rhs, viewerIDShape string) (expr, name string, ok bool) {
	if i := strings.LastIndex(rhs, "||"); i >= 0 {
		rhs = rhs[i+2:]
	}
	var b, n strings.Builder
	literal := false
	for _, part := range strings.Split(rhs, "+") {
		part = strings.TrimSpace(part)
		switch {
		case len(part) >= 2 && part[0] == '\'' && part[len(part)-1] == '\'':
			b.WriteString(regexp.QuoteMeta(part[1 : len(part)-1]))
			n.WriteString(part[1 : len(part)-1])
			literal = true
		case strings.HasSuffix(part, "id") || strings.HasSuffix(part, "Id"):
			b.WriteString(viewerIDShape)
			n.WriteString("<viewer id>")
		case part == "":
			return "", "", false
		default:
			b.WriteString(numberShape)
			n.WriteString("<n>")
		}
	}
	return b.String(), n.String(), literal
}

// ViewerID dice si id es un id del visor de slides, o de una biblioteca que
// la plantilla carga y que el deck usa (use, ver LibraryUse), y devuelve ese
// id o el nombre de su forma (slidelang-slide-<n>).
func ViewerID(id string, use LibraryUse) (string, bool) {
	set := viewerIDs()
	if set.exact[id] {
		return id, true
	}
	for _, p := range set.patterns {
		if p.re.MatchString(id) {
			return p.name, true
		}
	}
	if use.Mermaid {
		if set.mermaidExact[id] {
			return id, true
		}
		for _, p := range set.mermaidPatterns {
			if p.re.MatchString(id) {
				return p.name, true
			}
		}
		for _, node := range use.FlowchartNodes {
			if regexp.MustCompile(`^` + fmt.Sprintf(flowchartNodeFamily.pattern, regexp.QuoteMeta(node)) + `$`).MatchString(id) {
				return strings.Replace(flowchartNodeFamily.name, "<node>", node, 1), true
			}
		}
	}
	if use.MathJax {
		for _, p := range set.mathJaxPatterns {
			if p.re.MatchString(id) {
				return p.name, true
			}
		}
	}
	return "", false
}

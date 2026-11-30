// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package template

import (
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Los ids que el visor de slides usa para sí mismo (el contador, los
// botones del menú, cada lámina, cada elemento…) salen de la plantilla y de
// sus scripts, no de una lista escrita a mano: viewerIDs lee cada id="…"
// del HTML y de los scripts, cada getElementById('…') de los scripts, y el
// prefijo literal de un id que un script arma concatenando
// (`const elementId = element.id || 'mermaid-legacy-' + …`). Un id armado
// con un valor ({{…}}, ${…} o una concatenación) da su prefijo
// (slidelang-slide-, slidelang-element-math-…). Una etiqueta cuyo id es uno
// de esos repetía un id del visor: la ecuación tomaba el lugar del contador,
// o el botón Siguiente dejaba de responder. ViewerID dice si un id es del
// visor; el deck no se lo pone al objeto (el visor gana) y el linter avisa.

var viewerIDPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\bid="([^"]*)"`),
	regexp.MustCompile(`getElementById\(\s*['"]([^'"]+)['"]\s*\)`),
}

// viewerIDPrefixPattern es el prefijo literal de un id que un script arma
// concatenando.
var viewerIDPrefixPattern = regexp.MustCompile(`[Ii]d\s*=[^;\n]*?'([a-z][a-z0-9-]*-)'\s*\+`)

type viewerIDSet struct {
	exact    map[string]bool
	prefixes []string
}

var viewerIDs = sync.OnceValue(func() viewerIDSet {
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
	set := viewerIDSet{exact: map[string]bool{}}
	prefixes := map[string]bool{}
	for _, src := range sources {
		for _, re := range viewerIDPatterns {
			for _, m := range re.FindAllStringSubmatch(src, -1) {
				id := m[1]
				if cut := strings.IndexAny(id, "{$'+ \""); cut >= 0 {
					if prefix := id[:cut]; prefix != "" {
						prefixes[prefix] = true
					}
					continue
				}
				if id != "" {
					set.exact[id] = true
				}
			}
		}
	}
	for _, src := range sources {
		for _, m := range viewerIDPrefixPattern.FindAllStringSubmatch(src, -1) {
			prefixes[m[1]] = true
		}
	}
	for p := range prefixes {
		set.prefixes = append(set.prefixes, p)
	}
	sort.Strings(set.prefixes)
	return set
})

// ViewerID dice si id es un id del visor de slides, o empieza con el prefijo
// de uno que se arma con un valor, y devuelve ese id o prefijo.
func ViewerID(id string) (string, bool) {
	set := viewerIDs()
	if set.exact[id] {
		return id, true
	}
	for _, p := range set.prefixes {
		if strings.HasPrefix(id, p) {
			return p, true
		}
	}
	return "", false
}

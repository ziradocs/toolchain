// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"encoding/json"
	"reflect"
	"testing"
)

// TestFrontMatterParser_VariableDatesAsText: una fecha sin comillas en
// `variables:` llega al AST como texto (issue #560): la fecha sola como la
// escribió el autor y una fecha con hora en RFC3339, en cualquier nivel y
// detrás de un alias. yaml.v3 la decodificaba como time.Time, que "%v"
// escribía "2026-01-01 00:00:00 +0000 UTC" y el JSON de --filter
// "2026-01-01T00:00:00Z". Los números y los booleanos conservan su tipo.
func TestFrontMatterParser_VariableDatesAsText(t *testing.T) {
	src := "---\ntitle: Doc\nvariables:\n" +
		"  d: 2026-01-01\n" +
		"  short: 2026-1-2\n" +
		"  dz: 2026-01-01T10:30:00-05:00\n" +
		"  dn: 2026-01-01 10:30:00\n" +
		"  frac: 2026-01-01T10:30:00.5Z\n" +
		"  tagged: !!timestamp 2026-03-04\n" +
		"  quoted: \"2026-01-01\"\n" +
		"  anchor: &a 2026-05-06\n" +
		"  alias: *a\n" +
		"  l: [2026-01-01, 1, true]\n" +
		"  m: {a: 2026-01-01, b: 2.5}\n" +
		"---\n\nContenido."
	node, _, diags := (&FrontMatterParser{}).Parse(src)
	if node == nil {
		t.Fatalf("node is nil: %v", diags)
	}
	want := map[string]interface{}{
		"d":      "2026-01-01",
		"short":  "2026-1-2",
		"dz":     "2026-01-01T10:30:00-05:00",
		"dn":     "2026-01-01T10:30:00Z",
		"frac":   "2026-01-01T10:30:00.5Z",
		"tagged": "2026-03-04",
		"quoted": "2026-01-01",
		"anchor": "2026-05-06",
		"alias":  "2026-05-06",
		"l":      []interface{}{"2026-01-01", 1, true},
		"m":      map[string]interface{}{"a": "2026-01-01", "b": 2.5},
	}
	if !reflect.DeepEqual(node.Variables, want) {
		t.Errorf("Variables = %#v\nwant %#v", node.Variables, want)
	}
	// El JSON del AST lleva la misma cadena: es la que lee un filtro.
	data, err := json.Marshal(node.Variables)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != `{"alias":"2026-05-06","anchor":"2026-05-06","d":"2026-01-01","dn":"2026-01-01T10:30:00Z","dz":"2026-01-01T10:30:00-05:00","frac":"2026-01-01T10:30:00.5Z","l":["2026-01-01",1,true],"m":{"a":"2026-01-01","b":2.5},"quoted":"2026-01-01","short":"2026-1-2","tagged":"2026-03-04"}` {
		t.Errorf("JSON = %s", got)
	}
}

// TestFrontMatterParser_VariablesShapeErrorUnchanged: `variables:` que no es
// un mapa sigue siendo un error de YAML, y uno vacío sigue sin variables.
func TestFrontMatterParser_VariablesShapeErrorUnchanged(t *testing.T) {
	_, _, diags := (&FrontMatterParser{}).Parse("---\nvariables: texto\n---\n\nContenido.")
	if len(diags) == 0 {
		t.Error("variables: texto parsed without a diagnostic")
	}
	node, _, _ := (&FrontMatterParser{}).Parse("---\nvariables:\n---\n\nContenido.")
	if node == nil || len(node.Variables) != 0 {
		t.Errorf("empty variables = %#v", node)
	}
}

// TestFrontMatterParser_VariableNegativeZero: -0.0 llega al AST como 0, que es
// como se escribe y como vuelve del JSON de --filter (issue #560): así el JSON
// del AST dice 0 con filtro y sin filtro.
func TestFrontMatterParser_VariableNegativeZero(t *testing.T) {
	node, _, diags := (&FrontMatterParser{}).Parse("---\nvariables:\n  nz: -0.0\n  l: [-0.0]\n  m: {a: -0.0}\n---\n\nContenido.")
	if node == nil {
		t.Fatalf("node is nil: %v", diags)
	}
	data, err := json.Marshal(node.Variables)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != `{"l":[0],"m":{"a":0},"nz":0}` {
		t.Errorf("JSON = %s, want -0 written as 0", got)
	}
}

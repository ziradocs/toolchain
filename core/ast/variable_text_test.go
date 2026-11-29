// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"go.ziradocs.com/core/v2/diagnostics"
)

// TestBuildVariablesWritesValuesAsText: BuildVariables entrega cada valor que
// no es texto ya escrito como texto, y "%v" lo escribe igual desde el tipo
// del parser y desde el que deja un decode de JSON (issue #560).
func TestBuildVariablesWritesValuesAsText(t *testing.T) {
	tenth, fifth := 0.1, 0.2
	cases := []struct {
		name string
		in   interface{}
		want string
	}{
		{"int", 1000000, "1000000"},
		{"int as float64", float64(1000000), "1000000"},
		{"int64", int64(-42), "-42"},
		{"uint64", uint64(18446744073709551615), "18446744073709551615"},
		{"decimal", 0.00001, "0.00001"},
		{"decimal 2.5", 2.5, "2.5"},
		{"shortest", tenth + fifth, "0.30000000000000004"},
		{"one in a million", 1e-6, "0.000001"},
		{"below 1e-6", 1.5e-7, "1.5e-7"},
		{"below 1e-6 negative", -1e-7, "-1e-7"},
		{"under 1e21", 1e20, "100000000000000000000"},
		{"1e21", 1e21, "1e+21"},
		{"negative zero", math.Copysign(0, -1), "0"},
		{"NaN", math.NaN(), "NaN"},
		{"+Inf", math.Inf(1), "+Inf"},
		{"-Inf", math.Inf(-1), "-Inf"},
		{"float32", float32(0.1), "0.1"},
		{"true", true, "true"},
		{"false", false, "false"},
		{"json.Number", json.Number("1e6"), "1000000"},
		{"date", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), "2026-01-01"},
		{"date with time", time.Date(2026, 1, 1, 10, 30, 0, 0, time.FixedZone("", -5*3600)), "2026-01-01T10:30:00-05:00"},
		{"list", []interface{}{1000000, float64(1000000), 2.5, "x", nil}, "[1000000 1000000 2.5 x <nil>]"},
		{"map", map[string]interface{}{"b": float64(1e6), "a": true}, "map[a:true b:1000000]"},
		{"string", "1e+06", "1e+06"},
		{"nil", nil, "<nil>"},
	}
	for _, c := range cases {
		fm := &FrontMatterNode{Variables: map[string]interface{}{"v": c.in}}
		if got := fmt.Sprintf("%v", fm.BuildVariables()["v"]); got != c.want {
			t.Errorf("%s: %%v of %#v = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// TestBuildVariablesLeavesFrontMatterAlone: el mapa del AST, que va al JSON,
// conserva sus tipos; solo el de sustitución lleva texto.
func TestBuildVariablesLeavesFrontMatterAlone(t *testing.T) {
	list := []interface{}{1, 2.5}
	fm := &FrontMatterNode{Variables: map[string]interface{}{"n": 1000000, "l": list}}
	_ = fm.BuildVariables()
	if fm.Variables["n"] != 1000000 || !reflect.DeepEqual(list, []interface{}{1, 2.5}) {
		t.Errorf("Variables changed: %#v", fm.Variables)
	}
}

// TestDecodeASTKeepsVariableIntegers: un entero de frontMatter.variables
// vuelve del JSON con todos sus dígitos, también uno de más de 2^53, que en
// float64 se redondea; un decimal vuelve float64.
func TestDecodeASTKeepsVariableIntegers(t *testing.T) {
	doc := NewAST(diagnostics.NewPosition(1, 1))
	doc.FrontMatter = NewFrontMatterNode(diagnostics.NewPosition(1, 1))
	doc.FrontMatter.Variables = map[string]interface{}{
		"n":   1000000,
		"big": int64(9007199254740993),
		"u":   uint64(18446744073709551615),
		"f":   0.00001,
		"fl":  1000000.0,
		"l":   []interface{}{int64(9007199254740993), 2.5},
		"m":   map[string]interface{}{"a": int64(9007199254740993)},
		"s":   "9007199254740993",
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeAST(data)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{
		"n":   int64(1000000),
		"big": int64(9007199254740993),
		"u":   uint64(18446744073709551615),
		"f":   0.00001,
		"fl":  int64(1000000),
		"l":   []interface{}{int64(9007199254740993), 2.5},
		"m":   map[string]interface{}{"a": int64(9007199254740993)},
		"s":   "9007199254740993",
	}
	if !reflect.DeepEqual(decoded.FrontMatter.Variables, want) {
		t.Errorf("decoded variables = %#v\nwant %#v", decoded.FrontMatter.Variables, want)
	}
	before, after := doc.FrontMatter.BuildVariables(), decoded.FrontMatter.BuildVariables()
	for k := range want {
		if a, b := fmt.Sprintf("%v", before[k]), fmt.Sprintf("%v", after[k]); a != b {
			t.Errorf("{{%s}}: %q before JSON, %q after", k, a, b)
		}
	}
}

// TestFrontMatterUnmarshalJSONKeepsIntegers: json.Unmarshal directo, sin
// DecodeAST (como lee el AST un filtro Go enlazado a core), también deja un
// entero de más de 2^53 con todos sus dígitos y -0 como 0.
func TestFrontMatterUnmarshalJSONKeepsIntegers(t *testing.T) {
	data := []byte(`{"type":"frontmatter","mode":"flex","title":"T","variables":{"big":9007199254740993,"f":0.00001,"nz":-0,"nzf":-0.0,"l":[9007199254740993],"s":"x"}}`)
	var fm FrontMatterNode
	if err := json.Unmarshal(data, &fm); err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{
		"big": int64(9007199254740993),
		"f":   0.00001,
		"nz":  int64(0),
		"nzf": float64(0),
		"l":   []interface{}{int64(9007199254740993)},
		"s":   "x",
	}
	if !reflect.DeepEqual(fm.Variables, want) {
		t.Errorf("Variables = %#v\nwant %#v", fm.Variables, want)
	}
	if math.Signbit(fm.Variables["nzf"].(float64)) {
		t.Error("-0.0 came back as -0")
	}
	if fm.Title != "T" || fm.Mode != "flex" || fm.Type != NodeTypeFrontMatter {
		t.Errorf("other fields lost: %+v", fm)
	}
	// Dentro de un AST completo, también con json.Unmarshal directo.
	var doc struct {
		FrontMatter *FrontMatterNode `json:"frontMatter"`
	}
	if err := json.Unmarshal([]byte(`{"frontMatter":`+string(data)+`}`), &doc); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%v", doc.FrontMatter.BuildVariables()["big"]); got != "9007199254740993" {
		t.Errorf("{{big}} after json.Unmarshal = %q", got)
	}
}

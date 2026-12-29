// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

// TestExportScales: el export solo declara los ejes que el tipo usa. Chart.js
// pinta toda escala declarada, así que un x/y de más ponía una rejilla y unas
// cifras ajenas encima del radar, del polar y del pastel.
func TestExportScales(t *testing.T) {
	data := [][]interface{}{{"A", 10.0, 1.0}, {"B", 20.0, 2.0}}
	for _, tc := range []struct {
		name        string
		chartType   string
		seriesTypes []string
		options     map[string]interface{}
		want        string
	}{
		{name: "radar", chartType: "radar", want: "r"},
		{name: "polar", chartType: "polarArea", want: "r"},
		{name: "pastel", chartType: "pie", want: ""},
		{name: "dona", chartType: "doughnut", want: ""},
		{name: "treemap", chartType: "treemap", want: ""},
		{name: "barras", chartType: "bar", want: "x y"},
		{name: "dispersión", chartType: "scatter", want: "x y"},
		{name: "combo", chartType: "combo", seriesTypes: []string{"bar", "line"}, want: "x y y1"},
		{name: "combo radial", chartType: "combo", seriesTypes: []string{"radar", "radar"}, want: "r"},
		{name: "el autor pide x", chartType: "radar", want: "r x",
			options: map[string]interface{}{"scales": map[string]interface{}{"x": map[string]interface{}{"display": true}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			elem := &ast.ChartElement{ChartType: tc.chartType, Data: data, Series: []string{"S1", "S2"}, SeriesTypes: tc.seriesTypes, Options: tc.options}
			cfg := decodeConfig(t, GenerateChartConfigForExport(elem))
			scales, _ := cfg["options"].(map[string]interface{})["scales"].(map[string]interface{})
			if got := strings.Join(slices.Sorted(maps.Keys(scales)), " "); got != tc.want {
				t.Errorf("scales = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestExportScales_RadialFont: la escala radial lleva la letra del export, y
// lo que escribe el autor gana.
func TestExportScales_RadialFont(t *testing.T) {
	elem := &ast.ChartElement{
		ChartType: "radar", Data: [][]interface{}{{"A", 10.0}, {"B", 20.0}}, Series: []string{"S"},
		Options: map[string]interface{}{"scales": map[string]interface{}{"r": map[string]interface{}{
			"ticks": map[string]interface{}{"font": map[string]interface{}{"size": 9}},
		}}},
	}
	r := scaleOf(t, decodeConfig(t, GenerateChartConfigForExport(elem)), "r")
	for block, want := range map[string]float64{"ticks": 9, "pointLabels": 18} {
		font, _ := r[block].(map[string]interface{})["font"].(map[string]interface{})
		if font["size"] != want {
			t.Errorf("scales.r.%s.font.size = %v, want %v", block, font["size"], want)
		}
	}
}

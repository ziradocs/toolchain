// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

// mockLogger es un logger simple para pruebas
type mockLogger struct{}

func (m *mockLogger) Error(message string, args ...interface{})              {}
func (m *mockLogger) Warn(message string, args ...interface{})               {}
func (m *mockLogger) Info(category, message string, args ...interface{})     {}
func (m *mockLogger) Debug(component, message string, args ...interface{})   {}
func (m *mockLogger) Progress(stage, operation string, progress int)         {}
func (m *mockLogger) Summary(operation string, stats map[string]interface{}) {}
func (m *mockLogger) SetLevel(level util.LogLevel)                           {}

func TestMapParser_CanParse(t *testing.T) {
	parser := &MapParser{}

	tests := []struct {
		name     string
		line     string
		mode     string
		expected bool
	}{
		{
			name:     "strict mode - valid map opening",
			line:     "<<map>>",
			mode:     "strict",
			expected: true,
		},
		{
			name:     "strict mode - map with whitespace",
			line:     "  <<map>>  ",
			mode:     "strict",
			expected: true,
		},
		{
			name:     "flex mode - valid map opening",
			line:     "<<map>>",
			mode:     "flex",
			expected: true,
		},
		{
			name:     "flex mode - map with whitespace",
			line:     "    <<map>>",
			mode:     "flex",
			expected: true,
		},
		{
			name:     "invalid - not a map",
			line:     "<<chart>>",
			mode:     "strict",
			expected: false,
		},
		{
			name:     "invalid - partial map tag",
			line:     "<<ma",
			mode:     "strict",
			expected: false,
		},
		{
			name:     "invalid - text content",
			line:     "This is regular text",
			mode:     "strict",
			expected: false,
		},
		{
			name:     "invalid - empty line",
			line:     "",
			mode:     "strict",
			expected: false,
		},
		{
			name:     "invalid - mermaid diagram",
			line:     "<<mermaid>>",
			mode:     "flex",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parser.CanParse(tt.line, tt.mode)
			if result != tt.expected {
				t.Errorf("CanParse() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestMapParser_Parse_BasicMap(t *testing.T) {
	parser := &MapParser{}
	mockLog := &mockLogger{}

	lines := []string{
		"<<map>>",
		"  type: world",
		"  zoom: 5",
		"  heatmap: true",
	}

	ctx := &ParseContext{
		Mode:        "strict",
		CurrentLine: 0,
		Logger:      mockLog,
		Lines:       lines,
	}

	result := parser.Parse(ctx, 0)

	// Verificar que no hay errores
	if result.Error != nil {
		t.Fatalf("Parse() error = %v, expected nil", result.Error)
	}

	// Verificar que se parseó correctamente
	if result.Element == nil {
		t.Fatal("Parse() Element = nil, expected MapElement")
	}

	mapElement, ok := result.Element.(*ast.MapElement)
	if !ok {
		t.Fatalf("Parse() Element type = %T, expected *ast.MapElement", result.Element)
	}

	// Verificar propiedades del mapa
	if mapElement.MapType != "world" {
		t.Errorf("MapType = %v, expected 'world'", mapElement.MapType)
	}

	if mapElement.Zoom != 5 {
		t.Errorf("Zoom = %v, expected 5", mapElement.Zoom)
	}

	if !mapElement.Heatmap {
		t.Errorf("Heatmap = %v, expected true", mapElement.Heatmap)
	}

	// Verificar líneas consumidas
	if result.ConsumedLines != 4 {
		t.Errorf("ConsumedLines = %v, expected 4", result.ConsumedLines)
	}
}

func TestMapParser_Parse_MapWithMarkers(t *testing.T) {
	parser := &MapParser{}
	mockLog := &mockLogger{}

	lines := []string{
		"<<map>>",
		"  type: world",
		"  zoom: 3",
		"  markers:",
		"  - lat: 40.7128",
		"    lng: -74.0060",
		"    label: \"New York\"",
		"    value: 100",
		"  - lat: 34.0522",
		"    lng: -118.2437",
		"    label: \"Los Angeles\"", "    value: 75",
	}

	ctx := &ParseContext{
		Mode:        "flex",
		CurrentLine: 0,
		Logger:      mockLog,
		Lines:       lines,
	}

	result := parser.Parse(ctx, 0)

	// Verificar que no hay errores
	if result.Error != nil {
		t.Fatalf("Parse() error = %v, expected nil", result.Error)
	}

	// Verificar elemento del mapa
	mapElement, ok := result.Element.(*ast.MapElement)
	if !ok {
		t.Fatalf("Parse() Element type = %T, expected *ast.MapElement", result.Element)
	}

	// Verificar propiedades básicas
	if mapElement.MapType != "world" {
		t.Errorf("MapType = %v, expected 'world'", mapElement.MapType)
	}

	if mapElement.Zoom != 3 {
		t.Errorf("Zoom = %v, expected 3", mapElement.Zoom)
	}

	// Verificar marcadores
	if len(mapElement.Markers) != 2 {
		t.Fatalf("Markers length = %v, expected 2", len(mapElement.Markers))
	}

	// Verificar primer marcador
	marker1 := mapElement.Markers[0]
	if marker1.Lat != 40.7128 {
		t.Errorf("Marker1 Lat = %v, expected 40.7128", marker1.Lat)
	}
	if marker1.Lng != -74.0060 {
		t.Errorf("Marker1 Lng = %v, expected -74.0060", marker1.Lng)
	}
	if marker1.Label != "New York" {
		t.Errorf("Marker1 Label = %v, expected 'New York'", marker1.Label)
	}
	if marker1.Value != 100 {
		t.Errorf("Marker1 Value = %v, expected 100", marker1.Value)
	}

	// Verificar segundo marcador
	marker2 := mapElement.Markers[1]
	if marker2.Lat != 34.0522 {
		t.Errorf("Marker2 Lat = %v, expected 34.0522", marker2.Lat)
	}
	if marker2.Lng != -118.2437 {
		t.Errorf("Marker2 Lng = %v, expected -118.2437", marker2.Lng)
	}
	if marker2.Label != "Los Angeles" {
		t.Errorf("Marker2 Label = %v, expected 'Los Angeles'", marker2.Label)
	}
	if marker2.Value != 75 {
		t.Errorf("Marker2 Value = %v, expected 75", marker2.Value)
	}
}

func TestMapParser_Parse_DefaultValues(t *testing.T) {
	parser := &MapParser{}
	mockLog := &mockLogger{}
	lines := []string{
		"<<map>>",
		"", // Línea vacía
	}

	ctx := &ParseContext{
		Mode:        "strict",
		CurrentLine: 0,
		Logger:      mockLog,
		Lines:       lines,
	}

	result := parser.Parse(ctx, 0)

	// Verificar que no hay errores
	if result.Error != nil {
		t.Fatalf("Parse() error = %v, expected nil", result.Error)
	}

	// Verificar elemento del mapa
	mapElement, ok := result.Element.(*ast.MapElement)
	if !ok {
		t.Fatalf("Parse() Element type = %T, expected *ast.MapElement", result.Element)
	}

	// Verificar valores por defecto
	if mapElement.MapType != "world" {
		t.Errorf("MapType = %v, expected 'world' (default)", mapElement.MapType)
	}

	if mapElement.Zoom != 0 {
		t.Errorf("Zoom = %v, expected 0 (default)", mapElement.Zoom)
	}

	if mapElement.Heatmap != false {
		t.Errorf("Heatmap = %v, expected false (default)", mapElement.Heatmap)
	}

	if len(mapElement.Markers) != 0 {
		t.Errorf("Markers length = %v, expected 0 (default)", len(mapElement.Markers))
	}
}

func TestMapParser_Parse_InvalidZoom(t *testing.T) {
	parser := &MapParser{}
	mockLog := &mockLogger{}
	lines := []string{
		"<<map>>",
		"  type: country",
		"  zoom: invalid_number",
		"  heatmap: false",
	}

	ctx := &ParseContext{
		Mode:        "flex",
		CurrentLine: 0,
		Logger:      mockLog,
		Lines:       lines,
	}

	result := parser.Parse(ctx, 0)

	// Verificar que no hay errores (debe usar valor por defecto)
	if result.Error != nil {
		t.Fatalf("Parse() error = %v, expected nil", result.Error)
	}

	// Verificar elemento del mapa
	mapElement, ok := result.Element.(*ast.MapElement)
	if !ok {
		t.Fatalf("Parse() Element type = %T, expected *ast.MapElement", result.Element)
	}

	// Verificar que usa el fallback para zoom inválido
	if mapElement.Zoom != 2 {
		t.Errorf("Zoom = %v, expected 2 (fallback for invalid value)", mapElement.Zoom)
	}

	// Verificar otras propiedades
	if mapElement.MapType != "country" {
		t.Errorf("MapType = %v, expected 'country'", mapElement.MapType)
	}

	if mapElement.Heatmap != false {
		t.Errorf("Heatmap = %v, expected false", mapElement.Heatmap)
	}
}

func TestMapParser_Parse_EmptyZoom(t *testing.T) {
	parser := &MapParser{}
	mockLog := &mockLogger{}
	lines := []string{
		"<<map>>",
		"  zoom:",
		"  type: region",
	}

	ctx := &ParseContext{
		Mode:        "strict",
		CurrentLine: 0,
		Logger:      mockLog,
		Lines:       lines,
	}

	result := parser.Parse(ctx, 0)

	// Verificar que no hay errores
	if result.Error != nil {
		t.Fatalf("Parse() error = %v, expected nil", result.Error)
	}

	// Verificar elemento del mapa
	mapElement, ok := result.Element.(*ast.MapElement)
	if !ok {
		t.Fatalf("Parse() Element type = %T, expected *ast.MapElement", result.Element)
	}

	// Verificar que zoom permanece en valor por defecto cuando está vacío
	if mapElement.Zoom != 0 {
		t.Errorf("Zoom = %v, expected 0 (default for empty value)", mapElement.Zoom)
	}
}

// Un marcador sin lng ya no aparece en 0 sin aviso: el parse reporta el
// error y conserva solo los marcadores con coordenadas completas.
func TestMapParser_Parse_IncompleteMarker(t *testing.T) {
	parser := &MapParser{}
	mockLog := &mockLogger{}

	lines := []string{
		"<<map>>",
		"  markers:",
		"  - lat: 40.7128",
		"    label: \"Incomplete marker\"",
		"  - lat: 51.5074",
		"    lng: -0.1278", "    label: \"London\"",
	}

	ctx := &ParseContext{
		Mode:        "flex",
		CurrentLine: 0,
		Logger:      mockLog,
		Lines:       lines,
	}

	result := parser.Parse(ctx, 0)
	if result.Error == nil || !strings.Contains(result.Error.Error(), "no lng") {
		t.Fatalf("Parse() error = %v, want missing-lng error", result.Error)
	}
	mapElement, ok := result.Element.(*ast.MapElement)
	if !ok {
		t.Fatalf("Parse() Element type = %T, expected *ast.MapElement", result.Element)
	}
	if len(mapElement.Markers) != 1 || mapElement.Markers[0].Label != "London" {
		t.Fatalf("Markers = %+v, want only London", mapElement.Markers)
	}
}

// Las otras formas de marcador tampoco caen a 0,0: inline con campos que
// faltan o no son números, y JSON sin position ni lat/lng.
func TestMapParser_MarkersWithoutCoordinatesFailClosed(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines []string
	}{
		{"inline one field", []string{"<<map>>", "  marker: 40.7128"}},
		{"inline lat not a number", []string{"<<map>>", "  marker: north, -74.0, \"A\""}},
		{"inline lng not a number", []string{"<<map>>", "  marker: 40.7, west, \"A\""}},
		{"yaml lat not a number", []string{"<<map>>", "  markers:", "  - lat: north", "    lng: 1"}},
		{"json no coordinates", []string{"```map", `{"markers": [{"popup": "Nowhere"}]}`, "```"}},
		{"json lat only", []string{"```map", `{"markers": [{"lat": 10, "popup": "Half"}]}`, "```"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &ParseContext{Mode: "flex", Logger: &mockLogger{}, Lines: tc.lines}
			result := (&MapParser{}).Parse(ctx, 0)
			if result.Error == nil {
				t.Fatalf("accepted marker without coordinates: %+v", result.Element)
			}
		})
	}
	// Un 0 explícito sigue siendo una coordenada válida.
	ctx := &ParseContext{Mode: "flex", Logger: &mockLogger{}, Lines: []string{"```map", `{"markers": [{"lat": 0, "lng": 0, "popup": "Null Island"}]}`, "```"}}
	result := (&MapParser{}).Parse(ctx, 0)
	if result.Error != nil || len(result.Element.(*ast.MapElement).Markers) != 1 {
		t.Fatalf("explicit 0,0 rejected: %v", result.Error)
	}
}

func TestMapParser_Parse_IndentationDetection(t *testing.T) {
	parser := &MapParser{}
	mockLog := &mockLogger{}

	lines := []string{
		"<<map>>",
		"    type: world",     // 4 espacios
		"    zoom: 6",         // 4 espacios
		"    markers:",        // 4 espacios
		"    - lat: 40.7128",  // 4 espacios
		"      lng: -74.0060", // 6 espacios (más indentado)		"Next slide content",     // Sin indentación, debe terminar el bloque
	}

	ctx := &ParseContext{
		Mode:        "flex",
		CurrentLine: 0,
		Logger:      mockLog,
		Lines:       lines,
	}

	result := parser.Parse(ctx, 0)

	// Verificar que no hay errores
	if result.Error != nil {
		t.Fatalf("Parse() error = %v, expected nil", result.Error)
	}

	// Verificar elemento del mapa
	mapElement, ok := result.Element.(*ast.MapElement)
	if !ok {
		t.Fatalf("Parse() Element type = %T, expected *ast.MapElement", result.Element)
	}

	// Verificar propiedades parseadas
	if mapElement.MapType != "world" {
		t.Errorf("MapType = %v, expected 'world'", mapElement.MapType)
	}

	if mapElement.Zoom != 6 {
		t.Errorf("Zoom = %v, expected 6", mapElement.Zoom)
	}

	// Debe haber parseado un marcador
	if len(mapElement.Markers) != 1 {
		t.Fatalf("Markers length = %v, expected 1", len(mapElement.Markers))
	}

	marker := mapElement.Markers[0]
	if marker.Lat != 40.7128 {
		t.Errorf("Marker Lat = %v, expected 40.7128", marker.Lat)
	}
	if marker.Lng != -74.0060 {
		t.Errorf("Marker Lng = %v, expected -74.0060", marker.Lng)
	}

	// Verificar que paró antes de "Next slide content"
	if result.ConsumedLines != 6 {
		t.Errorf("ConsumedLines = %v, expected 6", result.ConsumedLines)
	}
}

func TestParseLatLng(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected float64
	}{
		{
			name:     "positive latitude",
			input:    "40.7128",
			expected: 40.7128,
		},
		{
			name:     "negative longitude",
			input:    "-74.0060",
			expected: -74.0060,
		},
		{
			name:     "zero value",
			input:    "0",
			expected: 0.0,
		},
		{
			name:     "decimal value",
			input:    "51.5074",
			expected: 51.5074,
		},
		{
			name:     "value with spaces",
			input:    "  34.0522  ",
			expected: 34.0522,
		},
		{
			name:     "invalid value",
			input:    "invalid",
			expected: 0.0,
		},
		{
			name:     "empty value",
			input:    "",
			expected: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseLatLng(tt.input)
			if result != tt.expected {
				t.Errorf("parseLatLng(%v) = %v, expected %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestParseValue(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected float64
	}{
		{
			name:     "integer value",
			input:    "100",
			expected: 100.0,
		},
		{
			name:     "decimal value",
			input:    "75.5",
			expected: 75.5,
		},
		{
			name:     "zero value",
			input:    "0",
			expected: 0.0,
		},
		{
			name:     "negative value",
			input:    "-25",
			expected: -25.0,
		},
		{
			name:     "value with spaces",
			input:    "  42.5  ",
			expected: 42.5,
		},
		{
			name:     "invalid value",
			input:    "not_a_number",
			expected: 0.0,
		},
		{
			name:     "empty value",
			input:    "",
			expected: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, _ := parseValue(tt.input)
			if result != tt.expected {
				t.Errorf("parseValue(%v) = %v, expected %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestMapParser_Parse_OutOfBounds(t *testing.T) {
	parser := &MapParser{}
	mockLog := &mockLogger{}

	lines := []string{
		"<<map>>",
	}

	ctx := &ParseContext{
		Mode:        "strict",
		CurrentLine: 0,
		Logger:      mockLog,
		Lines:       lines,
	}

	// Intentar parsear más allá del final de las líneas
	result := parser.Parse(ctx, len(lines))

	// Debe retornar resultado vacío sin error
	if result.Error != nil {
		t.Errorf("Parse() error = %v, expected nil", result.Error)
	}

	if result.Element != nil {
		t.Errorf("Parse() Element = %v, expected nil", result.Element)
	}

	if result.ConsumedLines != 0 {
		t.Errorf("ConsumedLines = %v, expected 0", result.ConsumedLines)
	}
}

func TestMapParser_Parse_MinimalContent(t *testing.T) {
	parser := &MapParser{}
	mockLog := &mockLogger{}

	lines := []string{
		"<<map>>",
	}
	ctx := &ParseContext{
		Mode:        "strict",
		CurrentLine: 0,
		Logger:      mockLog,
		Lines:       lines,
	}

	result := parser.Parse(ctx, 0)

	// Verificar que no hay errores
	if result.Error != nil {
		t.Fatalf("Parse() error = %v, expected nil", result.Error)
	}

	// Verificar elemento del mapa
	mapElement, ok := result.Element.(*ast.MapElement)
	if !ok {
		t.Fatalf("Parse() Element type = %T, expected *ast.MapElement", result.Element)
	}

	// Verificar valores por defecto
	if mapElement.MapType != "world" {
		t.Errorf("MapType = %v, expected 'world'", mapElement.MapType)
	}

	if len(mapElement.Markers) != 0 {
		t.Errorf("Markers length = %v, expected 0", len(mapElement.Markers))
	}

	// Verificar líneas consumidas
	if result.ConsumedLines != 1 {
		t.Errorf("ConsumedLines = %v, expected 1", result.ConsumedLines)
	}
}

func TestMapParser_Parse_NoLogger(t *testing.T) {
	parser := &MapParser{}

	lines := []string{
		"<<map>>",
		"  type: world",
		"  zoom: 5",
	}

	ctx := &ParseContext{
		Mode:        "strict",
		CurrentLine: 0,
		Logger:      nil, // Sin logger
		Lines:       lines,
	}

	// Debe funcionar sin error incluso sin logger
	result := parser.Parse(ctx, 0)

	if result.Error != nil {
		t.Fatalf("Parse() error = %v, expected nil", result.Error)
	}

	if result.Element == nil {
		t.Fatal("Parse() Element = nil, expected MapElement")
	}

	mapElement, ok := result.Element.(*ast.MapElement)
	if !ok {
		t.Fatalf("Parse() Element type = %T, expected *ast.MapElement", result.Element)
	}

	if mapElement.Zoom != 5 {
		t.Errorf("Zoom = %v, expected 5", mapElement.Zoom)
	}
}

// Benchmark para medir el rendimiento del parser
func BenchmarkMapParser_Parse(b *testing.B) {
	parser := &MapParser{}
	mockLog := &mockLogger{}

	lines := []string{
		"<<map>>",
		"  type: world",
		"  zoom: 3",
		"  heatmap: true",
		"  markers:",
		"  - lat: 40.7128",
		"    lng: -74.0060",
		"    label: \"New York\"",
		"    value: 100",
		"  - lat: 34.0522",
		"    lng: -118.2437",
		"    label: \"Los Angeles\"",
		"    value: 75",
		"  - lat: 41.8781",
		"    lng: -87.6298",
		"    label: \"Chicago\"",
		"    value: 50",
	}
	ctx := &ParseContext{
		Mode:        "flex",
		CurrentLine: 0,
		Logger:      mockLog,
		Lines:       lines,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		result := parser.Parse(ctx, 0)
		if result.Error != nil {
			b.Fatalf("Parse() error = %v", result.Error)
		}
	}
}

func BenchmarkMapParser_CanParse(b *testing.B) {
	parser := &MapParser{}
	line := "<<map>>"
	mode := "strict"

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		parser.CanParse(line, mode)
	}
}

// TestMapParser_CanParse_FencedForm y TestMapParser_Parse_FencedJSON son el
// repro del audit 2026-09-11 (F4): un fence ```map no se reconocía en
// absoluto y degradaba a un bloque de código crudo. Espejo del soporte que
// ChartParser tiene para su propio fence (chart_test.go).
func TestMapParser_CanParse_FencedForm(t *testing.T) {
	parser := &MapParser{}
	tests := []struct {
		name     string
		line     string
		mode     string
		expected bool
	}{
		{"fenced flex triple backtick", "```map", "flex", true},
		{"fenced flex quadruple backtick", "````map", "flex", true},
		{"fenced strict not recognized", "```map", "strict", false},
		{"fenced wrong lang", "```json", "flex", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parser.CanParse(tt.line, tt.mode); got != tt.expected {
				t.Errorf("CanParse(%q, %q) = %v, want %v", tt.line, tt.mode, got, tt.expected)
			}
		})
	}
}

// TestMapParser_Parse_FencedJSON usa el mismo shape Leaflet-nativo
// (position/popup) que examples/webp_test.doclang, el repro real del
// hallazgo.
func TestMapParser_Parse_FencedJSON(t *testing.T) {
	parser := &MapParser{}
	ctx := &ParseContext{
		Mode: "flex",
		Lines: []string{
			"```map",
			`{`,
			`  "center": [40.7128, -74.0060],`,
			`  "zoom": 12,`,
			`  "markers": [`,
			`    {"position": [40.7128, -74.0060], "popup": "New York City"}`,
			`  ]`,
			`}`,
			"```",
		},
	}

	result := parser.Parse(ctx, 0)
	if result.Error != nil {
		t.Fatalf("Parse() error = %v", result.Error)
	}
	mapElement, ok := result.Element.(*ast.MapElement)
	if !ok {
		t.Fatalf("Element is not MapElement: %T", result.Element)
	}
	if mapElement.Center == nil || mapElement.Center.Lat != 40.7128 || mapElement.Center.Lng != -74.0060 {
		t.Errorf("Center = %+v, want {40.7128 -74.0060}", mapElement.Center)
	}
	if mapElement.Zoom != 12 {
		t.Errorf("Zoom = %d, want 12", mapElement.Zoom)
	}
	if len(mapElement.Markers) != 1 {
		t.Fatalf("expected 1 marker, got %d", len(mapElement.Markers))
	}
	m := mapElement.Markers[0]
	if m.Lat != 40.7128 || m.Lng != -74.0060 {
		t.Errorf("marker lat/lng = %v/%v, want 40.7128/-74.0060 (from \"position\")", m.Lat, m.Lng)
	}
	if m.Label != "New York City" {
		t.Errorf("marker Label = %q, want \"New York City\" (from \"popup\")", m.Label)
	}
	if result.ConsumedLines != 9 {
		t.Errorf("ConsumedLines = %d, want 9", result.ConsumedLines)
	}
}

func TestMapParser_Parse_FencedJSON_LatLngLabelFields(t *testing.T) {
	// Forma alternativa: lat/lng/label sueltos en vez de position/popup.
	parser := &MapParser{}
	ctx := &ParseContext{
		Mode: "flex",
		Lines: []string{
			"```map",
			`{"markers": [{"lat": 1.5, "lng": 2.5, "label": "Direct fields"}]}`,
			"```",
		},
	}
	result := parser.Parse(ctx, 0)
	mapElement := result.Element.(*ast.MapElement)
	if len(mapElement.Markers) != 1 {
		t.Fatalf("expected 1 marker, got %d", len(mapElement.Markers))
	}
	m := mapElement.Markers[0]
	if m.Lat != 1.5 || m.Lng != 2.5 || m.Label != "Direct fields" {
		t.Errorf("marker = %+v, want {Lat:1.5 Lng:2.5 Label:\"Direct fields\"}", m)
	}
}

func TestMapParser_Parse_FencedInvalidJSON(t *testing.T) {
	parser := &MapParser{}
	ctx := &ParseContext{
		Mode: "flex",
		Lines: []string{
			"```map",
			`{not valid json`,
			"```",
		},
	}
	result := parser.Parse(ctx, 0)
	if _, ok := result.Element.(*ast.MapElement); !ok {
		t.Fatalf("Element is not MapElement: %T", result.Element)
	}
	found := false
	for _, d := range result.Diagnostics {
		if d.RuleID == "MAP002" {
			found = true
		}
	}
	if !found {
		t.Error("expected a MAP002 diagnostic for invalid JSON")
	}
}

// En JSON, un "value" de 0 es un valor; uno ausente o null no lo es.
func TestMapParser_JSONMarkerValueOfZero(t *testing.T) {
	ctx := &ParseContext{Mode: "flex", Logger: &mockLogger{}, Lines: []string{"```map",
		`{"markers": [{"lat": 1, "lng": 2, "value": 0}, {"lat": 1, "lng": 2}, {"lat": 1, "lng": 2, "value": null}, {"lat": 1, "lng": 2, "value": 7}]}`, "```"}}
	result := (&MapParser{}).Parse(ctx, 0)
	if result == nil || result.Error != nil {
		t.Fatalf("does not parse: %+v", result)
	}
	markers := result.Element.(*ast.MapElement).Markers
	for i, want := range []bool{true, false, false, true} {
		if markers[i].HasValue() != want {
			t.Errorf("marker %d has a value: %v, want %v", i, markers[i].HasValue(), want)
		}
	}
}

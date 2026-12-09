// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package linter

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/layouts"
)

// layoutContentContractPath es el contrato de contenido por layout publicado
// como dato, junto a schema/ast.schema.json. Lo consumen aplicaciones que
// deciden cómo dibujar una lámina según lo que su layout admite (por ejemplo,
// dibujar como lámina de contenido un hero que trae un bloque prohibido), sin
// copiar a mano GetSlideLayoutSchemas().
const layoutContentContractPath = "../../schema/layout-content-v1.json"

// layoutContentContractVersion es la versión del FORMATO del contrato, no la
// del AST (ast.SchemaVersion) ni la de core. Sube el mayor si se quita o
// renombra un campo; sube el menor si se agrega uno. Un cambio de datos
// (otro elemento prohibido, otro límite) no la mueve: eso lo dice el diff del
// archivo.
const layoutContentContractVersion = "1.0.0"

var updateLayoutContentContract = flag.Bool("update", false,
	"regenera "+layoutContentContractPath+" a partir de GetSlideLayoutSchemas()")

type layoutContentContract struct {
	Comment       string                         `json:"$comment"`
	SchemaVersion string                         `json:"schemaVersion"`
	Layouts       map[string]layoutContentSchema `json:"layouts"`
	// Aliases: nombre reconocido → layout canónico (core/layouts). El alias
	// se dibuja como su canónico, pero el linter NO le aplica el schema del
	// canónico: valida el nombre tal cual lo escribió el autor.
	Aliases map[string]string `json:"aliases"`
	// SchemalessLayouts: nombres reconocidos que no tienen schema; el linter
	// no los valida.
	SchemalessLayouts []string `json:"schemalessLayouts"`
}

// layoutContentSchema es la forma exportable de SlideLayoutSchema: sin el
// Validator (es una función) y sin omitempty, para que un consumidor vea
// siempre las cinco claves.
type layoutContentSchema struct {
	RequiredProperties []string `json:"requiredProperties"`
	ForbiddenElements  []string `json:"forbiddenElements"`
	MinElements        int      `json:"minElements"`
	MaxElements        int      `json:"maxElements"`
	ValidationRules    []string `json:"validationRules"`
}

func contractStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func buildLayoutContentContract() layoutContentContract {
	contract := layoutContentContract{
		Comment: "Generado por `go test ./linter -run TestLayoutContentContract -update` " +
			"(en core/) desde GetSlideLayoutSchemas(); no editar a mano. " +
			"forbiddenElements usa el valor de NodeType del AST (el campo `type` de cada elemento) " +
			"y solo se compara contra los elementos de primer nivel de la lámina. " +
			"maxElements 0 = sin límite. validationRules lista solo los nombres de las " +
			"reglas con función propia. Un alias no hereda el schema de su canónico.",
		SchemaVersion:     layoutContentContractVersion,
		Layouts:           map[string]layoutContentSchema{},
		Aliases:           map[string]string{},
		SchemalessLayouts: []string{},
	}

	schemas := GetSlideLayoutSchemas()
	for name, schema := range schemas {
		rules := []string{}
		for _, rule := range schema.ValidationRules {
			rules = append(rules, rule.Name)
		}
		contract.Layouts[name] = layoutContentSchema{
			RequiredProperties: contractStrings(schema.RequiredProperties),
			ForbiddenElements:  contractStrings(schema.ForbiddenElements),
			MinElements:        schema.MinElements,
			MaxElements:        schema.MaxElements,
			ValidationRules:    rules,
		}
	}

	// KnownSlideTypes ya viene en orden alfabético.
	for _, name := range layouts.KnownSlideTypes() {
		if canonical := layouts.CanonicalSlideType(name); canonical != name {
			contract.Aliases[name] = canonical
		}
		if _, ok := schemas[name]; !ok {
			contract.SchemalessLayouts = append(contract.SchemalessLayouts, name)
		}
	}
	return contract
}

func marshalLayoutContentContract(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	// encoding/json ordena las claves de los mapas: la salida es determinista.
	if err := enc.Encode(buildLayoutContentContract()); err != nil {
		t.Fatalf("no se pudo serializar el contrato: %v", err)
	}
	return buf.Bytes()
}

// TestLayoutContentContract falla si schema/layout-content-v1.json no
// coincide con GetSlideLayoutSchemas() y el catálogo de core/layouts. Para
// regenerarlo después de cambiar un schema:
//
//	cd core && go test ./linter -run TestLayoutContentContract -update
func TestLayoutContentContract(t *testing.T) {
	want := marshalLayoutContentContract(t)

	if *updateLayoutContentContract {
		if err := os.WriteFile(filepath.FromSlash(layoutContentContractPath), want, 0o644); err != nil {
			t.Fatalf("no se pudo escribir %s: %v", layoutContentContractPath, err)
		}
		return
	}

	got, err := os.ReadFile(filepath.FromSlash(layoutContentContractPath))
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v (regenéralo con `go test ./linter -run TestLayoutContentContract -update`)", layoutContentContractPath, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s no coincide con GetSlideLayoutSchemas(); regenéralo con "+
			"`cd core && go test ./linter -run TestLayoutContentContract -update` y revisa el diff.\n--- esperado ---\n%s",
			layoutContentContractPath, want)
	}
}

// TestLayoutContentContract_HeroForbidsHeavyBlocks fija la lista del hero: lo
// que una aplicación usa para decidir que un hero con un bloque pesado se
// dibuja como lámina de contenido.
func TestLayoutContentContract_HeroForbidsHeavyBlocks(t *testing.T) {
	hero := GetSlideLayoutSchemas()["hero"]
	forbidden := map[string]bool{}
	for _, f := range hero.ForbiddenElements {
		forbidden[f] = true
	}
	for _, f := range []string{
		"code", "code_group", "table", "chart", "mermaid", "plantuml",
		"map", "grid", "special_block", "math", "media", "quiz", "poll",
	} {
		if !forbidden[f] {
			t.Errorf("hero debería prohibir %q", f)
		}
	}
	for _, a := range []string{"text", "points", "checklist", "quote", "metric", "image", "directive", "heading"} {
		if forbidden[a] {
			t.Errorf("hero no debería prohibir %q", a)
		}
	}
}

// Por el dispatch real: un hero con bloques pesados da un
// LAYOUT_FORBIDDEN_ELEMENT por bloque, en Warning (la severidad de siempre),
// y los admitidos no dan ninguno.
func TestSlideLayoutValidation_HeroHeavyBlocksAreForbiddenWarnings(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	block := ast.NewContentBlock(pos, "hero")
	block.Title = "Lanzamiento"
	block.Elements = append(block.Elements,
		ast.NewTextElement(pos, "Una entrada corta"),
		ast.NewQuoteElement(pos, "Una cita"),
		ast.NewMetricElement(pos),
		ast.NewTableElement(pos),
		ast.NewSpecialBlockElement(pos, "info", "un aviso"),
		ast.NewCodeGroupElement(pos),
	)

	diags := (&SlideLayoutValidationRule{}).Check(block)

	var forbidden []string
	for _, d := range diags {
		if d.Code != "LAYOUT_FORBIDDEN_ELEMENT" {
			continue
		}
		if d.Severity != diagnostics.Warning {
			t.Errorf("LAYOUT_FORBIDDEN_ELEMENT severity = %v, want Warning", d.Severity)
		}
		forbidden = append(forbidden, d.Message)
	}
	want := []string{
		"Element type 'table' is not recommended for 'hero' slides",
		"Element type 'special_block' is not recommended for 'hero' slides",
		"Element type 'code_group' is not recommended for 'hero' slides",
	}
	if len(forbidden) != len(want) {
		t.Fatalf("LAYOUT_FORBIDDEN_ELEMENT = %q, want %q", forbidden, want)
	}
	for i := range want {
		if forbidden[i] != want[i] {
			t.Errorf("LAYOUT_FORBIDDEN_ELEMENT[%d] = %q, want %q", i, forbidden[i], want[i])
		}
	}
}

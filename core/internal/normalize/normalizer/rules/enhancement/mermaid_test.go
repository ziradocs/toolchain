// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package enhancement

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMermaidRule_Apply(t *testing.T) {
	rule := NewMermaidRule()

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name: "Simple mermaid graph conversion",
			input: `### Diagrama de Tipos de Ataques

` + "```mermaid" + `
graph TD
    A[Ciberataques a PyMEs] --> B[Phishing 35%]
    A --> C[Ransomware 28%]
    A --> D[Malware 18%]
` + "```" + `

**Descripción del diagrama:**`, expected: `### Diagrama de Tipos de Ataques

<<mermaid>>
  graph TD
  A[Ciberataques a PyMEs] --> B[Phishing 35%]
  A --> C[Ransomware 28%]
  A --> D[Malware 18%]
<<end>>

**Descripción del diagrama:**`,
		},
		{
			name: "Sequence diagram conversion",
			input: `## Proceso de Respuesta

` + "```mermaid" + `
sequenceDiagram
    participant U as User
    participant S as Server
    U->>S: Request
    S-->>U: Response
` + "```" + `

### Puntos Clave:`, expected: `## Proceso de Respuesta

<<mermaid>>
  sequenceDiagram
  participant U as User
  participant S as Server
  U->>S: Request
  S-->>U: Response
<<end>>

### Puntos Clave:`,
		},
		{
			name: "Multiple mermaid blocks",
			input: `## Diagrama 1

` + "```mermaid" + `
graph LR
    A --> B
` + "```" + `

## Diagrama 2

` + "```mermaid" + `
pie title Distribución
    "A" : 45
    "B" : 55
` + "```" + ``, expected: `## Diagrama 1

<<mermaid>>
  graph LR
  A --> B
<<end>>

## Diagrama 2

<<mermaid>>
  pie title Distribución
  "A" : 45
  "B" : 55
<<end>>`,
		},
		{
			name: "No mermaid blocks",
			input: `## Regular content

This is just regular markdown content without mermaid blocks.

### Another section

Some more content here.`,
			expected: `## Regular content

This is just regular markdown content without mermaid blocks.

### Another section

Some more content here.`,
		},
		{
			name: "Empty mermaid block",
			input: `## Empty diagram

` + "```mermaid" + `

` + "```" + `

Content after.`,
			expected: `## Empty diagram

<<mermaid>>
<<end>>

Content after.`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := rule.Apply(tt.input)
			if err != nil {
				t.Errorf("MermaidRule.Apply() error = %v", err)
				return
			}
			if result != tt.expected {
				t.Errorf("MermaidRule.Apply() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestMermaidRule_CleanMermaidContent(t *testing.T) {
	rule := NewMermaidRule()

	tests := []struct {
		name     string
		input    string
		expected string
	}{{
		name: "Clean simple graph",
		input: `graph TD
    A[Start] --> B[End]
    B --> C[Finish]`,
		expected: `  graph TD
  A[Start] --> B[End]
  B --> C[Finish]`,
	},
		{
			name: "Clean with empty lines",
			input: `graph TD
    A[Start] --> B[End]

    B --> C[Finish]


`,
			expected: `  graph TD
  A[Start] --> B[End]

  B --> C[Finish]`,
		},
		{
			name: "Already indented content",
			input: `  graph TD
      A[Start] --> B[End]`,
			expected: `  graph TD
  A[Start] --> B[End]`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := rule.cleanMermaidContent(tt.input)
			if result != tt.expected {
				t.Errorf("cleanMermaidContent() = %q, want %q", result, tt.expected)
			}
		})
	}
}

func TestMermaidRule_Metadata(t *testing.T) {
	rule := NewMermaidRule()

	if rule.Priority() != 4 {
		t.Errorf("Priority() = %v, want %v", rule.Priority(), 4)
	}

	expectedDesc := "Convierte bloques de código Mermaid de formato markdown (```mermaid) al formato SlideLang (<<mermaid>>)"
	if rule.Description() != expectedDesc {
		t.Errorf("Description() = %v, want %v", rule.Description(), expectedDesc)
	}
}

// TestMermaidRule_Integration prueba la regla con archivos reales usando testdata
func TestMermaidRule_Integration(t *testing.T) {
	rule := NewMermaidRule()

	// Leer archivo de entrada
	inputPath := filepath.Join("testdata", "mermaid_input.slidelang")
	inputContent, err := os.ReadFile(inputPath)
	if err != nil {
		t.Fatalf("Error reading input file: %v", err)
	}

	// Leer archivo esperado
	expectedPath := filepath.Join("testdata", "mermaid_expected.slidelang")
	expectedContent, err := os.ReadFile(expectedPath)
	if err != nil {
		t.Fatalf("Error reading expected file: %v", err)
	}

	// Aplicar la regla
	result, err := rule.Apply(string(inputContent))
	if err != nil {
		t.Fatalf("MermaidRule.Apply() error = %v", err)
	}

	// Comparar resultado
	if result != string(expectedContent) {
		t.Errorf("Integration test failed. Got:\n%s\n\nExpected:\n%s", result, string(expectedContent))

		// Crear archivo de salida para debugging
		outputPath := filepath.Join("testdata", "mermaid_actual.slidelang")
		if writeErr := os.WriteFile(outputPath, []byte(result), 0644); writeErr == nil {
			t.Logf("Actual output written to: %s", outputPath)
		}
	}
}

// BenchmarkMermaidRule_Apply benchmarks para medir performance
func BenchmarkMermaidRule_Apply(b *testing.B) {
	rule := NewMermaidRule()

	// Contenido de prueba con múltiples bloques mermaid
	content := `## Test

` + "```mermaid" + `
graph TD
    A --> B
    B --> C
` + "```" + `

## Test 2

` + "```mermaid" + `
sequenceDiagram
    A->>B: Hello
    B-->>A: Hi
` + "```" + `

Regular content here.`

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := rule.Apply(content)
		if err != nil {
			b.Fatalf("Error in benchmark: %v", err)
		}
	}
}

// Una cerca ```mermaid vacía cierra en su ``` y no llega hasta la siguiente
// línea con ``` del documento.
func TestMermaidRule_EmptyFenceClosesOnItsOwnFence(t *testing.T) {
	rule := NewMermaidRule()
	tests := []struct{ in, want string }{
		{"```mermaid\n```\n\ntexto\n\n## Dos\n\n```js\nx\n```\n", "<<mermaid>>\n<<end>>\n\ntexto\n\n## Dos\n\n```js\nx\n```\n"},
		{"```mermaid\n```\n\n```mermaid\n```\n", "<<mermaid>>\n<<end>>\n\n<<mermaid>>\n<<end>>\n"},
		{"```mermaid\n\n```\ntexto\n```\n", "<<mermaid>>\n<<end>>\ntexto\n```\n"},
		{"```mermaid\ngraph TD\n```\n\n```mermaid\n```\n", "<<mermaid>>\n  graph TD\n<<end>>\n\n<<mermaid>>\n<<end>>\n"},
		// Una cerca de cuatro backticks o de tildes se convierte igual que una
		// de tres (antes el patrón la leía desde su segundo backtick y dejaba
		// uno suelto de cada lado).
		{"````mermaid\n````\n\ntexto\n", "<<mermaid>>\n<<end>>\n\ntexto\n"},
		{"````mermaid\ngraph TD\n````\n", "<<mermaid>>\n  graph TD\n<<end>>\n"},
		{"~~~mermaid\ngraph TD\n~~~\n", "<<mermaid>>\n  graph TD\n<<end>>\n"},
		{"~~~mermaid\ngraph TD\n", "~~~mermaid\ngraph TD\n"},
		// Una ```` cierra una cerca de tres (CommonMark, internal/fence).
		{"```mermaid\ngraph TD\n````\n", "<<mermaid>>\n  graph TD\n<<end>>\n"},
		// Cada bloque se reemplaza en su lugar: el texto de la cerca vacía de
		// abajo también está dentro de la de cuatro de arriba.
		{"````mermaid\n````\n\n```mermaid\n```\n", "<<mermaid>>\n<<end>>\n\n<<mermaid>>\n<<end>>\n"},
		// Un ```mermaid dentro del cuerpo de un <<mermaid>> es del diagrama.
		{"<<mermaid>>\n  graph TD\n  ```mermaid\n  x\n  ```\n\ntexto\n", "<<mermaid>>\n  graph TD\n  ```mermaid\n  x\n  ```\n\ntexto\n"},
		// Un ```mermaid dentro de otra cerca de código es código.
		{"````md\n```mermaid\n```\n````\n", "````md\n```mermaid\n```\n````\n"},
	}
	for _, tt := range tests {
		got, err := rule.Apply(tt.in)
		if err != nil {
			t.Fatal(err)
		}
		if got != tt.want {
			t.Errorf("Apply(%q)\n got %q\nwant %q", tt.in, got, tt.want)
		}
	}
}

// Lo mismo cuando otro bloque del texto está en una fórmula
// (replaceBlocks con bloques marcados): la cerca vacía no tiene cuerpo y no se lee fuera
// del texto.
func TestMermaidRule_EmptyFenceNextToAFormula(t *testing.T) {
	in := "$$\n```mermaid\nx\n```\n$$\n\n```mermaid\n```\n\ntexto\n"
	got, err := NewMermaidRule().Apply(in)
	if err != nil {
		t.Fatal(err)
	}
	if want := "$$\n```mermaid\nx\n```\n$$\n\n<<mermaid>>\n<<end>>\n\ntexto\n"; got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// En una columna cruda de grid el parser no lee elementos: el bloque
// convertido va sin <<end>>, como antes, porque ahí sería texto de la columna
// y fmt --strict no lo podría escribir. En una columna tipada o en un :::note
// sí lleva su <<end>>.
func TestMermaidRule_RawGridColumnHasNoEnd(t *testing.T) {
	rule := NewMermaidRule()
	for in, want := range map[string]string{
		"::: grid\n::: column\n```mermaid\ngraph TD\n```\n:::\n:::\n":       "::: grid\n::: column\n<<mermaid>>\n  graph TD\n:::\n:::\n",
		"::: grid\n::: column typed\n```mermaid\ngraph TD\n```\n:::\n:::\n": "::: grid\n::: column typed\n<<mermaid>>\n  graph TD\n<<end>>\n:::\n:::\n",
		":::note\n```mermaid\ngraph TD\n```\n:::\n":                         ":::note\n<<mermaid>>\n  graph TD\n<<end>>\n:::\n",
	} {
		got, err := rule.Apply(in)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("Apply(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

// Package transform implementa la etapa de transformación del AST (issue
// #240, decisión C del plan OSS): un pase ordenado que corre entre parse y
// lint, formado por transforms BUILT-IN (registrados por core — p. ej. la
// numeración de refs cruzadas de #239) seguidos de FILTROS DE TERCEROS
// (--filter, procesos externos estilo Pandoc Lua-filters).
//
// # Por qué filtros de terceros = proceso externo, no una API Go
//
// core/doc.go es explícito: el único contrato de terceros
// versionado por semver es el AST serializado vía --format json
// (ast.SchemaVersion). No hay compromiso de estabilidad sobre ninguna firma
// de Go. Un filtro de terceros que importara este paquete y recibiera un
// *ast.AST en proceso estaría atado a un contrato Go inestable — en cambio,
// un filtro externo que habla JSON por stdin/stdout monta sobre el contrato
// que SÍ está versionado y es el que el ecosistema puede consumir sin
// nuestras herramientas.
//
// # Garantía de seguridad — por qué NO se usa el JSON "de salida"
//
// El AST que un filtro recibe y devuelve es el AST SEMÁNTICO CRUDO —serializado
// con encoding/json estándar (json.Marshal(doc)), NUNCA vía el camino que
// usa RenderASTJSON (BuildVariables + PopulateInlineHTML + serialize)—.
// Ese camino hornea los campos "*HTML" ya pre-renderizados y pre-sanitizados
// en el JSON; si un filtro los recibiera y los reenviara (o los mutara) sin
// pasar por el sanitizador, --filter se volvería una vía directa de
// inyección de HTML no sanitizado hacia --format json y el viewer — un
// bypass del gate de seguridad XSS del MVP. Por eso:
//  1. La etapa corre ANTES de PopulateInlineHTML (los *HTML de origen ya
//     están vacíos en este punto del pipeline).
//  2. Al decodificar la respuesta del subproceso (que igual podría rellenar
//     esos campos por su cuenta), RunFilters llama ast.ClearRenderedHTML
//     como defensa en profundidad — nunca se confía en el *HTML que devuelve
//     un proceso externo. *HTML se re-deriva después por el camino normal.
package transform

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"reflect"
	"time"

	"go.ziradocs.com/core/v2/ast"
)

// Transform es la firma de un transform BUILT-IN: recibe el AST ya parseado
// (en el slot post-parse/pre-lint) y devuelve el AST transformado, o un
// error que aborta el build. Registrado por core (p. ej. el pase de
// numeración de #239), no por terceros — para terceros ver RunFilters.
type Transform func(*ast.AST) (*ast.AST, error)

// DefaultFilterTimeout es el presupuesto de tiempo por invocación de un
// filtro externo — mismo orden de magnitud que util.DefaultParseTimeout
// (30s), pero un valor propio: un filtro de terceros es un proceso
// completamente fuera de nuestro control, y ese es exactamente el caso que
// justifica no compartir la constante con el parser.
const DefaultFilterTimeout = 30 * time.Second

// RunBuiltins aplica cada Transform de builtins en orden, pasando la salida
// de uno como entrada del siguiente. Se detiene en el primer error.
func RunBuiltins(doc *ast.AST, builtins []Transform) (*ast.AST, error) {
	for i, t := range builtins {
		hadNestedLists := ast.UsesNestedListTypes(doc)
		hadHeadings := ast.UsesTypedHeadings(doc)
		hadStarts := ast.UsesListStart(doc)
		hadMathSource := ast.UsesMathSource(doc)
		hadHardBreaks := ast.UsesHardBreaks(doc)
		var err error
		doc, err = t(doc)
		if err != nil {
			return nil, fmt.Errorf("built-in transform #%d: %w", i, err)
		}
		if doc == nil {
			return nil, fmt.Errorf("built-in transform #%d devolvió un AST nil", i)
		}
		if hadNestedLists && !ast.UsesNestedListTypes(doc) {
			return nil, fmt.Errorf("built-in transform #%d removed nested list types", i)
		}
		if hadStarts && !ast.UsesListStart(doc) {
			return nil, fmt.Errorf("built-in transform #%d removed list starts", i)
		}
		if hadMathSource && !ast.UsesMathSource(doc) && hasMathElement(doc) {
			return nil, fmt.Errorf("built-in transform #%d removed math-source-v1", i)
		}
		if hadHardBreaks && !ast.UsesHardBreaks(doc) && ast.HasHardBreakSyntax(doc) {
			return nil, fmt.Errorf("built-in transform #%d removed hard-breaks-v1", i)
		}
		if hadHeadings && !ast.UsesTypedHeadings(doc) {
			return nil, fmt.Errorf("built-in transform #%d removed typed headings", i)
		}
		if !hadHardBreaks && ast.UsesHardBreaks(doc) {
			// Un `<br>` que era texto pasó a ser un salto sin que la fuente
			// cambie: `[ver \ref{fig:a}](u<br>v)` deja de ser un enlace cuando
			// \ref se vuelve el suyo.
			ast.SetTableContract(doc)
		}
		if issues := ast.ValidateNodeIDs(doc); len(issues) != 0 {
			return nil, fmt.Errorf("built-in transform #%d: %s", i, issues[0].String())
		}
		if ast.DeclaresExtendedContract(doc) {
			if err := ast.ValidateTableContract(doc); err != nil {
				return nil, fmt.Errorf("built-in transform #%d: %w", i, err)
			}
		}
	}
	return doc, nil
}

// RunFilters ejecuta cada binario en filterPaths, en orden, como subproceso:
// serializa doc a JSON crudo (SIN *HTML — ver el docstring del paquete),
// lo escribe al stdin del filtro, lee el AST transformado de su stdout, lo
// decodifica y blanquea cualquier *HTML que el filtro haya dejado antes de
// pasarlo al siguiente filtro o de devolverlo. Se detiene en el primer error
// (exit code no-cero, timeout, o JSON inválido) — el mensaje incluye stderr
// del filtro para diagnóstico.
func RunFilters(doc *ast.AST, filterPaths []string, timeout time.Duration) (*ast.AST, error) {
	for _, path := range filterPaths {
		var nestedFingerprints map[string]ast.NestedListFingerprint
		var headingFingerprints map[string]int
		var startFingerprints map[string]ast.NestedListFingerprint
		if ast.UsesExtensions(doc) {
			if err := ast.ValidateTableContract(doc); err != nil {
				return nil, fmt.Errorf("filter %q input: %w", path, err)
			}
			if ast.UsesTableRows(doc) {
				if err := ast.FilterTableIdentityReady(doc); err != nil {
					return nil, fmt.Errorf("filter %q: %w", path, err)
				}
			}
			if ast.UsesNestedListTypes(doc) {
				var err error
				nestedFingerprints, err = ast.NestedListFingerprints(doc)
				if err != nil {
					return nil, fmt.Errorf("filter %q: %w", path, err)
				}
			}
			if ast.UsesListStart(doc) {
				var err error
				startFingerprints, err = ast.ListStartFingerprints(doc)
				if err != nil {
					return nil, fmt.Errorf("filter %q: %w", path, err)
				}
			}
			if ast.UsesTypedHeadings(doc) {
				headingFingerprints = ast.TypedHeadingFingerprints(doc)
			}
			if err := negotiateASTCapabilities(path, timeout, doc); err != nil {
				return nil, fmt.Errorf("filter %q: %w", path, err)
			}
		}
		var err error
		before := doc
		doc, err = runExternalFilter(doc, path, timeout)
		if err != nil {
			return nil, fmt.Errorf("filter %q: %w", path, err)
		}
		// Una fila corta que completó el decode de un filtro anterior ya no
		// se ve corta en la salida de este: su aviso (TABLE010) viaja aparte.
		ast.CarryDecodePaddedRows(before, doc)
		if ast.UsesTableRows(before) {
			if !ast.UsesTableRows(doc) || !reflect.DeepEqual(ast.TableIdentityOwners(before), ast.TableIdentityOwners(doc)) {
				return nil, fmt.Errorf("filter %q: table row/cell identities or capability were removed or changed", path)
			}
		}
		if ast.UsesNestedListTypes(before) {
			if !ast.UsesNestedListTypes(doc) {
				return nil, fmt.Errorf("filter %q: nested list types or capability were removed", path)
			}
			afterFingerprints, err := ast.NestedListFingerprints(doc)
			if err != nil {
				return nil, fmt.Errorf("filter %q: %w", path, err)
			}
			if !reflect.DeepEqual(nestedFingerprints, afterFingerprints) {
				return nil, fmt.Errorf("filter %q: nested list nodeId ownership or list types changed", path)
			}
		}
		if mathSourceLost(before, doc) {
			return nil, fmt.Errorf("filter %q: math-source-v1 was removed while equations remain", path)
		}
		if hardBreaksLost(before, doc) {
			return nil, fmt.Errorf("filter %q: hard-breaks-v1 was removed while <br> line breaks remain", path)
		}
		if ast.UsesListStart(before) {
			after, err := ast.ListStartFingerprints(doc)
			if err != nil || !ast.UsesListStart(doc) || !reflect.DeepEqual(startFingerprints, after) {
				return nil, fmt.Errorf("filter %q: list starts or nodeId ownership changed", path)
			}
		}
		if ast.UsesTypedHeadings(before) {
			if !ast.UsesTypedHeadings(doc) {
				return nil, fmt.Errorf("filter %q: typed headings or capability were removed", path)
			}
			if !reflect.DeepEqual(headingFingerprints, ast.TypedHeadingFingerprints(doc)) {
				return nil, fmt.Errorf("filter %q: typed heading nodeId set or levels changed", path)
			}
		}
		if issues := ast.ValidateNodeIDs(doc); len(issues) != 0 {
			return nil, fmt.Errorf("filter %q: %s", path, issues[0].String())
		}
	}
	return doc, nil
}

// mathSourceLost reporta si after perdió la política math-source-v1 que
// before tenía mientras todavía le quedan fórmulas. La política dice que el
// contenido de TODA fórmula es LaTeX literal (espacios, líneas en blanco y
// sangría incluidos); quitarla con fórmulas presentes haría que el resto del
// pipeline las leyera con la semántica legada, que recorta, y eso cambia el
// contenido sin avisar. Es lo que protege la regla desde b1dc843. Sin
// ninguna fórmula la política no se aplica a nada: un filtro que las
// reemplazó todas (por imágenes, por ejemplo) puede dejarla de declarar, y
// PruneUnusedCapabilities la quita si la dejó declarada.
func mathSourceLost(before, after *ast.AST) bool {
	return ast.UsesMathSource(before) && !ast.UsesMathSource(after) && hasMathElement(after)
}

// hardBreaksLost reporta si after perdió hard-breaks-v1 mientras todavía le
// quedan `<br>` en párrafos o puntos: sin la capability volverían a ser texto
// y se verían escritos en la lámina.
func hardBreaksLost(before, after *ast.AST) bool {
	return ast.UsesHardBreaks(before) && !ast.UsesHardBreaks(after) && ast.HasHardBreakSyntax(after)
}

// hasMathElement reporta si doc tiene alguna fórmula, a cualquier
// profundidad.
func hasMathElement(doc *ast.AST) bool {
	found := false
	_ = ast.Walk(doc, func(n ast.Node) error {
		if _, ok := n.(*ast.MathElement); ok {
			found = true
		}
		return nil
	})
	return found
}

// negotiateASTCapabilities sends no AST bytes. Decoded output and identity
// ownership are checked again after the filter runs. Legacy documents do
// not invoke this handshake.
func negotiateASTCapabilities(path string, timeout time.Duration, doc *ast.AST) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--ziradocs-capabilities")
	configureBoundedFilterProcess(cmd)
	defer cleanupFilterDescendants(cmd)
	cmd.Stdin = bytes.NewReader(nil)
	stdout, stderr := &limitedWriter{limit: 4096, onExceeded: cancel}, &limitedWriter{limit: 4096, onExceeded: cancel}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		if stdout.exceeded || stderr.exceeded {
			return fmt.Errorf("AST capability handshake response exceeds 4096 bytes")
		}
		if ctx.Err() != nil {
			return fmt.Errorf("AST capability handshake timed out")
		}
		return fmt.Errorf("AST capability handshake failed: %w (%s)", err, stderr.buf.String())
	}
	if stdout.exceeded || stderr.exceeded {
		return fmt.Errorf("AST capability handshake response exceeds 4096 bytes")
	}
	var response struct {
		ASTSchemaVersions []string `json:"astSchemaVersions"`
		Features          []string `json:"features"`
	}
	decoder := json.NewDecoder(bytes.NewReader(stdout.buf.Bytes()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&response); err != nil {
		return fmt.Errorf("invalid AST capability response: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("invalid trailing capability response")
	}
	versionSupported := false
	for _, version := range response.ASTSchemaVersions {
		if version == doc.SchemaVersion {
			versionSupported = true
		}
	}
	features := make(map[string]bool, len(response.Features))
	for _, feature := range response.Features {
		features[feature] = true
	}
	if !versionSupported || len(features) != len(response.Features) {
		return fmt.Errorf("filter does not support schemaVersion %s and its capabilities", doc.SchemaVersion)
	}
	for _, feature := range doc.Capabilities {
		if !features[feature] {
			return fmt.Errorf("filter does not support schemaVersion %s and capability %s", doc.SchemaVersion, feature)
		}
	}
	known := map[string]bool{}
	for _, c := range ast.KnownCapabilities() {
		known[c] = true
	}
	for _, feature := range response.Features {
		if !known[feature] {
			return fmt.Errorf("filter reports unknown capability %s", feature)
		}
	}
	if len(doc.Capabilities) == 0 {
		return fmt.Errorf("extended AST missing capabilities")
	}
	return nil
}

type limitedWriter struct {
	buf        bytes.Buffer
	limit      int
	exceeded   bool
	onExceeded func()
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.limit {
		w.exceeded = true
		if w.onExceeded != nil {
			w.onExceeded()
		}
		return 0, fmt.Errorf("capability response exceeds %d bytes", w.limit)
	}
	return w.buf.Write(p)
}

func runExternalFilter(doc *ast.AST, binaryPath string, timeout time.Duration) (*ast.AST, error) {
	// AST crudo: json.Marshal directo sobre *ast.AST, NUNCA RenderASTJSON —
	// ver el docstring del paquete. En este punto del pipeline (post-parse,
	// pre-PopulateInlineHTML) los campos *HTML del doc de entrada ya están
	// vacíos por construcción.
	originalFilePath := doc.FilePath
	input, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("serializing AST for filter: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, binaryPath)
	configureBoundedFilterProcess(cmd)
	defer cleanupFilterDescendants(cmd)
	cmd.Stdin = bytes.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("timed out after %s", timeout)
		}
		return nil, fmt.Errorf("exited with error: %w (stderr: %s)", err, stderr.String())
	}

	// Las capabilities que el filtro dejó declaradas sin su contenido (una
	// gráfica con `unit` que cambió por una imagen, la última fórmula de un
	// documento math-source-v1) se quitan antes del decode estricto, y la
	// versión baja con ellas: el AST que sigue el pipeline declara lo que
	// de verdad trae. Lo que se usa sin declararse sigue siendo un error.
	output, _ := ast.PruneUnusedCapabilities(stdout.Bytes())
	decoded, err := ast.DecodeAST(output)
	if err != nil {
		return nil, fmt.Errorf("decoding filter output: %w", err)
	}

	// Defensa en profundidad: nunca confiar en *HTML que devuelva un
	// subproceso, sin importar qué haya hecho el filtro.
	ast.ClearRenderedHTML(decoded)

	// FilePath no se serializa (json:"-"); preservarlo explícitamente, no es
	// responsabilidad del filtro reconstruirlo.
	decoded.FilePath = originalFilePath

	return decoded, nil
}

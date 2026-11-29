// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build js

package main

import (
	"syscall/js"

	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/linter"
	"go.ziradocs.com/core/v2/xref"
)

// lintOutput mirrors slidelang/internal/mcp/lint.go's lintOutput shape —
// same pipeline (parser + linter.New().Lint), same JSON shape, so tooling
// written against the MCP `lint` tool reads a wasm response identically.
type lintOutput struct {
	Diagnostics []diagnostics.Diagnostic `json:"diagnostics"`
	SlideCount  int                      `json:"slideCount"`
	Valid       bool                     `json:"valid"`
	Error       string                   `json:"error,omitempty"`
}

// slidelangLint(source: string) -> JSON string. This is the same pipeline
// as `slidelang build --lint-only` / the MCP `lint` tool, run in-browser
// with no network round-trip.
func slidelangLint(_ js.Value, args []js.Value) any {
	if len(args) < 1 {
		return errJSON(errMissingArg("source"))
	}
	source := args[0].String()

	astNode, parseDiags, err := parseSlidelang(source)
	if err != nil {
		return mustJSON(lintOutput{Diagnostics: parseDiags, Valid: false, Error: err.Error()})
	}

	// La etapa built-in de xref (numeración y \ref) corre antes del lint,
	// como en `slidelang build --lint-only` y en el `lint` del MCP: sin ella
	// el linter ve las etiquetas sin número y sin \ref resuelto, y una regla
	// como ANCHOR001 nunca sale. Con errores del parser se lintea lo que hay,
	// como antes. Un \ref sin resolver es un error, como en el CLI.
	if astNode != nil && !hasErrorDiagnostic(parseDiags) {
		// xref.Transform directo, no transform.RunBuiltins: el paquete
		// transform arranca filtros externos y no compila para js/wasm.
		transformed, err := xref.Transform(astNode)
		if err != nil {
			return mustJSON(lintOutput{Diagnostics: parseDiags, SlideCount: len(astNode.ContentBlocks), Valid: false, Error: err.Error()})
		}
		astNode = transformed
	}

	allDiags := parseDiags
	slideCount := 0
	if astNode != nil {
		lintDiags := linter.New().Lint(astNode)
		allDiags = append(allDiags, lintDiags...)
		slideCount = len(astNode.ContentBlocks)
	}

	return mustJSON(lintOutput{
		Diagnostics: allDiags,
		SlideCount:  slideCount,
		Valid:       !hasErrorDiagnostic(allDiags),
	})
}

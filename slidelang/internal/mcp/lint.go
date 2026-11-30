// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/linter"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/slidelang/v2/internal/findings"
	"go.ziradocs.com/slidelang/v2/internal/lintrules"
)

type lintInput struct {
	Source   string `json:"source" jsonschema:"the .slidelang source content to validate"`
	FileName string `json:"fileName,omitempty" jsonschema:"optional file name, used only to label diagnostics"`
}

type lintOutput struct {
	Diagnostics []diagnostics.Diagnostic `json:"diagnostics"`
	SlideCount  int                      `json:"slideCount"`
	Valid       bool                     `json:"valid"`
	// Error se puebla solo cuando parseSource falla a nivel de guard
	// (timeout/panic, no un diagnóstico de contenido) — en ese caso
	// Diagnostics viene vacío y no hay otra forma de que el cliente sepa
	// por qué.
	Error string `json:"error,omitempty"`
}

// registerLintTool registra el tool "lint": parsea + corre el linter sobre
// source (sin escribir nada a disco) y devuelve todos los diagnósticos
// (parser + linter) en un solo JSON — el mismo pipeline y las mismas reglas
// que `slidelang build --lint-only`, pero contra contenido en memoria en vez
// de un archivo, y devolviendo diagnósticos estructurados en vez de texto a
// stderr.
func registerLintTool(server *sdkmcp.Server, logger util.Logger) {
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "lint",
		Description: "Parse and lint SlideLang source content, returning structured diagnostics (errors and warnings) without writing any file to disk.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in lintInput) (*sdkmcp.CallToolResult, lintOutput, error) {
		astNode, parseDiags, err := parseSource(logger, in.Source, in.FileName)
		if err != nil {
			out := lintOutput{Diagnostics: parseDiags, Valid: false, Error: err.Error()}
			res, resErr := errorResult(out)
			return res, out, resErr
		}

		// Los avisos del parser de una regla del linter (LINK001 de una
		// imagen de bloque) van con los del linter, sin duplicarse, igual que
		// en `slidelang build` (ver findings.SplitParserFindings).
		parseDiags, parserFindings := findings.SplitParserFindings(parseDiags)
		slideCount := 0
		if astNode != nil {
			slideCount = len(astNode.ContentBlocks)
		}
		var allDiags []diagnostics.Diagnostic
		if astNode == nil || hasErrorDiagnostic(parseDiags) {
			// Con errores del parser el build se corta antes del linter y de
			// la política, así que acá tampoco se aplican: una política no
			// apaga un error del parser. La telemetría del normalizador no
			// sale en ningún camino.
			allDiags = append(findings.ReportableParserDiagnostics(parseDiags), parserFindings...)
		} else {
			// Misma política que `slidelang build` (flag > lint_policy: del
			// frontmatter > default) y por el mismo camino
			// (findings.EvaluatePolicy): se aplica a los avisos del parser y a
			// los del linter.
			policy, err := linter.ResolvePolicyConfig("", astNode.FrontMatter)
			if err != nil {
				out := lintOutput{Diagnostics: append(findings.ReportableParserDiagnostics(parseDiags), parserFindings...), Valid: false, Error: err.Error()}
				res, resErr := errorResult(out)
				return res, out, resErr
			}
			lintDiags := linter.New().WithPolicy(policy).AddRule(lintrules.ViewerIDRule{}).LintUnfiltered(astNode)
			lintDiags = lintrules.DropDiscardedRepeats(astNode, lintDiags)
			lintDiags = findings.MergeParserFindings(astNode, parserFindings, lintDiags)
			evaluated := findings.EvaluatePolicy(policy, parseDiags, lintDiags, astNode.FilePath, time.Now())
			allDiags = append(append([]diagnostics.Diagnostic(nil), evaluated.ParserActive...), evaluated.LintActive...)
		}
		if len(allDiags) == 0 {
			allDiags = nil
		}

		out := lintOutput{
			Diagnostics: allDiags,
			SlideCount:  slideCount,
			Valid:       !hasErrorDiagnostic(allDiags),
		}
		res, resErr := jsonResult(out)
		return res, out, resErr
	})
}

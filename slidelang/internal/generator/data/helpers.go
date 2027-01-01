// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package data

import (
	htmltemplate "html/template"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
)

// convertPointItems convierte items de puntos del AST a template data
func ConvertPointItems(items []ast.PointItem) []PointItemData {
	return ConvertPointItemsWithVariables(items, nil)
}

// paragraphBreakHTML es el HTML de un párrafo o de un punto con saltos duros
// (hard-breaks-v1), o "" si text no tiene ninguno y basta su Content. markdown
// es la función con la que la plantilla pinta ese Content.
func paragraphBreakHTML(text string, variables map[string]interface{}, breaks renderer.HardBreaks, markdown func(string) string) htmltemplate.HTML {
	marked := breaks.Mark(text)
	if marked == text {
		return ""
	}
	return htmltemplate.HTML(breaks.HTML(markdown(ProcessVariables(marked, variables))))
}

// ConvertPointItemsWithVariables convierte items de puntos del AST a template data procesando variables
func ConvertPointItemsWithVariables(items []ast.PointItem, variables map[string]interface{}) []PointItemData {
	return convertPointItems(items, variables, renderer.HardBreaks{})
}

func convertPointItems(items []ast.PointItem, variables map[string]interface{}, breaks renderer.HardBreaks) []PointItemData {
	result := make([]PointItemData, 0, len(items))
	for _, item := range items {
		pointData := PointItemData{
			Content:       ProcessVariables(item.Content, variables), // Markdown se procesa en template
			BreakHTML:     paragraphBreakHTML(item.Content, variables, breaks, renderer.ProcessInlineMarkdownSecure),
			SubPoints:     convertPointItems(item.SubPoints, variables, breaks),
			SubListType:   item.SubListType,
			SubListMarker: item.SubListMarker,
		}
		result = append(result, pointData)
	}
	return result
}

// fillSubListKind sets SubListKind on every item, at any depth, from the
// type of the list that holds it (listType at the top level).
func fillSubListKind(items []PointItemData, listType string) {
	for i := range items {
		kind := items[i].SubListMarker
		if kind == "" {
			kind = listType
		}
		items[i].SubListKind = kind
		fillSubListKind(items[i].SubPoints, kind)
	}
}

func convertedTypedPoints(items []PointItemData) bool {
	for _, item := range items {
		if item.SubListType != "" || convertedTypedPoints(item.SubPoints) {
			return true
		}
	}
	return false
}

// convertCodeBlocks convierte bloques de código del AST a template data
func ConvertCodeBlocks(blocks []ast.CodeBlock) []CodeBlockData {
	return ConvertCodeBlocksWithVariables(blocks, nil)
}

// ConvertCodeBlocksWithVariables convierte bloques de código del AST a template data procesando variables
func ConvertCodeBlocksWithVariables(blocks []ast.CodeBlock, variables map[string]interface{}) []CodeBlockData {
	var result []CodeBlockData
	for _, block := range blocks {
		codeBlockData := CodeBlockData{
			Language: block.Language,
			Label:    ProcessVariables(block.Label, variables),
			Content:  ProcessVariables(block.Content, variables),
		}
		result = append(result, codeBlockData)
	}
	return result
}

// convertMapMarkers convierte marcadores del AST a template data
func ConvertMapMarkers(markers []ast.MapMarker) []MapMarkerData {
	return ConvertMapMarkersWithVariables(markers, nil)
}

// ConvertMapMarkersWithVariables convierte marcadores del AST a template data procesando variables
//
// Color se valida contra una allowlist porque maps.js lo interpola en un
// atributo style (divIcon) sin volver a escapar. Label/Details NO se
// escapan aquí: viajan a través del JSON de metadata (JSON.parse no
// decodifica entidades HTML, a diferencia de un atributo HTML), y maps.js
// los inserta en el popup vía textContent/DOM, no vía concatenación de HTML
// — escaparlos en Go solo produciría entidades visibles al usuario sin
// aportar seguridad adicional (ver docs/SECURITY_AUDIT_2026-07.md, AL-7).
func ConvertMapMarkersWithVariables(markers []ast.MapMarker, variables map[string]interface{}) []MapMarkerData {
	var result []MapMarkerData
	for _, marker := range markers {
		markerData := MapMarkerData{
			Lat:     marker.Lat,
			Lng:     marker.Lng,
			Label:   ProcessVariables(marker.Label, variables),
			Value:   marker.Value,
			Color:   renderer.SanitizeColor(ProcessVariables(marker.Color, variables)),
			Size:    ProcessVariables(marker.Size, variables),
			Details: ProcessVariables(marker.Details, variables),
		}
		result = append(result, markerData)
	}
	return result
}

// ConvertChecklistItems convierte items de checklist del AST a template data
func ConvertChecklistItems(items []ast.ChecklistItem) []ChecklistItemData {
	return ConvertChecklistItemsWithVariables(items, nil)
}

// ConvertChecklistItemsWithVariables convierte items de checklist del AST a template data procesando variables
func ConvertChecklistItemsWithVariables(items []ast.ChecklistItem, variables map[string]interface{}) []ChecklistItemData {
	result := make([]ChecklistItemData, 0, len(items))
	for _, item := range items {
		checklistData := ChecklistItemData{
			Content:  ProcessVariables(item.Content, variables), // Markdown se procesa en template
			Checked:  item.Checked,
			SubItems: ConvertChecklistItemsWithVariables(item.SubItems, variables),
		}
		result = append(result, checklistData)
	}
	return result
}

// ProcessMapOptions procesa variables en las opciones del mapa
func ProcessMapOptions(options map[string]interface{}, variables map[string]interface{}) map[string]interface{} {
	if options == nil {
		return nil
	}

	processedOptions := make(map[string]interface{})
	for key, value := range options {
		switch v := value.(type) {
		case string:
			processedOptions[key] = ProcessVariables(v, variables)
		default:
			processedOptions[key] = value
		}
	}
	return processedOptions
}

// ConvertTableCellsWithVariables convierte ast.TableCell a TableCellData
// (issue #20), procesando Content igual que el camino Headers/Rows
// (ProcessTextWithVariablesAndMarkdown, no solo ProcessVariables) para que
// una celda con merge se comporte igual que una celda plana respecto a
// variables/markdown.
func ConvertTableCellsWithVariables(cells [][]ast.TableCell, variables map[string]interface{}) [][]TableCellData {
	result := make([][]TableCellData, len(cells))
	for i, row := range cells {
		dataRow := make([]TableCellData, len(row))
		for j, cell := range row {
			dataRow[j] = TableCellData{
				Content:  ProcessTextWithVariablesAndMarkdown(cell.Content, variables),
				IsHeader: cell.IsHeader,
				Scope:    cell.Scope,
				ColSpan:  cell.ColSpan,
				RowSpan:  cell.RowSpan,
			}
		}
		result[i] = dataRow
	}
	return result
}

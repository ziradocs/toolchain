// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"strings"

	"go.ziradocs.com/core/v2/ast"
)

// Las tareas de un documento son items de una lista de viñetas, como en GFM:
// PointsParser lee la lista completa, con sus niveles, sus líneas de
// continuación y sus notas, y splitTasks la reparte después entre los dos
// elementos que tiene el AST. Una presentación sigue leyéndolas con
// ChecklistParser.

// documentTask devuelve la línea recortada de una tarea de un documento con el
// espacio que sigue a la viñeta ("-[ ] a" también lo es), o false.
func documentTask(trimmed string) (string, bool) {
	if len(trimmed) < 2 || strings.IndexByte("-*+", trimmed[0]) < 0 {
		return "", false
	}
	item := ast.PointItem{Content: strings.TrimSpace(trimmed[1:])}
	if _, _, ok := item.TaskText(); !ok {
		return "", false
	}
	return trimmed[:1] + " " + item.Content, true
}

// parseDocumentTasks lee la lista que empieza con una tarea. Con las listas con
// tipo (nested-list-types-v1, list-start-v1), una lista que sólo tiene tareas
// se lee igual que sin ellas: no tiene tipos que registrar.
func parseDocumentTasks(ctx *ParseContext, startIndex int) *ParseResult {
	plain := *ctx
	plain.NestedListTypes, plain.ListStart = false, false
	result := (&PointsParser{}).Parse(&plain, startIndex)
	bullets := false
	for _, el := range result.Elements() {
		_, ok := el.(*ast.PointsElement)
		bullets = bullets || ok
	}
	if !bullets || !ctx.NestedListTypes && !ctx.ListStart {
		return result
	}
	if typed := (&PointsParser{}).Parse(ctx, startIndex); typed.ConsumedLines > 0 {
		return typed
	}
	return result
}

// splitTasks parte una lista en los elementos que la dibujan: los items
// seguidos que sólo tienen tareas, a cualquier profundidad, van en un
// ChecklistElement, y los demás en un PointsElement. Una tarea que cuelga de
// una viñeta, o con viñetas debajo, no cabe en un ChecklistElement: se queda
// en su PointsElement, marcada (ast.PointItem.Task). end es el índice de la
// línea que sigue a la lista.
func splitTasks(ctx *ParseContext, list *ast.PointsElement, end int) []ast.Element {
	if list.ListType != "unordered" {
		markTasks(list.Items)
		return []ast.Element{list}
	}
	var out []ast.Element
	for i := 0; i < len(list.Items); {
		tasks := onlyTasks(list.Items[i : i+1])
		j := i + 1
		for j < len(list.Items) && onlyTasks(list.Items[j:j+1]) == tasks {
			j++
		}
		items := list.Items[i:j]
		if !tasks && len(items) == len(list.Items) {
			break
		}
		// El primer elemento empieza donde la lista: en strict es la línea de
		// POINTS, que es donde la busca un node-id.
		start, last := items[0].Position, ctx.Position(end-1)
		if i == 0 {
			start = list.Position
		}
		if j < len(list.Items) {
			last.Line = list.Items[j].Position.Line - 1
		}
		if tasks {
			checklist := ast.NewChecklistElement(start)
			checklist.Items = checklistItems(items)
			checklist.EndPosition = last
			out = append(out, checklist)
		} else {
			markTasks(items)
			points := *list
			points.Position, points.EndPosition = start, last
			points.Items = items[:len(items):len(items)]
			out = append(out, &points)
		}
		i = j
	}
	if out == nil {
		// Una lista sin nada que repartir se queda como la leyó PointsParser.
		markTasks(list.Items)
		return []ast.Element{list}
	}
	return out
}

func onlyTasks(items []ast.PointItem) bool {
	for i := range items {
		it := &items[i]
		if _, _, ok := it.TaskText(); !ok || it.Marker == "ordered" || it.SubListType == "ordered" || !onlyTasks(it.SubPoints) {
			return false
		}
	}
	return true
}

func checklistItems(items []ast.PointItem) []ast.ChecklistItem {
	out := make([]ast.ChecklistItem, 0, len(items))
	for i := range items {
		text, checked, _ := items[i].TaskText()
		task := ast.NewChecklistItem(items[i].Position, text, checked)
		if len(items[i].SubPoints) > 0 {
			task.SubItems = checklistItems(items[i].SubPoints)
		}
		out = append(out, *task)
	}
	return out
}

func markTasks(items []ast.PointItem) {
	for i := range items {
		_, _, items[i].Task = items[i].TaskText()
		markTasks(items[i].SubPoints)
	}
}

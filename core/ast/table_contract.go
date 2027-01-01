// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"encoding/json"
	"fmt"
	"strings"

	"go.ziradocs.com/core/v2/internal/hardbreak"
)

// UsesTableRows finds opt-in tables, including tables in nested elements.
func UsesTableRows(doc *AST) bool {
	used := false
	_ = Walk(doc, func(n Node) error {
		if t, ok := n.(*TableElement); ok && t.HasTableRows() {
			used = true
		}
		return nil
	})
	return used
}

// SetTableContract derives the source capabilities of every opt-in
// extension actually used after parsing (see extensions.go). A document that
// uses none keeps its legacy version. JSON/filter ingress validates
// declarations instead.
func SetTableContract(doc *AST) {
	used := UsedCapabilities(doc)
	if len(used) == 0 {
		return
	}
	doc.SchemaVersion = contractVersion(used)
	doc.Capabilities = used
}

func UsesNestedListTypes(doc *AST) bool {
	used := false
	_ = Walk(doc, func(n Node) error {
		if p, ok := n.(*PointItem); ok && p.SubListType != "" {
			used = true
		}
		return nil
	})
	return used
}

// NestedListFingerprint captures ownership and list types by authored ID.
// Text and sibling order are intentionally absent so filters may edit them.
type NestedListFingerprint struct {
	Start       *int64
	OwnerID     string
	ListType    string
	SubListType string
}

// NestedListFingerprints requires authored IDs so a filter cannot silently
// move a child or change its list type while retaining the same ID.
func NestedListFingerprints(doc *AST) (map[string]NestedListFingerprint, error) {
	fingerprints := map[string]NestedListFingerprint{}
	err := Walk(doc, func(n Node) error {
		points, ok := n.(*PointsElement)
		if !ok || !pointListHasType(points.Items) {
			return nil
		}
		if points.GetNodeID() == "" {
			return fmt.Errorf("nested-list filter requires nodeId on points element")
		}
		fingerprints[points.GetNodeID()] = NestedListFingerprint{ListType: points.ListType}
		var visit func([]PointItem, string) error
		visit = func(items []PointItem, owner string) error {
			for _, item := range items {
				if item.GetNodeID() == "" {
					return fmt.Errorf("nested-list filter requires nodeId on every point item")
				}
				fingerprints[item.GetNodeID()] = NestedListFingerprint{OwnerID: owner, SubListType: item.SubListType}
				if err := visit(item.SubPoints, item.GetNodeID()); err != nil {
					return err
				}
			}
			return nil
		}
		return visit(points.Items, points.GetNodeID())
	})
	return fingerprints, err
}

func pointListHasType(items []PointItem) bool {
	for _, item := range items {
		if item.SubListType != "" || pointListHasType(item.SubPoints) {
			return true
		}
	}
	return false
}

func hasCapabilities(caps []string, expected ...string) bool {
	if len(caps) != len(expected) {
		return false
	}
	seen := make(map[string]bool, len(caps))
	for _, c := range caps {
		if seen[c] {
			return false
		}
		seen[c] = true
	}
	for _, c := range expected {
		if !seen[c] {
			return false
		}
	}
	return true
}

// ValidateTableContract checks every opt-in contract: version/capability,
// nested child-list types, typed headings, table identity, and table
// projections. A filter may edit/reorder authored rows but must rederive
// compatibility views; a mismatch is never silently repaired.
func ValidateTableContract(doc *AST) error {
	lists := UsesNestedListTypes(doc)
	if err := validateUsedContract(doc); err != nil {
		return err
	}
	var failure error
	_ = Walk(doc, func(n Node) error {
		switch e := n.(type) {
		case *PointsElement:
			if err := validateListStart(e.Start, e.ListType, len(e.Items)); err != nil {
				failure = err
				return err
			}
		case *PointItem:
			if e.SubListStart != nil && (e.SubListType != "ordered" || len(e.SubPoints) == 0 || !lists) {
				failure = fmt.Errorf("subListStart requires nonempty ordered subPoints and nested-list-types-v1")
				return failure
			}
			if err := validateListStart(e.SubListStart, e.SubListType, len(e.SubPoints)); err != nil {
				failure = err
				return err
			}
		case *QuizElement:
			if err := validateQuizPollResults(e.Results, e.Responses); err != nil {
				failure = err
				return err
			}
		case *PollElement:
			if err := validateQuizPollResults(e.Results, e.Responses); err != nil {
				failure = err
				return err
			}
		}
		if img, ok := n.(*ImageElement); ok && strings.ContainsAny(img.Title, "\r\n") {
			failure = fmt.Errorf("image title must be a single line")
			return failure
		}
		if m, ok := n.(*MathElement); ok && strings.ContainsAny(m.Image, "\r\n") {
			failure = fmt.Errorf("math image must be a single line")
			return failure
		}
		if t, ok := n.(*TableElement); ok {
			if err := ValidateColumnAlign(t); err != nil {
				failure = err
				return err
			}
		}
		if c, ok := n.(*CodeElement); ok && c.Filename != "" {
			if strings.ContainsAny(c.Filename, " \t\r\n") || strings.HasPrefix(c.Filename, "[") || strings.HasPrefix(c.Filename, "{") {
				failure = fmt.Errorf("code filename %q must be a single token not starting with '[' or '{'", c.Filename)
				return failure
			}
		}
		if h, ok := n.(*HeadingElement); ok {
			if err := ValidateHeading(h); err != nil {
				failure = err
				return err
			}
		}
		if p, ok := n.(*PointsElement); ok && lists && p.ListType != "ordered" && p.ListType != "unordered" {
			failure = fmt.Errorf("invalid PointsElement.listType %q", p.ListType)
			return failure
		}
		if t, ok := n.(*TableElement); ok {
			if err := ValidateTableRows(t); err != nil {
				failure = err
				return err
			}
		}
		if p, ok := n.(*PointItem); ok {
			if (p.SubListType != "" && p.SubListType != "ordered" && p.SubListType != "unordered") || (lists && len(p.SubPoints) > 0 && p.SubListType == "") || (p.SubListType != "" && len(p.SubPoints) == 0) {
				failure = fmt.Errorf("invalid PointItem.subListType: each parent with subPoints requires ordered/unordered and leaf items cannot declare it")
				return failure
			}
		}
		return nil
	})
	if failure != nil {
		return failure
	}
	if issues := ValidateNodeIDs(doc); len(issues) != 0 {
		return fmt.Errorf("%s", issues[0].String())
	}
	return nil
}

// ValidateRawTableContract runs before DecodeAST's permissive Go unmarshal.
// It blocks unknown versions, lost capabilities, malformed rows, and nested
// list fields before unrecognized semantic fields could be discarded.
func ValidateRawTableContract(data []byte) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return err
	}
	var version string
	if err := json.Unmarshal(root["schemaVersion"], &version); err != nil {
		return fmt.Errorf("schemaVersion is missing or invalid: %w", err)
	}
	var caps []string
	rawCaps, capsPresent := root["capabilities"]
	if capsPresent {
		if err := json.Unmarshal(rawCaps, &caps); err != nil {
			return fmt.Errorf("invalid capabilities: %w", err)
		}
	}
	if err := checkDeclaredContract(version, caps, capsPresent); err != nil {
		return err
	}
	declared := map[string]bool{}
	for _, c := range caps {
		declared[c] = true
	}
	var whole map[string]any
	if err := json.Unmarshal(data, &whole); err != nil {
		return err
	}
	tableCount, listCount, headingCount, mediaCount, codeFileCount, resultsCount, startCount, mathCount, chartCount, alignCount, imageTitleCount, mathImageCount, hardBreakCount := 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0
	var inspectElement func(any) error
	inspectElement = func(value any) error {
		switch v := value.(type) {
		case []any:
			for _, child := range v {
				if err := inspectElement(child); err != nil {
					return err
				}
			}
		case map[string]any:
			if raw, has := v["title"]; has && v["type"] == string(NodeTypeImage) {
				if !declared[ImageTitleCapability] {
					return fmt.Errorf("image title requires schemaVersion %s and capability %s", ImageTitleSchemaVersion, ImageTitleCapability)
				}
				title, ok := raw.(string)
				if !ok || title == "" || strings.ContainsAny(title, "\r\n") {
					return fmt.Errorf("image title must be a nonempty single-line string")
				}
				imageTitleCount++
			}
			if raw, has := v["columnAlign"]; has {
				if v["type"] != string(NodeTypeTable) {
					return fmt.Errorf("columnAlign on a non-table element")
				}
				if !declared[TableAlignCapability] {
					return fmt.Errorf("columnAlign requires schemaVersion %s and capability %s", TableAlignSchemaVersion, TableAlignCapability)
				}
				alignCount++
				values, ok := raw.([]any)
				if !ok || len(values) == 0 {
					return fmt.Errorf("columnAlign must be a nonempty array")
				}
				anyDeclared := false
				for _, value := range values {
					switch value {
					case "":
					case "left", "center", "right":
						anyDeclared = true
					default:
						return fmt.Errorf("columnAlign value %v must be \"\", left, center or right", value)
					}
				}
				if !anyDeclared {
					return fmt.Errorf("columnAlign must declare at least one alignment")
				}
			}
			if isText := v["type"] == string(NodeTypeText) && v["isRawHTML"] != true; isText || v["type"] == string(NodeTypePointItem) {
				if content, ok := v["content"].(string); ok && hardbreak.Present(content) {
					hardBreakCount++
				}
			}
			_, hasUnit := v["unit"]
			_, hasShow := v["showDataLabels"]
			if v["type"] == string(NodeTypeChart) && (hasUnit || hasShow) {
				if !declared[ChartContentCapability] {
					return fmt.Errorf("chart content requires chart-content-v1 on chart elements")
				}
				chartCount++
				if hasUnit {
					if _, ok := v["unit"].(string); !ok {
						return fmt.Errorf("unit must be a literal string")
					}
				}
				if hasShow {
					if _, ok := v["showDataLabels"].(bool); !ok {
						return fmt.Errorf("showDataLabels must be a boolean")
					}
				}
			}
			if _, has := v["image"]; has && v["type"] != string(NodeTypeMath) {
				return fmt.Errorf("image on a non-math element")
			}
			if v["type"] == string(NodeTypeMath) {
				mathCount++
				if raw, has := v["image"]; has {
					if !declared[MathImageCapability] {
						return fmt.Errorf("math image requires schemaVersion %s and capability %s", MathImageSchemaVersion, MathImageCapability)
					}
					image, ok := raw.(string)
					if !ok || image == "" || strings.ContainsAny(image, "\r\n") {
						return fmt.Errorf("math image must be a nonempty single-line string")
					}
					mathImageCount++
				}
			}
			for _, key := range []string{"start", "subListStart"} {
				if raw, has := v[key]; has {
					startCount++
					n, ok := raw.(float64)
					if !declared[ListStartCapability] || !ok || n < 1 || n > float64(MaxListStart) || n != float64(int64(n)) {
						return fmt.Errorf("%s requires list-start-v1 and a positive JSON safe integer", key)
					}
					if key == "start" && (v["type"] != string(NodeTypePoints) || v["listType"] != "ordered") {
						return fmt.Errorf("start requires ordered PointsElement")
					}
					if key == "subListStart" {
						children, ok := v["subPoints"].([]any)
						if v["type"] != string(NodeTypePointItem) || v["subListType"] != "ordered" || !ok || len(children) == 0 || !declared[NestedListTypesCapability] {
							return fmt.Errorf("subListStart requires nonempty ordered subPoints and nested-list-types-v1")
						}
					}
				}
			}
			if v["type"] == string(NodeTypeHeading) {
				headingCount++
				if !declared[TypedHeadingsCapability] {
					return fmt.Errorf("heading element requires schemaVersion %s and capability %s", TypedHeadingsSchemaVersion, TypedHeadingsCapability)
				}
				encoded, _ := json.Marshal(v)
				var parsed HeadingElement
				decoder := json.NewDecoder(strings.NewReader(string(encoded)))
				decoder.DisallowUnknownFields()
				if err := decoder.Decode(&parsed); err != nil {
					return fmt.Errorf("invalid heading element: %w", err)
				}
			}
			_, hasResults := v["results"]
			_, hasResponses := v["responses"]
			if hasResults || hasResponses {
				if v["type"] != string(NodeTypeQuiz) && v["type"] != string(NodeTypePoll) {
					return fmt.Errorf("results/responses on a non-quiz/poll element")
				}
				resultsCount++
				if !declared[QuizPollResultsCapability] {
					return fmt.Errorf("quiz/poll results require schemaVersion %s and capability %s", QuizPollResultsSchemaVersion, QuizPollResultsCapability)
				}
			}
			if _, has := v["filename"]; has {
				if v["type"] != string(NodeTypeCode) {
					return fmt.Errorf("filename on a non-code element")
				}
				codeFileCount++
				if !declared[CodeFilenameCapability] {
					return fmt.Errorf("code filename requires schemaVersion %s and capability %s", CodeFilenameSchemaVersion, CodeFilenameCapability)
				}
			}
			if v["type"] == string(NodeTypeMedia) {
				_, hasPoster := v["poster"]
				_, hasCaption := v["caption"]
				if hasPoster || hasCaption {
					mediaCount++
					if !declared[MediaFigureCapability] {
						return fmt.Errorf("media poster/caption requires schemaVersion %s and capability %s", MediaFigureSchemaVersion, MediaFigureCapability)
					}
				}
			}
			if v["type"] == string(NodeTypePoints) && declared[NestedListTypesCapability] && v["listType"] != "ordered" && v["listType"] != "unordered" {
				return fmt.Errorf("invalid PointsElement.listType %v", v["listType"])
			}
			if v["type"] == string(NodeTypeTable) {
				if rows, has := v["tableRows"]; has {
					tableCount++
					if !declared[TableRowsCapability] {
						return fmt.Errorf("tableRows requires schemaVersion %s or newer with capability %s", TableSchemaVersion, TableRowsCapability)
					}
					encoded, _ := json.Marshal(rows)
					var parsed []TableRow
					decoder := json.NewDecoder(strings.NewReader(string(encoded)))
					decoder.DisallowUnknownFields()
					if err := decoder.Decode(&parsed); err != nil {
						return fmt.Errorf("invalid tableRows: %w", err)
					}
				}
			}
			if _, has := v["tableRows"]; has && v["type"] != string(NodeTypeTable) {
				return fmt.Errorf("tableRows on a non-table element")
			}
			if kind, has := v["subListType"]; has {
				if v["type"] != string(NodeTypePointItem) {
					return fmt.Errorf("subListType on a non-point item")
				}
				if kind != "ordered" && kind != "unordered" {
					return fmt.Errorf("invalid subListType %v", kind)
				}
				children, ok := v["subPoints"].([]any)
				if !ok || len(children) == 0 {
					return fmt.Errorf("subListType requires nonempty subPoints")
				}
				listCount++
			}
			if v["type"] == string(NodeTypePointItem) {
				if children, ok := v["subPoints"].([]any); ok && len(children) > 0 && declared[NestedListTypesCapability] {
					if _, has := v["subListType"]; !has {
						return fmt.Errorf("nested list parent requires subListType")
					}
				}
			}
			for _, key := range []string{"contentBlocks", "elements", "columns", "items", "subPoints"} {
				if child, ok := v[key]; ok {
					if err := inspectElement(child); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	if err := inspectElement(whole); err != nil {
		return err
	}
	if (startCount > 0) != declared[ListStartCapability] {
		return fmt.Errorf("list starts presence does not match schemaVersion/capabilities")
	}
	if (imageTitleCount > 0) != declared[ImageTitleCapability] {
		return fmt.Errorf("image title presence does not match schemaVersion/capabilities")
	}
	if (alignCount > 0) != declared[TableAlignCapability] {
		return fmt.Errorf("columnAlign presence does not match schemaVersion/capabilities")
	}
	if (chartCount > 0) != declared[ChartContentCapability] {
		return fmt.Errorf("chart content presence does not match schemaVersion/capabilities")
	}
	if (mathImageCount > 0) != declared[MathImageCapability] {
		return fmt.Errorf("math image presence does not match schemaVersion/capabilities")
	}
	if declared[MathSourceCapability] && mathCount == 0 {
		return fmt.Errorf("math-source-v1 requires a MathElement")
	}
	// Un `<br>` sin la capability es texto, así que solo se revisa este lado.
	if declared[HardBreaksCapability] && hardBreakCount == 0 {
		return fmt.Errorf("hard-breaks-v1 requires a <br> in a text element or a point item")
	}
	if (tableCount > 0) != declared[TableRowsCapability] {
		return fmt.Errorf("tableRows presence does not match schemaVersion/capabilities")
	}
	if (listCount > 0) != declared[NestedListTypesCapability] {
		return fmt.Errorf("subListType presence does not match schemaVersion/capabilities")
	}
	if declared[ContentMarkdownCapability] && (headingCount == 0 || !declared[TypedHeadingsCapability]) {
		return fmt.Errorf("content-markdown-v1 requires typed headings")
	}
	if (headingCount > 0) != declared[TypedHeadingsCapability] {
		return fmt.Errorf("heading presence does not match schemaVersion/capabilities")
	}
	if (resultsCount > 0) != declared[QuizPollResultsCapability] {
		return fmt.Errorf("quiz/poll results presence does not match schemaVersion/capabilities")
	}
	if (codeFileCount > 0) != declared[CodeFilenameCapability] {
		return fmt.Errorf("code filename presence does not match schemaVersion/capabilities")
	}
	if (mediaCount > 0) != declared[MediaFigureCapability] {
		return fmt.Errorf("media poster/caption presence does not match schemaVersion/capabilities")
	}
	return nil
}

// TableIdentityOwners records document-wide row/cell identity owners without
// using coordinates or content. It supports post-filter preservation checks.
func TableIdentityOwners(doc *AST) map[string]string {
	out := map[string]string{}
	_ = Walk(doc, func(n Node) error {
		t, ok := n.(*TableElement)
		if !ok || !t.HasTableRows() {
			return nil
		}
		owner := t.NodeID
		if owner != "" {
			out[owner] = "table"
		}
		for _, row := range t.TableRows {
			if row.NodeID != "" {
				out[row.NodeID] = "row@" + owner
			}
			for _, cell := range row.Cells {
				if cell.NodeID != "" {
					out[cell.NodeID] = "cell@" + owner + "/" + row.NodeID
				}
			}
		}
		return nil
	})
	return out
}

// FilterTableIdentityReady ensures parent ownership can be checked without
// guessing from row order, cell text, or source coordinates.
func FilterTableIdentityReady(doc *AST) error {
	var failure error
	_ = Walk(doc, func(n Node) error {
		t, ok := n.(*TableElement)
		if !ok || !t.HasTableRows() {
			return nil
		}
		if t.NodeID == "" {
			failure = fmt.Errorf("filtering tableRows requires an explicit table nodeId to verify ownership")
			return failure
		}
		for _, row := range t.TableRows {
			if row.NodeID == "" {
				for _, cell := range row.Cells {
					if cell.NodeID != "" {
						failure = fmt.Errorf("filtering identified cell %q requires its row nodeId to verify ownership", cell.NodeID)
						return failure
					}
				}
			}
		}
		return nil
	})
	return failure
}

// TableIdentityTarget is a portable resolution result. The pointers identify
// authored records, never flattened coordinates. Callers must resolve again
// after a transform that replaces or reorders the document tree.
type TableIdentityTarget struct {
	Kind  string // table, row, cell
	Table *TableElement
	Row   *TableRow
	Cell  *TableRowCell
}

func ResolveTableIdentity(doc *AST, id string) (TableIdentityTarget, bool) {
	var target TableIdentityTarget
	if id == "" {
		return target, false
	}
	_ = Walk(doc, func(n Node) error {
		t, ok := n.(*TableElement)
		if !ok {
			return nil
		}
		if t.NodeID == id {
			target = TableIdentityTarget{Kind: "table", Table: t}
			return nil
		}
		for i := range t.TableRows {
			row := &t.TableRows[i]
			if row.NodeID == id {
				target = TableIdentityTarget{Kind: "row", Table: t, Row: row}
				return nil
			}
			for j := range row.Cells {
				cell := &row.Cells[j]
				if cell.NodeID == id {
					target = TableIdentityTarget{Kind: "cell", Table: t, Row: row, Cell: cell}
					return nil
				}
			}
		}
		return nil
	})
	return target, target.Kind != ""
}

// validateQuizPollResults aplica las mismas cotas que el JSON Schema: cada
// porcentaje entre 0 y 100 y responses no negativo. Que haya uno por opción lo
// reporta el linter, no el decoder.
func validateQuizPollResults(results []float64, responses *int) error {
	for i, r := range results {
		if r < 0 || r > 100 {
			return fmt.Errorf("quiz/poll result %d is %v; percentages must be between 0 and 100", i, r)
		}
	}
	if responses != nil && *responses < 0 {
		return fmt.Errorf("quiz/poll responses must be zero or more, got %d", *responses)
	}
	return nil
}

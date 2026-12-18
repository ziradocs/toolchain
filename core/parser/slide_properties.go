// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.ziradocs.com/core/v2/ast"
)

func slideTextProperty(block *ast.ContentBlock, key string) *string {
	switch key {
	case "title":
		return &block.Title
	case "heading":
		return &block.Heading
	case "subtitle":
		return &block.Subtitle
	case "kicker":
		return &block.Kicker
	case "logo":
		return &block.Logo
	default:
		return nil
	}
}

func decodeSlideTextProperty(raw string) (string, bool) {
	var value string
	if !strings.HasPrefix(raw, `"`) || !utf8.ValidString(raw) || json.Unmarshal([]byte(raw), &value) != nil {
		return "", false
	}
	if strings.ContainsAny(value, "\r\n") || !pairedJSONSurrogates(raw) {
		return "", false
	}
	return value, true
}

// json.Unmarshal sustituye un surrogate sin pareja por U+FFFD. Verifica los
// escapes ya validados para rechazar esa sustitución sin rechazar un U+FFFD
// escrito por el autor.
func pairedJSONSurrogates(raw string) bool {
	for i := 1; i < len(raw)-1; i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if raw[i] != 'u' {
			continue
		}
		code, _ := strconv.ParseUint(raw[i+1:i+5], 16, 16)
		i += 4
		if code < 0xd800 || code > 0xdfff {
			continue
		}
		if code >= 0xdc00 || i+7 > len(raw) || raw[i+1:i+3] != `\u` {
			return false
		}
		low, err := strconv.ParseUint(raw[i+3:i+7], 16, 16)
		if err != nil || low < 0xdc00 || low > 0xdfff {
			return false
		}
		i += 6
	}
	return true
}

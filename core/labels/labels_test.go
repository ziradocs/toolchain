// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package labels

import "testing"

func TestResponseCount(t *testing.T) {
	for _, test := range []struct {
		tag  string
		want [3]string
	}{
		{"es-MX", [3]string{"0 respuestas", "1 respuesta", "2 respuestas"}},
		{" EN_us ", [3]string{"0 responses", "1 response", "2 responses"}},
		{"pt-BR", [3]string{"0 resposta", "1 resposta", "2 respostas"}},
		{"pt-PT", [3]string{"0 respostas", "1 resposta", "2 respostas"}},
		{"fr-CA", [3]string{"0 réponse", "1 réponse", "2 réponses"}},
		{"de", [3]string{"0 Antworten", "1 Antwort", "2 Antworten"}},
		{"it", [3]string{"0 risposte", "1 risposta", "2 risposte"}},
		{"ca", [3]string{"0 respostes", "1 resposta", "2 respostes"}},
		{"nl", [3]string{"0 antwoorden", "1 antwoord", "2 antwoorden"}},
		{"ja-JP", [3]string{"0 respuestas", "1 respuesta", "2 respuestas"}},
		{"", [3]string{"0 respuestas", "1 respuesta", "2 respuestas"}},
	} {
		t.Run(test.tag, func(t *testing.T) {
			text := ForLanguage(test.tag)
			for count, want := range test.want {
				if got := text.ResponseCount(&count); got != want {
					t.Errorf("count %d = %q, want %q", count, got, want)
				}
			}
			if got := text.ResponseCount(nil); got != "" {
				t.Errorf("absent count = %q, want empty", got)
			}
		})
	}
}

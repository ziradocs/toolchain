// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"fmt"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/doclang/v2/internal/pipeline"
)

// serverVersion se mantiene independiente de la versión del binario doclang
// (cmd/doclang/main.go) — versiona la superficie de tools MCP, no el CLI.
// Súbela si cambia el input/output shape de un tool existente.
const serverVersion = "0.2.0"

// Options configura el servidor. El valor cero sirve: raíz = directorio de
// trabajo del proceso, Chromium autodetectado, timeout por defecto.
type Options struct {
	// Root es el directorio al que `export` confina lo que lee y escribe
	// (--root de `doclang mcp`). Se resuelve una vez, con
	// filepath.EvalSymlinks, al construir el servidor. Vacío = el
	// directorio de trabajo.
	Root string
	// ChromiumPath fuerza el ejecutable de Chromium/Chrome/Edge
	// (--chromium-path). Vacío = autodetectar.
	ChromiumPath string
	// ExportTimeout acota cada `export`. Cero = DefaultExportTimeout.
	ExportTimeout time.Duration
	// AllowRemoteImages (--allow-remote-images de `doclang mcp`) es lo que
	// habilita la opción allowRemoteImages del export. La opción la pone el
	// cliente, que puede estar manejando un documento no confiable: sin este
	// permiso del operador se ignora con un aviso.
	AllowRemoteImages bool
	// DefaultLang (--default-lang de `doclang mcp`) es el idioma de un
	// documento que no declara lang: en su front matter, para get_ast,
	// preview y export: el mismo --default-lang de `doclang build`. Es del
	// operador, no de cada llamada: quien arranca el servidor (la extensión
	// de VS Code con el idioma de su interfaz, por ejemplo) sabe el idioma
	// del usuario; el modelo que llama a la tool no. Vacío = español, como
	// siempre. NewServerWithOptions lo valida con
	// pipeline.ValidateDefaultLang.
	DefaultLang string
	// SkipFieldUpdateOnOpen is the inverse of the startup flag
	// --update-fields-on-open. The zero value keeps DOCX fields marked for update.
	SkipFieldUpdateOnOpen bool
	// DefaultPageSize (--default-page-size de `doclang mcp`) es el papel de
	// los PDF y DOCX que escribe export para un documento sin un page.size
	// reconocido: el mismo --default-page-size de `doclang build`, "A4" o
	// "Letter". Es del operador, como DefaultLang. Vacío = A4, como
	// siempre. NewServerWithOptions lo valida con
	// pipeline.ValidateDefaultPageSize.
	DefaultPageSize string
}

// NewServer construye el servidor MCP de doclang con todos sus tools
// registrados y las Options por defecto. Si el directorio de trabajo no se
// puede resolver, el servidor arranca sin `export` (los otros tools no
// tocan el disco).
func NewServer(logger util.Logger) *sdkmcp.Server {
	server, err := NewServerWithOptions(logger, Options{})
	if err != nil {
		server = newServer(logger, "")
	}
	return server
}

// NewServerWithOptions es NewServer con Options. logger se inyecta
// explícitamente (patrón G1c) en vez de leer util.GetDefault(): el canal
// stdio de un servidor MCP es el transporte del protocolo — un Noop
// mantiene la salida del proceso limpia por defecto.
func NewServerWithOptions(logger util.Logger, opts Options) (*sdkmcp.Server, error) {
	if logger == nil {
		logger = util.NewNoop()
	}
	if err := pipeline.ValidateDefaultLang(opts.DefaultLang); err != nil {
		return nil, fmt.Errorf("--default-lang: %w", err)
	}
	pageSize, err := pipeline.ValidateDefaultPageSize(opts.DefaultPageSize)
	if err != nil {
		return nil, fmt.Errorf("--default-page-size: %w", err)
	}
	root, err := newExportRoot(opts.Root)
	if err != nil {
		return nil, err
	}
	server := newServer(logger, opts.DefaultLang)
	registerExportTool(server, logger, exportConfig{
		root:                  root,
		chromiumPath:          opts.ChromiumPath,
		timeout:               opts.ExportTimeout,
		allowRemoteImages:     opts.AllowRemoteImages,
		defaultLang:           opts.DefaultLang,
		skipFieldUpdateOnOpen: opts.SkipFieldUpdateOnOpen,
		defaultPageSize:       pageSize,
	})
	return server, nil
}

// newServer arma el servidor con los tools que trabajan en memoria.
// defaultLang es Options.DefaultLang, ya validado.
func newServer(logger util.Logger, defaultLang string) *sdkmcp.Server {
	if logger == nil {
		logger = util.NewNoop()
	}

	server := sdkmcp.NewServer(&sdkmcp.Implementation{
		Name:    "doclang",
		Version: serverVersion,
	}, nil)

	registerLintTool(server, logger)
	registerGetASTTool(server, logger, defaultLang)
	registerListThemesTool(server, logger)
	registerPreviewTool(server, logger, defaultLang)

	return server
}

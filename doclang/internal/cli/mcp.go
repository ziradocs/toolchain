// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/doclang/v2/internal/mcp"
)

// NewMCPCommand expone doclang como servidor MCP (Model Context Protocol,
// issue #187/#189) sobre stdio — a la par del de slidelang (issue #133) —
// para que un agente/cliente MCP pueda parsear, lintear, obtener el AST y
// previsualizar DocLang sin invocar `build` por archivo. Configuración
// típica de un cliente MCP:
//
//	{ "command": "doclang", "args": ["mcp", "--root", "/path/to/docs"] }
func NewMCPCommand() *cobra.Command {
	var (
		root               string
		chromiumPath       string
		allowRemoteImages  bool
		defaultLang        string
		updateFieldsOnOpen bool
		defaultPageSize    string
	)
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Start the DocLang MCP server (stdio)",
		Long: `Start an MCP (Model Context Protocol) server over stdio, exposing
DocLang parsing/linting/rendering as tools for an MCP-compatible agent or
client — lint, get_ast, list_themes, preview (in memory, read-only) and
export (writes DOCX, PDF or HTML for a file on disk).

export reads and writes only inside --root (default: the current
directory): the input, the output, @include files and local images. It
never replaces an existing file unless the call passes overwrite: true,
and never downloads Chromium.

--default-lang sets the language of documents that declare no lang:
(Spanish without it), for every tool.

--default-page-size sets the paper size (A4 or Letter) of the PDF and
DOCX files export writes for documents that declare no page size (A4
without it).

Example client config:
  { "command": "doclang", "args": ["mcp", "--root", "/path/to/docs"] }`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			server, err := mcp.NewServerWithOptions(util.NewNoop(), mcp.Options{
				Root:                  root,
				ChromiumPath:          chromiumPath,
				AllowRemoteImages:     allowRemoteImages,
				DefaultLang:           defaultLang,
				SkipFieldUpdateOnOpen: !updateFieldsOnOpen,
				DefaultPageSize:       defaultPageSize,
			})
			if err != nil {
				return err
			}
			// Un export en vuelo cuando el cliente cierra stdin, o cuando
			// llega SIGINT/SIGTERM, deja su temporal; se borra antes de
			// salir. La señal cancela el contexto del servidor y Run
			// vuelve. Un kill -9 no pasa por acá.
			sigCh := make(chan os.Signal, 1)
			signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
			defer signal.Stop(sigCh)
			ctx, cancel := context.WithCancel(cmd.Context())
			defer cancel()
			var received atomic.Value
			go func() {
				select {
				case sig := <-sigCh:
					received.Store(sig)
					cancel()
				case <-ctx.Done():
				}
			}()

			err = server.Run(ctx, &sdkmcp.StdioTransport{})
			mcp.CleanupPendingExports()
			if sig, ok := received.Load().(os.Signal); ok {
				// Salida por señal con el código convencional 128+n
				// (130 para SIGINT, 143 para SIGTERM), como un proceso
				// que no la atrapa. La limpieza ya corrió arriba.
				os.Exit(signalExitCode(sig))
			}
			return err
		},
	}
	cmd.Flags().StringVar(&root, "root", "", "Directory the export tool is confined to: it reads and writes only inside it (default: the current directory)")
	cmd.Flags().BoolVar(&allowRemoteImages, "allow-remote-images", false, "Honour the export option allowRemoteImages, which lets a PDF export fetch the document's http(s) images on this machine. Off by default: the option is set by the client, so without this flag it is ignored with a warning")
	cmd.Flags().StringVar(&defaultLang, "default-lang", "", "Language of a document that declares no lang: in its front matter, as a BCP 47 tag (en, en-US, pt-br, zh-cn), for get_ast, preview and export: the same as doclang build --default-lang. A lang: in the front matter wins over it. Without it such a document is treated as Spanish (es), as always. Set by whoever starts the server (for example, with the user's interface language), not by each tool call")
	cmd.Flags().BoolVar(&updateFieldsOnOpen, "update-fields-on-open", true, "DOCX export only: mark the table of contents and footer page number fields for update on open. With false, the table of contents has no page numbers until you update it in Word")
	cmd.Flags().StringVar(&defaultPageSize, "default-page-size", "", "PDF and DOCX export only: paper size of a document that declares no page size in its front matter, A4 or Letter (case-insensitive): the same as doclang build --default-page-size. A recognized page: size in the front matter wins over it. Without it such a document is A4, as always. Set by whoever starts the server, not by each tool call")
	cmd.Flags().StringVar(&chromiumPath, "chromium-path", "", "Custom path to the Chromium/Chrome/Edge executable used by export (default: auto-detect)")
	return cmd
}

// signalExitCode es 128 más el número de la señal, o 1 si no es una
// syscall.Signal.
func signalExitCode(sig os.Signal) int {
	if s, ok := sig.(syscall.Signal); ok {
		return 128 + int(s)
	}
	return 1
}

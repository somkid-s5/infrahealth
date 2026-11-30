//go:build wails && windows

// Package host contains the Wails asset staging boundary shared by the real
// and mock Windows hosts. The generated frontend is copied here by
// prepare.ps1 before each variant is compiled.
package host

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"io"
	"net/http"
	"path"
	"strings"
)

// The frontend is deliberately embedded from a build-owned staging directory,
// rather than read from the developer's checkout at runtime.
//
//go:embed all:frontend/dist
var embeddedAssets embed.FS

//go:embed bridge.js
var bindingBridge []byte

func Assets(expectedMode string) (fs.FS, error) {
	if _, err := embeddedAssets.Open("frontend/dist/index.html"); err != nil {
		return nil, fmt.Errorf("embedded frontend is missing frontend/dist/index.html; run build/host/prepare.ps1 first: %w", err)
	}
	modeFile, err := embeddedAssets.Open("frontend/dist/ui-mode.txt")
	if err != nil {
		return nil, fmt.Errorf("embedded frontend has no UI mode stamp; restage it with build/host/prepare.ps1: %w", err)
	}
	modeBytes, readErr := io.ReadAll(modeFile)
	closeErr := modeFile.Close()
	if readErr != nil {
		return nil, fmt.Errorf("read embedded frontend UI mode: %w", readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close embedded frontend UI mode stamp: %w", closeErr)
	}
	if mode := strings.TrimSpace(string(modeBytes)); mode != expectedMode {
		return nil, fmt.Errorf("embedded frontend UI mode is %q, expected %q; restage it before building", mode, expectedMode)
	}
	assets, err := fs.Sub(embeddedAssets, "frontend/dist")
	if err != nil {
		return nil, fmt.Errorf("open embedded frontend: %w", err)
	}
	return assets, nil
}

// InjectBindingBridge maps the existing TypeScript service seam
// (window.infraHealth) to the Wails runtime binding. It runs only for the
// embedded index document; static assets are passed through unchanged.
func InjectBindingBridge(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || !isIndexPath(request.URL.Path) {
			next.ServeHTTP(writer, request)
			return
		}

		captured := newCaptureWriter()
		next.ServeHTTP(captured, request)
		if captured.status != http.StatusOK || !strings.Contains(strings.ToLower(captured.header.Get("Content-Type")), "text/html") {
			captured.copyTo(writer)
			return
		}

		body := injectScript(captured.body.Bytes(), bindingBridge)
		captured.header.Del("Content-Length")
		captured.header.Set("Content-Length", fmt.Sprint(len(body)))
		copyHeaders(writer.Header(), captured.header)
		writer.WriteHeader(captured.status)
		_, _ = writer.Write(body)
	})
}

func isIndexPath(value string) bool {
	clean := path.Clean("/" + value)
	return clean == "/" || clean == "/index.html"
}

func injectScript(document, script []byte) []byte {
	block := make([]byte, 0, len(script)+32)
	block = append(block, []byte("<script>\n")...)
	block = append(block, script...)
	block = append(block, []byte("\n</script>")...)
	lower := bytes.ToLower(document)
	if index := bytes.Index(lower, []byte("</body>")); index >= 0 {
		output := make([]byte, 0, len(document)+len(block))
		output = append(output, document[:index]...)
		output = append(output, block...)
		output = append(output, document[index:]...)
		return output
	}
	return append(append([]byte(nil), document...), block...)
}

func copyHeaders(destination, source http.Header) {
	for key, values := range source {
		destination[key] = append([]string(nil), values...)
	}
}

type captureWriter struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func newCaptureWriter() *captureWriter {
	return &captureWriter{header: make(http.Header)}
}

func (w *captureWriter) Header() http.Header {
	return w.header
}

func (w *captureWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *captureWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(data)
}

func (w *captureWriter) copyTo(destination http.ResponseWriter) {
	copyHeaders(destination.Header(), w.header)
	if w.status != 0 {
		destination.WriteHeader(w.status)
	}
	_, _ = destination.Write(w.body.Bytes())
}

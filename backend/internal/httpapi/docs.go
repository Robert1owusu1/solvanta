package httpapi

import (
	_ "embed"
	"net/http"

	"github.com/gin-gonic/gin"
)

// openAPISpec is the hand-maintained OpenAPI 3.0.3 description of the public
// API, served verbatim at /openapi.json. Embedding it means the binary is the
// single source of truth — there is no file to ship alongside, and the spec
// cannot drift away from the build it was committed with.
//
//go:embed openapi.json
var openAPISpec []byte

// docsPage is a dependency-free API reference landing page. It deliberately
// does not load a CDN script: the API's own CSP forbids external code, and a
// third-party "latest" bundle is a supply-chain risk on a page served from the
// school's origin. The OpenAPI document remains the source of truth and can be
// imported into any local viewer.
const docsPage = `<!DOCTYPE html>
<html>
  <head>
    <title>SOLVANTA API</title>
    <meta charset="utf-8"/>
    <meta name="viewport" content="width=device-width, initial-scale=1"/>
    <style>
      body { font: 16px/1.5 system-ui, sans-serif; max-width: 46rem; margin: 3rem auto; padding: 0 1rem; }
      code { background: #f3f4f6; padding: .1rem .3rem; border-radius: .25rem; }
    </style>
  </head>
  <body>
    <h1>SOLVANTA API</h1>
    <p>The machine-readable OpenAPI 3 specification is at
      <a href="/openapi.json"><code>/openapi.json</code></a>.</p>
    <p>Import that document into Postman, Insomnia or a local OpenAPI viewer.
      This page loads no third-party script.</p>
  </body>
</html>`

// registerDocs wires the public API-reference routes. Both are unauthenticated:
// the spec describes the contract rather than exposing data, and /docs is a
// static viewer over it.
func (s *Server) registerDocs(r *gin.Engine) {
	r.GET("/openapi.json", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/json; charset=utf-8", openAPISpec)
	})
	r.GET("/docs", func(c *gin.Context) {
		// The global header forbids all sources; this page needs only inline
		// styling, never script.
		c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(docsPage))
	})
}

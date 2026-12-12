package gen

import (
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// wantGetHTTPImports is the exact import set the plan must carry for each
// httpapi file the get concern owns, <entity>_get.go (see
// wantHTTPAPIImports). A stub for now.
func wantGetHTTPImports(path, modulePath string) []string {
	return nil
}

// TestHTTPAPIGetDeclarations_Conditions: serveGet<Entity> follows the entity's
// own `get`.
func TestHTTPAPIGetDeclarations_Conditions(t *testing.T) {
	assertHTTPAPIHandlerFamily(t, "get", func(s *ir.Schema) []string {
		return concatStrings(httpapiGetDeclared(s), httpapiGetPending(s))
	})
}

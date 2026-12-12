package gen

import (
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// wantCreateHTTPImports is the exact import set the plan must carry for each
// httpapi file the create concern owns, <entity>_create.go (see
// wantHTTPAPIImports). A stub for now.
func wantCreateHTTPImports(path, modulePath string) []string {
	return nil
}

// TestHTTPAPICreateDeclarations_Conditions: serveCreate<Entity> follows the
// entity's own `create`.
func TestHTTPAPICreateDeclarations_Conditions(t *testing.T) {
	assertHTTPAPIHandlerFamily(t, "create", func(s *ir.Schema) []string {
		return concatStrings(httpapiCreateDeclared(s), httpapiCreatePending(s))
	})
}

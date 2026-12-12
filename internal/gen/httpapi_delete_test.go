package gen

import (
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// wantDeleteHTTPImports is the exact import set the plan must carry for each
// httpapi file the delete concern owns, <entity>_delete.go (see
// wantHTTPAPIImports). A stub for now.
func wantDeleteHTTPImports(path, modulePath string) []string {
	return nil
}

// TestHTTPAPIDeleteDeclarations_Conditions: serveDelete<Entity> follows the
// entity's own `delete`.
func TestHTTPAPIDeleteDeclarations_Conditions(t *testing.T) {
	assertHTTPAPIHandlerFamily(t, "delete", func(s *ir.Schema) []string {
		return concatStrings(httpapiDeleteDeclared(s), httpapiDeletePending(s))
	})
}

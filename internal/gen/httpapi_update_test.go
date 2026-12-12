package gen

import (
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// wantUpdateHTTPImports is the exact import set the plan must carry for each
// httpapi file the update concern owns, <entity>_update.go (see
// wantHTTPAPIImports). A stub for now.
func wantUpdateHTTPImports(path, modulePath string) []string {
	return nil
}

// TestHTTPAPIUpdateDeclarations_Conditions: serveUpdate<Entity> follows the
// entity's own `update`.
func TestHTTPAPIUpdateDeclarations_Conditions(t *testing.T) {
	assertHTTPAPIHandlerFamily(t, "update", func(s *ir.Schema) []string {
		return concatStrings(httpapiUpdateDeclared(s), httpapiUpdatePending(s))
	})
}

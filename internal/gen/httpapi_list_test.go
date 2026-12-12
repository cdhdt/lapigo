package gen

import (
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// wantListHTTPImports is the exact import set the plan must carry for each
// httpapi file the list concern owns, <entity>_list.go (see
// wantHTTPAPIImports). A stub for now.
func wantListHTTPImports(path, modulePath string) []string {
	return nil
}

// TestHTTPAPIListDeclarations_Conditions: serveList<Entity> follows the
// entity's own `list`.
func TestHTTPAPIListDeclarations_Conditions(t *testing.T) {
	assertHTTPAPIHandlerFamily(t, "list", func(s *ir.Schema) []string {
		return concatStrings(httpapiListDeclared(s), httpapiListPending(s))
	})
}

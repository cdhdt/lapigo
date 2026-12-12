package gen

import "testing"

// wantCoreHTTPImports is the exact import set the plan must carry for each
// httpapi file the core concern owns (see wantHTTPAPIImports): router.go,
// errors.go, respond.go and requestid.go. They are stubs for now, and
// errors.go's apiError needs no import: its Error method joins two strings.
func wantCoreHTTPImports(path, modulePath string) []string {
	return nil
}

// TestHTTPAPICoreDeclarations_Full pins, whole, what the core concern emits and
// what is still pending for it on the full fixture (plan A.3): errors.go has
// apiError and its Error method, and the rest of the concern waits for task 1.
func TestHTTPAPICoreDeclarations_Full(t *testing.T) {
	schema := loadFixture(t, "full")
	assertStringSetsEqual(t, "the core concern's declarations",
		httpapiCoreDeclared(schema), []string{"apiError", "apiError.Error"})
	assertStringSetsEqual(t, "the core concern's pending declarations",
		httpapiCorePending(schema), []string{
			"NewRouter", "Hooks",
			"errorEnvelope", "errorBody", "respondError", "toAPIError",
			"writeJSON", "writeNoContent", "setCommonHeaders", "locationOf",
			"WithRequestID", "RequestID", "requestIDKey", "newRequestID", "isRequestID",
			"unroutedWriter", "unroutedWriter.WriteHeader", "unroutedWriter.Write",
		})
}

// TestHTTPAPICoreDeclarations_LocationOf: locationOf is emitted when ONE entity
// has both create and get, not when some entity has create and another has get
// (plan A.3): the Location header names the entity's own get route.
func TestHTTPAPICoreDeclarations_LocationOf(t *testing.T) {
	has := func(src string) bool {
		schema := loadSchemaFromYAML(t, src)
		// Declared or pending: the row moves between the two in task 1.
		for _, n := range concatStrings(httpapiCoreDeclared(schema), httpapiCorePending(schema)) {
			if n == "locationOf" {
				return true
			}
		}
		return false
	}
	entity := func(name, endpoints string) string {
		return "  " + name + ":\n    fields:\n      id: { type: uuid, pk: true }\n    endpoints: [" + endpoints + "]\n"
	}

	if has("entities:\n" + entity("a", "create") + entity("b", "get")) {
		t.Error("locationOf is predicted when create and get are on two different entities")
	}
	if !has("entities:\n" + entity("a", "create, get") + entity("b", "list")) {
		t.Error("locationOf is not predicted when one entity has create and get")
	}
}

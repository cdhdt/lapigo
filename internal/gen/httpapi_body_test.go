package gen

import "testing"

// wantBodyHTTPImports is the exact import set the plan must carry for
// httpapi/body.go (see wantHTTPAPIImports). A stub for now.
func wantBodyHTTPImports(path, modulePath string) []string {
	return nil
}

// TestHTTPAPIBodyDeclarations_Conditions: body.go and its three declarations
// exist when some entity declares create or update, and for no other endpoint
// (a get or a delete reads no body, plan B.13).
func TestHTTPAPIBodyDeclarations_Conditions(t *testing.T) {
	all := []string{"maxBodyBytes", "unknownField", "readJSONObject"}
	cases := []struct {
		name      string
		endpoints []string
		want      []string
	}{
		{"list, get and delete read no body", []string{"list, get, delete"}, nil},
		{"create", []string{"create"}, all},
		{"update", []string{"update"}, all},
		{"update on the second entity", []string{"list", "update"}, all},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			schema := loadSchemaFromYAML(t, httpapiEndpointsSchema(t, c.endpoints...))
			assertStringSetsEqual(t, "the body concern's declarations",
				concatStrings(httpapiBodyDeclared(schema), httpapiBodyPending(schema)), c.want)
		})
	}
}

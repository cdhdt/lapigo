package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The httpapi core concern: the four files every httpapi package carries --
// router.go, errors.go, respond.go and requestid.go (step 8 plan, A.2, task 1).
//
//   - router.go: NewRouter and the Hooks struct (plan A.1).
//   - errors.go: apiError, the envelope's types, respondError and toAPIError,
//     the one place an error becomes a status, a code and a message.
//   - respond.go: the writers every handler ends in, and locationOf.
//   - requestid.go: the middleware of spec §6.9.6, and the interception of the
//     mux's own 404 and 405 (plan B.3).
//
// Task 0 plans the four at their final paths. router.go, respond.go and
// requestid.go are stubs; errors.go carries apiError and its Error method,
// the type every other file is written against (plan A.4).

var httpapiCoreConcern = httpapiConcern{
	Name:      "core",
	PlanFixed: planHTTPAPICoreFixed,
	Declared:  httpapiCoreDeclared,
	Pending:   httpapiCorePending,
}

// planHTTPAPICoreFixed plans the four core files, always.
func planHTTPAPICoreFixed(*ir.Schema, string) ([]OutputFile, error) {
	var files []OutputFile
	for _, name := range []string{"router", "errors", "respond", "requestid"} {
		files = append(files, httpapiStubFile(httpapiFixedFilePath(name), "httpapi/"+name+".go", nil, nil))
	}
	return files, nil
}

// httpapiCoreDeclared is what the core concern's templates emit for s: the
// error type of errors.go, which the other tasks' tests build values of.
func httpapiCoreDeclared(*ir.Schema) []string {
	return []string{"apiError", "apiError.Error"}
}

// httpapiCorePending is what spec §5.6 predicts for the core concern and no
// template emits yet (plan A.3). locationOf is conditional on one entity having
// create and get: the Location header of a create is the entity's own get
// route, and an entity that creates and does not get has no such route.
func httpapiCorePending(s *ir.Schema) []string {
	out := []string{
		// router.go
		"NewRouter", "Hooks",
		// errors.go
		"errorEnvelope", "errorBody", "respondError", "toAPIError",
		// respond.go
		"writeJSON", "writeNoContent", "setCommonHeaders",
		// requestid.go
		"WithRequestID", "RequestID", "requestIDKey", "newRequestID", "isRequestID",
		"unroutedWriter", "unroutedWriter.WriteHeader", "unroutedWriter.Write",
	}
	if anyEntityHTTP(s, func(e *ir.Entity) bool { return e.HasCreate() && e.HasGet() }) {
		out = append(out, "locationOf")
	}
	return out
}

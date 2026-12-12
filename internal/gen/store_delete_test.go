package gen

// wantDeleteImports is the exact import set the plan must carry for each store
// file the delete concern owns (see wantStoreImports). The concern is still a
// stub, so none imports anything; the task that fills its templates in
// replaces this body.
func wantDeleteImports(path, modulePath string) []string { return nil }

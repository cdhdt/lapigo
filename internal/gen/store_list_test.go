package gen

// wantListImports is the exact import set the plan must carry for each store
// file the list concern owns (see wantStoreImports). The concern is still a
// stub, so none imports anything; the task that fills its templates in
// replaces this body.
func wantListImports(path, modulePath string) []string { return nil }

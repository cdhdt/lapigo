package gen

import (
	"testing"

	"github.com/cdhdt/lapigo/internal/parse"
	"github.com/cdhdt/lapigo/internal/source"
)

// TestGenerate_RefusesAForeignKeyToAnEnumKey pins the generator's own refusal
// of what internal/validate rejects (issue #114): a belongsTo whose target has
// an enum primary key. Generate is not called behind the validator by every
// caller, and what it did without this check was render a struct field with a
// name and no type, which the formatter reported as "expected type, found
// newline" in a file the user never wrote.
//
// The refusal is not about the foreign key being a primary key: the first case
// is the issue's, a foreign key that is its own entity's key, and the second is
// the common shape, an ordinary column (issue #140, mutant M3 of the review of
// #137: a check narrowed to `f == e.PK` passed the first case alone).
//
// The schemas are parsed and frozen but not validated.
func TestGenerate_RefusesAForeignKeyToAnEnumKey(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "the foreign key is the primary key",
			src: `entities:
  kind:
    fields:
      k: { type: enum, values: [a, b], pk: true }
    sort: [-k]
    endpoints: [get]
  kref:
    fields:
      k: { type: belongsTo, target: kind, pk: true }
    sort: [-k]
    endpoints: [get]
`,
			want: `gen: entity "kref", field "k": a foreign key to an enum primary key has no Go type (issue #114); internal/validate rejects it, so run the validator before Generate`,
		},
		{
			name: "the foreign key is an ordinary column",
			src: `entities:
  kind:
    fields:
      k: { type: enum, values: [a, b], pk: true }
    sort: [-k]
    endpoints: [get]
  article:
    fields:
      id:       { type: uuid, pk: true }
      category: { type: belongsTo, target: kind }
    endpoints: [get]
`,
			want: `gen: entity "article", field "category": a foreign key to an enum primary key has no Go type (issue #114); internal/validate rejects it, so run the validator before Generate`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := source.File{Name: "lapigo.yaml", Src: []byte(c.src)}
			schema, diags := parse.Parse(f)
			if len(diags) != 0 {
				t.Fatalf("the schema must parse cleanly; got:\n%s", diags.Render(f))
			}
			if err := schema.Freeze(); err != nil {
				t.Fatalf("Freeze: %v", err)
			}

			files, err := Generate(schema, testModulePath)
			if files != nil {
				t.Errorf("Generate returned %d files, want none", len(files))
			}
			if err == nil {
				t.Fatal("Generate returned a nil error, want one")
			}
			if err.Error() != c.want {
				t.Errorf("Generate error = %q, want %q", err.Error(), c.want)
			}
		})
	}
}

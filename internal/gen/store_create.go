package gen

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/cdhdt/lapigo/internal/ir"
)

// The store's create concern: uuid.go and one <entity>_create.go per entity
// that declares `create` (step 7 plan, A.2, task 5).
//
//   - uuid.go (some entity creates): newUUID, the one place the store mints a
//     uuid, in Go, as spec §3.2 has it do.
//   - <entity>_create.go: Create, which writes the row in a transaction the
//     entity's hooks run inside.
//
// What Create does, and in which order, is spec §6.3 to §6.6 and the plan's
// B.1, B.7, B.8 and B.9; templates/store_create.tmpl carries it out and says
// it again where a reader of the generated file needs it.

// The statement is the one the store assembles at run time (plan B.4): which
// columns an INSERT names depends on which members of the input are present,
// and that cannot be one constant. It is built from literal fragments chosen
// here, one per column, and a placeholder per value, so no part of a request
// is ever text.
//
// The primary key leads the column list wherever it sits among the entity's
// fields. It is the one column every INSERT writes (the store mints it), and
// that is what lets each of the other columns carry its separator inside its
// own literal fragment -- ", \"title\"" -- instead of the store deciding at
// run time whether a comma goes first, which would need a non-literal
// argument to sqlBuilder.lit. The rest follow in declaration order, and the
// RETURNING list is declaration order throughout, because that is the order
// the row scanner reads.

var storeCreateConcern = storeConcern{
	Name:       "create",
	PlanFixed:  planStoreCreateFixed,
	PlanEntity: planStoreCreateEntity,
	Declared:   storeCreateDeclared,
	Pending:    nil,
}

// uuidImports is uuid.go's import set: the random source, fmt to wrap a failed
// read, and the type the store returns.
var uuidImports = []string{"crypto/rand", "fmt", pgtypeImport}

// planStoreCreateFixed plans uuid.go when some entity declares `create`: the
// store mints uuid values in Go (spec §3.2), and only a create does.
func planStoreCreateFixed(s *ir.Schema, _ string) ([]OutputFile, error) {
	if !anyEntity(s, (*ir.Entity).HasCreate) {
		return nil, nil
	}
	return []OutputFile{{
		Path:     storeFixedFilePath("uuid"),
		Package:  packageStore,
		Imports:  uuidImports,
		Template: "store/uuid.go",
		Data:     fileData{Package: packageStore, Imports: uuidImports},
	}}, nil
}

// storeCreateColumn is one non-key column of an INSERT: how the template
// writes it into the column list and what value it binds.
type storeCreateColumn struct {
	// GoName is the member of the input struct the value comes from.
	GoName string
	// Fragment is the column list's literal for this column, a raw Go string:
	// the column quoted as the migration quotes it, with its leading ", ".
	Fragment string
	// Version marks the entity's version column: always written, as the
	// literal 1, whatever the input says (it has no member to say it).
	Version bool
	// MintsUUID marks a `default: uuid` column that is not the key (issue
	// #69). The migration gives it no default, so the store always writes it:
	// the member's value when the input has one, a freshly minted uuid when it
	// has none.
	MintsUUID bool
	// ToUTC marks a timestamp or a date, which is bound in UTC (plan B.11).
	ToUTC bool
}

// storeCreateEntityData is what templates/store_create.tmpl's
// entity_create.go renders. Every decision is made here, in Go (spec §5.1).
type storeCreateEntityData struct {
	fileData

	// GoName is the entity's Go name; StoreType and ScanFunc the names of its
	// store type and row scanner.
	GoName    string
	StoreType string
	ScanFunc  string

	// NilInputMessage is the Go string literal of the error Create returns for
	// a nil input; ErrFormat the Go string literal of the format every other
	// error is wrapped with (it ends in %w); PanicMessage the log message of a
	// committed hook that panicked; EntityLiteral the Go string literal of the
	// entity's name, the "entity" attribute of that log record.
	NilInputMessage string
	ErrFormat       string
	PanicMessage    string
	EntityLiteral   string

	// InsertHead opens the statement and names the key column; ValuesHead
	// closes the column list and opens the values; Returning closes the
	// statement. All three are raw Go string literals.
	InsertHead string
	ValuesHead string
	Returning  string

	// Columns are the non-key columns, in declaration order.
	Columns []storeCreateColumn

	// Copies are the members of the model that the copy handed to
	// AfterCreateCommitted must rebuild, in declaration order: each shares
	// memory with the row Create returns unless it is copied.
	Copies []storeCreateCopy
}

// storeCreateCopy is one member of the model whose copy is not made by the
// assignment `committed := a`.
type storeCreateCopy struct {
	// GoName is the member of the model.
	GoName string
	// Pointer marks a nullable member: the model holds a pointer to it.
	Pointer bool
	// JSON marks a json member, a byte slice (json.RawMessage), pointed to or
	// not.
	JSON bool
	// Numeric marks a decimal member, whose *big.Int is shared by a plain copy
	// of the pgtype.Numeric, pointed to or not.
	Numeric bool
}

// planStoreCreateEntity plans <entity>_create.go for an entity that declares
// `create`.
//
// It refuses an entity whose primary key the store cannot mint. The validator
// rejects that schema first (internal/validate/pk.go), and this is the second
// line: the store mints a uuid and nothing else (spec §3.2), so a key of any
// other type, or a belongsTo key, which would be a uuid that references no row,
// has no source, and a store generated for it would fail every create it was
// asked to do.
func planStoreCreateEntity(e *ir.Entity, modulePath string) ([]OutputFile, error) {
	if !e.HasCreate() {
		return nil, nil
	}
	if err := checkMintableKey(e); err != nil {
		return nil, err
	}

	imports := []string{"context", "errors", "fmt", "log/slog", modelImportPath(modulePath)}
	copies := committedCopies(e)
	for _, c := range copies {
		// The copy of a decimal names big.Int, the copy of a json member
		// slices.Clone; an import nothing names is a compile error.
		if c.Numeric {
			imports = append(imports, "math/big")
		}
		if c.JSON {
			imports = append(imports, "slices")
		}
	}
	sort.Strings(imports)
	imports = slices.Compact(imports)

	data := storeCreateEntityData{
		fileData:        fileData{Package: packageStore, Imports: imports, Entity: e},
		GoName:          e.GoName,
		NilInputMessage: goString(e.Name + " create: nil input"),
		// The entity's name is a format-string operand here, so a percent
		// sign in it would be read as a verb. The identifier grammar has none;
		// doubling it keeps that from being the only thing that says so.
		ErrFormat:     goString(strings.ReplaceAll(e.Name, "%", "%%") + " create: %w"),
		PanicMessage:  goString("after create committed hook panicked"),
		EntityLiteral: goString(e.Name),
		Copies:        copies,
	}
	data.StoreType, data.ScanFunc, _ = storeTypeIdents(e.GoName)

	var err error
	if data.InsertHead, err = goRawString("INSERT INTO " + sqlIdent(e.Table) + " (" + sqlIdent(e.PK.Column)); err != nil {
		return nil, fmt.Errorf("entity %q create: %w", e.Name, err)
	}
	if data.ValuesHead, err = goRawString(") VALUES ("); err != nil {
		return nil, fmt.Errorf("entity %q create: %w", e.Name, err)
	}
	if data.Returning, err = goRawString(") RETURNING " + selectColumns(e)); err != nil {
		return nil, fmt.Errorf("entity %q create: %w", e.Name, err)
	}

	for _, f := range e.Fields {
		if f == e.PK {
			continue
		}
		fragment, err := goRawString(", " + sqlIdent(f.Column))
		if err != nil {
			return nil, fmt.Errorf("entity %q create: field %q: %w", e.Name, f.Name.Value, err)
		}
		data.Columns = append(data.Columns, storeCreateColumn{
			GoName:    f.GoName,
			Fragment:  fragment,
			Version:   f.Version,
			MintsUUID: f.Default != nil && f.Default.Kind == ir.DefaultUUID,
			ToUTC:     f.Type == ir.FieldTypeTimestamp || f.Type == ir.FieldTypeDate,
		})
	}

	return []OutputFile{{
		Path:     storeEntityFilePath(e, "create"),
		Package:  packageStore,
		Imports:  imports,
		Template: "store/entity_create.go",
		Data:     data,
	}}, nil
}

// committedCopies lists, in declaration order, the members of e's model that
// share memory with the row Create returns once `committed := a` has copied it.
//
// A nullable member is a pointer, and the copy points at what the original
// does; a json member is a byte slice and a decimal a pgtype.Numeric whose
// *big.Int is a pointer, nullable or not. Every other member is a value (a
// string, a number, a bool, an enum, a time, a uuid array) that the assignment
// already copies.
func committedCopies(e *ir.Entity) []storeCreateCopy {
	var out []storeCreateCopy
	for _, f := range e.Fields {
		c := storeCreateCopy{
			GoName:  f.GoName,
			Pointer: f.Nullable,
			JSON:    f.Type == ir.FieldTypeJSON,
			Numeric: f.Type == ir.FieldTypeDecimal,
		}
		if c.Pointer || c.JSON || c.Numeric {
			out = append(out, c)
		}
	}
	return out
}

// checkMintableKey reports an error unless e's primary key is a plain uuid
// field, the one kind of key the store can mint.
//
// A belongsTo key is told apart from a plain uuid by the relation that shares
// its column: the parser gives a belongsTo the type of its target's key, which
// for a uuid key is uuid itself.
func checkMintableKey(e *ir.Entity) error {
	const need = "create needs a plain uuid primary key to mint, got "
	if e.PK == nil {
		return fmt.Errorf("gen: entity %q: %sno primary key", e.Name, need)
	}
	for _, r := range e.Relations {
		if r.Column == e.PK.Column {
			return fmt.Errorf("gen: entity %q: %sa belongsTo", e.Name, need)
		}
	}
	if e.PK.Type != ir.FieldTypeUUID {
		return fmt.Errorf("gen: entity %q: %s%s", e.Name, need, e.PK.Type)
	}
	return nil
}

// storeCreateDeclared is what the create concern's templates emit for s (spec
// §5.6 as completed by the step 7 plan, B.3): newUUID once, when some entity
// creates, and <E>Store.Create for each entity that does.
func storeCreateDeclared(s *ir.Schema) []string {
	var out []string
	if anyEntity(s, (*ir.Entity).HasCreate) {
		out = append(out, "newUUID")
	}
	for _, e := range s.Entities {
		if e.HasCreate() {
			storeType, _, _ := storeTypeIdents(e.GoName)
			out = append(out, storeType+".Create")
		}
	}
	return out
}

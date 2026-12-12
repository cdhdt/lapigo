package gen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/cdhdt/lapigo/internal/ir"
)

// This file is step 7's cursor codec (spec §7.4, §7.5, §7.6): the store
// package's fixed cursor envelope and, per entity that lists, the typed
// encoder and decoder for that entity's sort keys.
//
// Everything schema-derived is decided here, in Go, and the template
// interpolates it (spec §5.1). That is not ceremony for this file in
// particular: the fingerprint is a hash over a canonical form whose byte
// order is the whole point (spec §7.4 -- "iterating a Go map to build it
// would make a client reject its own cursor nondeterministically"), and a
// canonical form assembled from template text is one that no unit test can
// address.

// cursorShapeDomain is the first line of every canonical form, and it is
// what keeps the digest addressed to this construction: a fingerprint is a
// hash of a text, and a text with no domain separator can collide with any
// other text this project ever hashes. It carries the format version
// because a change to the cursor's shape must invalidate the cursors
// already in flight, which is exactly what a changed fingerprint does.
const cursorShapeDomain = "lapigo-cursor-fingerprint-v1"

// cursorFormatVersion is the value the generated cursor's `v` member
// carries, and the only value the generated decoder accepts (spec §7.4).
const cursorFormatVersion = 1

// cursorFingerprintBytes is how much of the SHA-256 digest the generated
// constant carries: 16 bytes, 32 hex characters.
//
// Truncation is safe here and the reason is spec §7.4's own: the
// fingerprint is a SHAPE check, not an authentication tag. Phase 1 ships no
// HMAC deliberately -- "a forged cursor grants no unauthorised access,
// since authorisation filters are applied server-side from the request and
// never from the cursor" -- so what this value has to resist is an
// accidental collision between two shapes in one schema, not an adversary
// searching for one. 64 bits of digest against a schema holding a handful
// of entities is not the weak link in that chain, and a cursor is a URL
// parameter that lands in access logs and Referer headers, where 32
// characters of hex are cheaper than 64.
const cursorFingerprintBytes = 16

// canonicalCursorShape renders the query shape e pages under, in the
// canonical form spec §7.4 requires the fingerprint to be computed over:
// the entity name, the sort spec and the filter set, "filters sorted by
// name, values in declaration order".
//
//	lapigo-cursor-fingerprint-v1
//	entity=article
//	sort=-created_at,-id
//	filters=author_id:eq,status:eq
//
// Four properties of this text are load-bearing:
//
//   - The entity name is in it. Revision 1's fingerprint omitted it, so two
//     entities sharing a sort and filter shape produced interchangeable
//     cursors and one entity's cursor replayed against another (spec §7.4,
//     §12).
//   - The filters come from ir.Entity.SortedFilters, never from e.Filters.
//     Declaration order is the DDL emitter's (internal/ddl derives one
//     index per declared filter in that order, spec §7.2), so the canonical
//     by-name view is a separate accessor rather than a sort in place --
//     and it is the by-name view that spec §7.4 names.
//   - Nothing here iterates a map. A map's iteration order is randomised
//     per process (spec §5.3), so a fingerprint built from one would differ
//     between two runs of the same generator and, worse, between two
//     instances of the same generated binary.
//   - Every value it interpolates comes from the parser's identifier
//     grammar (^[A-Za-z_][A-Za-z0-9_]*$, internal/parse/names.go), which
//     admits neither the separators used here (newline, "=", ",", ":") nor
//     anything that could forge one. The form is therefore unambiguous
//     without escaping, and stays so for as long as that grammar does.
//
// Two things it deliberately leaves out.
//
// The sort keys' TYPES: a key whose type changed under a regenerated binary
// is already caught, one layer down, by the strict typed decoding spec §7.4
// requires -- an old value that no longer fits the new type is a decode
// error, and one that does fit is a position that is still valid in the
// same sort order. Hashing the types would turn one 400 into another 400
// and buy nothing.
//
// The filter VALUES a page was actually queried with: a cursor is a
// position in a sort order, and that position stays a valid position when
// the caller changes ?status= between pages -- they simply resume mid-way
// through the new result set, which is what a keyset cursor means. Putting
// the values in would also make the fingerprint a per-request computation
// rather than the constant it is, for a case that is not an error.
//
// Columns, not field names, are what it interpolates: Field.Column is the
// vocabulary every name on the wire uses (spec §6.9.2), and the cursor's
// own member keys are columns, so a fingerprint built from columns covers
// the member names the decoder will look for. The ORDER of the filter
// entries is still SortedFilters' -- by field name -- because that is the
// order spec §7.4 names; the two agree on every schema anyway, since a
// field and its column are one-to-one within an entity.
func canonicalCursorShape(e *ir.Entity) string {
	var b strings.Builder
	b.WriteString(cursorShapeDomain)
	b.WriteString("\nentity=")
	b.WriteString(e.Name)

	b.WriteString("\nsort=")
	for i, k := range e.Sort.Keys {
		if i != 0 {
			b.WriteString(",")
		}
		if e.Sort.Desc {
			b.WriteString("-")
		} else {
			b.WriteString("+")
		}
		b.WriteString(k.Field.Column)
	}

	b.WriteString("\nfilters=")
	for i, f := range e.SortedFilters() {
		if i != 0 {
			b.WriteString(",")
		}
		b.WriteString(f.Field.Column)
		b.WriteString(":")
		b.WriteString(f.Op.String())
	}

	b.WriteString("\n")
	return b.String()
}

// cursorFingerprint returns the constant the generated code carries for e:
// the truncated SHA-256 of canonicalCursorShape(e), hex-encoded.
//
// It is a generation-time constant, not a runtime computation, because
// every one of its inputs is fixed at generation time. A cursor minted
// against another entity, or against this entity before its sort or its
// filters changed, carries a different constant and is rejected by the
// generated decoder (spec §7.4).
func cursorFingerprint(e *ir.Entity) string {
	sum := sha256.Sum256([]byte(canonicalCursorShape(e)))
	return hex.EncodeToString(sum[:cursorFingerprintBytes])
}

// cursorNameSuffix ends every name the cursor codec derives from an entity.
const cursorNameSuffix = "Cursor"

// cursorFixedNames are the package-level names store/cursor.go declares
// whatever the schema says. Spec §5.6's store "fixed" row, as code.
//
// None of them can be produced by cursorIdents, and
// TestCursorFixedNames_CannotBeDerived is what keeps that true when one is
// added: a fixed name that is prefix + <a Go name> + "Cursor" is a name some
// entity redeclares. encodeCursor is the case that looks like one and is not,
// because its middle is empty and a Go name is never empty.
var cursorFixedNames = []string{
	"ErrInvalidCursor",
	"cursorEnvelope",
	"cursorFormatVersion",
	"decodeCursorKeys",
	"encodeCursor",
}

// cursorUUIDName is the one package-level name the cursor codec declares only
// when it needs it: the strict wire type of a uuid sort key, emitted when some
// listing entity sorts on one. Its two methods, cursorUUID.MarshalJSON and
// cursorUUID.UnmarshalJSON, are declarations too (spec §5.6) but not
// package-level names, so they cannot collide with one.
//
// Like the names in cursorFixedNames it must not be of the form
// prefix + <a Go name> + "Cursor"; it does not end in "Cursor".
const cursorUUIDName = "cursorUUID"

// cursorTimeName is the strict wire type of a timestamp or date sort key,
// declared only when some listing entity sorts on one. It exists for the same
// reason as cursorUUIDName, and one more: the text of the error
// time.Time.UnmarshalJSON returns is the standard library's, it changed
// between Go 1.26 and 1.27, and an API's error message must not depend on the
// Go version its user built with.
const cursorTimeName = "cursorTime"

// cursorIdentSet is the five package-level identifiers the cursor codec
// declares for one listing entity.
type cursorIdentSet struct {
	// Fingerprint is the constant pinning the query shape.
	Fingerprint string
	// Keys is the wire struct of the cursor's `k` member.
	Keys string
	// Decoded is the type decodeXCursor returns.
	Decoded string
	// Encode is the encoder function.
	Encode string
	// Decode is the decoder function.
	Decode string
}

// cursorFamilyPrefixes returns the prefixes of cursorIdents's five families.
// Every one is a non-empty run of [a-z] -- TestCursorFamilyPrefixes_AreLowerCaseWords
// pins it, because the proof below needs it -- and none is "scan", the prefix
// of the store type's own row helper (spec §5.6).
func cursorFamilyPrefixes() []string {
	return []string{"fingerprint", "keys", "decoded", "encode", "decode"}
}

// cursorIdents builds every identifier the cursor codec declares for an
// entity whose Go name is goName, and is the ONLY place that spells them.
//
// Each is prefix + goName + "Cursor": `decodeArticleCursor`,
// `keysArticleCursor`. One form for every derived name, with the prefix
// naming the family and the suffix the same everywhere, and the form is what
// makes the collisions of review finding 1 (PR #64) impossible -- not
// unlikely, impossible, for any pair of identifiers the schema grammar
// admits. The argument, in four steps:
//
//  1. A Go name is never empty and its first character is never a lower-case
//     letter: it is a join of segments each of which goName capitalises (or
//     opens with a digit). TestGoNameShape_HoldsForEveryIdentifier checks that
//     against the real parser.
//  2. Every family prefix is a run of [a-z] (cursorFamilyPrefixes). So the
//     leading run of lower-case letters in a derived name is exactly its
//     prefix -- the first character after it is the Go name's, which is not
//     one -- and the prefix identifies the family.
//  3. Within a family, the name is the prefix, then the Go name, then a fixed
//     suffix. Strip the prefix and the suffix and the Go name is what is left:
//     two entities cannot collide, and neither can an entity named
//     `encode_article` with one named `article`. The first scheme failed here
//     because its suffix-only forms let one entity's Go name absorb another
//     family's prefix.
//  4. A fixed name (cursorFixedNames) is not of that form: its leading
//     lower-case run is not a family prefix, or its middle is not a Go name
//     (encodeCursor's is empty). TestCursorFixedNames_CannotBeDerived checks
//     that for the list. The store's other schema-derived names -- EStore,
//     EListQuery and scanE (spec §5.6) -- are out of reach too: the first two
//     begin with a character that is not a lower-case letter (an upper-case
//     letter, or a digit when the Go name begins with one), which no name
//     here does, and scanE's prefix "scan" is not ours. What keeps a FIXED
//     name from being one of those three is the same kind of check on the
//     other side, TestStoreFixedNames_CannotBeStoreDerived.
//
// TestCursorNames_AreInjective runs the claim over every join of up to three
// words an entity could be named with, which checks the code against the
// argument; it is the steps above, not that enumeration, that cover the names
// it never thought of.
func cursorIdents(goName string) cursorIdentSet {
	name := func(prefix string) string { return prefix + goName + cursorNameSuffix }
	return cursorIdentSet{
		Fingerprint: name("fingerprint"),
		Keys:        name("keys"),
		Decoded:     name("decoded"),
		Encode:      name("encode"),
		Decode:      name("decode"),
	}
}

// cursorFileData is what templates/store_cursor.tmpl is executed against.
// It is not fileData: the cursor codec is one file for the whole schema --
// its fixed half is schema-independent and its typed half repeats per
// listing entity -- so the file is about a set of entities rather than
// about one, which is the field fileData carries.
type cursorFileData struct {
	Package string
	Imports []string
	// FormatVersion is spec §7.4's format version, rendered into the
	// generated constant. It lives here rather than as a literal in the
	// template so that the version the generator hashes into every
	// fingerprint (cursorShapeDomain) and the version it emits cannot drift
	// apart unnoticed.
	FormatVersion int
	// HasUUIDKey reports whether any listing entity sorts on a uuid, which
	// is what gates the strict uuid wire type (cursorUUIDName). Emitting it
	// for a schema with no uuid sort key would leave an unused unexported
	// type in a tree the user is meant to read.
	HasUUIDKey bool
	// HasTimeKey is the same for a timestamp or date key and cursorTimeName.
	HasTimeKey bool
	// Entities are the schema's listing entities, in schema order (sorted
	// by name, ir.Schema.Freeze), never a map (spec §5.3).
	Entities []cursorEntity
}

// cursorEntity is one listing entity's share of the cursor file: the
// identifiers its codec declares, the fingerprint constant it pins, and its
// sort keys already resolved to Go text.
type cursorEntity struct {
	// Name is the entity as written, for comments only.
	Name string
	// GoName is the entity's Go name ("Article"), used for the model type
	// and for the exported halves of the generated identifiers.
	GoName string
	// Idents are the identifiers this entity's codec declares
	// (cursorIdents).
	Idents cursorIdentSet
	// Fingerprint is the constant's value (cursorFingerprint).
	Fingerprint string
	// ShapeLines is canonicalCursorShape split into lines, so the generated
	// doc comment can show the exact text that was hashed. A reader who
	// needs to know why a cursor was rejected can then compare shapes
	// instead of digests.
	ShapeLines []string
	// Keys are the entity's sort keys, in sort order -- which is also the
	// order the keyset predicate binds them in.
	Keys []cursorKey
	// HasTimeKey reports whether any of Keys is a timestamp or a date. It
	// gates spec §7.5's paragraph in the generated encoder's doc comment:
	// an entity keyed on a uuid alone is not subject to those rules, and a
	// generated file that explains a rule it does not exercise teaches its
	// reader that the comments are boilerplate.
	HasTimeKey bool
}

// cursorKey is one sort key as the template needs it.
//
// Every member of the wire struct is a pointer to WireType, and that is the
// presence check. What the decoder checks per key beyond it is decided here,
// in Go, as the fields below: spec §7.4 requires every value to be
// type-checked before it is bound, and encoding/json alone does not do that
// -- it accepts any JSON string for an enum, any instant for a date and any
// string for a text column, and pgtype accepts any 38-character token for a
// uuid.
type cursorKey struct {
	// GoName is the model struct's field name ("CreatedAt").
	GoName string
	// Column is the member's key on the wire (spec §6.9.2, §7.4).
	Column string
	// Tag is the rendered struct tag naming Column.
	Tag string
	// GoType is the key's Go type as written INSIDE the store package, as
	// the decoded cursor holds it: package-qualified for a model-owned enum
	// type, which is the one sort-key type whose declaration lives in
	// another package.
	GoType string
	// WireType is the type the wire struct's member points at: GoType,
	// except for a uuid and for a time, whose wire types are the strict
	// cursorUUID and cursorTime.
	WireType string
	// Local is the local variable the encoder takes the address of. It is
	// "key" + GoName rather than a lowercased GoName so that a field named
	// "row" cannot shadow the encoder's own parameter.
	Local string
	// EncodeExpr is what that local is assigned from, e.g. "cursorTime(row.CreatedAt.UTC())".
	EncodeExpr string
	// DecodeExpr is the decoded cursor's value, from the non-nil wire member
	// keys.<GoName>. A time.Time is normalised to UTC and cut to the
	// microsecond here, so that the value the decoder's final step encodes
	// again is the one the encoder would have produced from a scanned row
	// (spec §7.5 rules 1 and 2). A cursor that spelled it otherwise -- another
	// offset, a nanosecond -- then differs from what that step encodes and is
	// refused as not in canonical form (spec §7.4, issue #71) instead of
	// being quietly normalised.
	DecodeExpr string
	// EnumCases is the comma-separated list of the enum's declared
	// constants, package-qualified, or empty for any other type. A value
	// outside it matches no row and would answer 200 with an empty page,
	// the outcome spec §6.9.4 refuses for an undeclared filter value.
	EnumCases string
	// CheckDate marks a date key: the decoded value must be a day, so a time
	// of day is refused. The encoder only ever emits midnight UTC.
	CheckDate bool
	// CheckNUL marks a string or text key: Postgres refuses a parameter
	// containing U+0000 with SQLSTATE 22021, which would surface as a 500
	// where spec §7.4 requires a 400.
	CheckNUL bool
}

// planStoreCursorFiles builds the store package's cursor file, or nothing
// at all when no entity in s declares `list`.
//
// Nothing at all, rather than the fixed half on its own the way
// model/optional.go is always emitted: optional.go declares a generic TYPE,
// which costs an unused project nothing, while this file's fixed half is
// four unexported FUNCTIONS. Emitting them into a project that never
// paginates leaves dead code in a tree the user is meant to read -- and
// dead unexported functions are what a user's own linter reports. The
// condition is stated once, here, so there is no second copy to drift.
func planStoreCursorFiles(s *ir.Schema, modulePath string) ([]OutputFile, error) {
	entities := listingEntities(s)
	if len(entities) == 0 {
		return nil, nil
	}

	data := cursorFileData{
		Package:       packageStore,
		FormatVersion: cursorFormatVersion,
	}
	for _, e := range entities {
		ce, err := cursorEntityOf(e)
		if err != nil {
			return nil, err
		}
		data.Entities = append(data.Entities, ce)
		data.HasUUIDKey = data.HasUUIDKey || ce.hasUUIDKey()
		data.HasTimeKey = data.HasTimeKey || ce.HasTimeKey
	}

	imports, err := storeCursorImports(entities, modulePath)
	if err != nil {
		return nil, err
	}
	data.Imports = imports

	return []OutputFile{{
		Path:     genRoot + "/" + packageStore + "/cursor.go",
		Package:  packageStore,
		Imports:  imports,
		Template: "store/cursor.go",
		Data:     data,
	}}, nil
}

// listingEntities returns the entities of s that generate a list endpoint,
// in schema order. They are the only ones that mint a cursor: spec §6.9.4's
// `after` is a list parameter and nothing else takes one.
func listingEntities(s *ir.Schema) []*ir.Entity {
	var out []*ir.Entity
	for _, e := range s.Entities {
		if e.HasList() {
			out = append(out, e)
		}
	}
	return out
}

// cursorEntityOf resolves e into the template's view of it.
func cursorEntityOf(e *ir.Entity) (cursorEntity, error) {
	out := cursorEntity{
		Name:        e.Name,
		GoName:      e.GoName,
		Idents:      cursorIdents(e.GoName),
		Fingerprint: cursorFingerprint(e),
		ShapeLines:  strings.Split(strings.TrimSuffix(canonicalCursorShape(e), "\n"), "\n"),
	}

	for _, k := range e.Sort.Keys {
		f := k.Field
		tag, err := jsonTag(f.Column)
		if err != nil {
			return cursorEntity{}, fmt.Errorf("gen: entity %q, sort key %q: %w", e.Name, f.Name.Value, err)
		}

		key := cursorKey{
			GoName:     f.GoName,
			Column:     f.Column,
			Tag:        tag,
			GoType:     cursorKeyGoType(f),
			Local:      "key" + f.GoName,
			EncodeExpr: "row." + f.GoName,
			DecodeExpr: "*keys." + f.GoName,
		}
		key.WireType = key.GoType
		switch f.Type {
		case ir.FieldTypeTimestamp, ir.FieldTypeDate:
			// Spec §7.5 rule 2: normalise to UTC before serialising, so
			// that two instances whose hosts sit in different time zones
			// mint the same bytes for the same instant.
			key.WireType = cursorTimeName
			key.EncodeExpr = cursorTimeName + "(row." + f.GoName + ".UTC())"
			key.DecodeExpr = "time.Time(*keys." + f.GoName + ").UTC().Truncate(time.Microsecond)"
			out.HasTimeKey = true
			key.CheckDate = f.Type == ir.FieldTypeDate
		case ir.FieldTypeUUID:
			key.WireType = cursorUUIDName
			key.EncodeExpr = cursorUUIDName + "(row." + f.GoName + ")"
			key.DecodeExpr = "pgtype.UUID(*keys." + f.GoName + ")"
		case ir.FieldTypeString, ir.FieldTypeText:
			key.CheckNUL = true
		case ir.FieldTypeEnum:
			cases := make([]string, len(f.EnumValues))
			for i, v := range f.EnumValues {
				cases[i] = packageModel + "." + f.EnumGoType + v.GoName
			}
			key.EnumCases = strings.Join(cases, ", ")
		}
		out.Keys = append(out.Keys, key)
	}
	return out, nil
}

// hasUUIDKey reports whether any of e's sort keys is a uuid.
func (e cursorEntity) hasUUIDKey() bool {
	for _, k := range e.Keys {
		if k.WireType == cursorUUIDName {
			return true
		}
	}
	return false
}

// cursorKeyGoType returns f's Go type as the store package must spell it.
//
// It is ValueGoType, not GoType, and the difference cannot arise: a sort
// key is never nullable (spec §3.3 rule 3, enforced by internal/validate),
// so the pointer form GoType would add for a nullable field is unreachable
// here. ValueGoType is still what this asks for, because a pointer in a
// cursor's key struct already means something else -- "the member was sent"
// -- and layering nullability onto that would give absent two spellings.
//
// The one type that needs qualifying is an enum: its generated type is
// declared in the model package, and this file is in store.
func cursorKeyGoType(f *ir.Field) string {
	if f.Type == ir.FieldTypeEnum {
		return packageModel + "." + f.EnumGoType
	}
	return f.ValueGoType()
}

// storeCursorImports returns the sorted, deduplicated import set of the
// cursor file.
//
// The seven standard-library packages are unconditional: they are what the
// fixed half of the file uses, and the fixed half is emitted whenever the
// file is. model is unconditional too, because the file is only planned
// when at least one entity lists, and every encoder takes that entity's
// model struct. Everything else follows the sort keys' own types, through
// importsForFieldType -- the same function the model and hooks files use,
// so a new field type gets its import decided in exactly one place.
func storeCursorImports(entities []*ir.Entity, modulePath string) ([]string, error) {
	seen := map[string]bool{
		"bytes":                     true,
		"encoding/base64":           true,
		"encoding/json":             true,
		"errors":                    true,
		"fmt":                       true,
		"io":                        true,
		"strings":                   true,
		modelImportPath(modulePath): true,
	}

	for _, e := range entities {
		for _, k := range e.Sort.Keys {
			paths, err := importsForFieldType(k.Field.Type)
			if err != nil {
				return nil, fmt.Errorf("gen: entity %q cursor: sort key %q: %w", e.Name, k.Field.Name.Value, err)
			}
			for _, p := range paths {
				seen[p] = true
			}
		}
	}

	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	// Sorted before it leaves the function: derived from a map, whose
	// iteration order Go randomises per process (spec §5.3).
	sort.Strings(out)
	return out, nil
}

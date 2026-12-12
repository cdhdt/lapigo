package sqlsafety

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
)

// builderLitName is the method the generated sqlBuilder exposes for appending
// a fragment of statement text verbatim (spec §7.3, plan step 7 B.4). Unlike
// bind, which writes a `$n` placeholder and keeps the value out of the text,
// lit writes its argument into the SQL, so the only safe argument is text the
// generator itself wrote into the source: a string literal.
const builderLitName = "lit"

// isBuilderLit reports whether call is a method call named lit, whatever its
// receiver: `b.lit(...)`, `s.builder().lit(...)`. A bare function `lit(x)` is
// not one -- the generated builder has no such function.
func isBuilderLit(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == builderLitName
}

// isLiteralText reports whether e is a string literal, or a "+" chain of
// string literals only, with any amount of parenthesisation. Such an
// expression is the text the generator wrote, spelled in the source.
// An identifier -- even one naming a constant -- is not accepted: this check
// reads one file's syntax and cannot tell a constant from a variable, and the
// generator never needs the distinction.
func isLiteralText(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.BasicLit:
		return e.Kind == token.STRING
	case *ast.ParenExpr:
		return isLiteralText(e.X)
	case *ast.BinaryExpr:
		return e.Op == token.ADD && isLiteralText(e.X) && isLiteralText(e.Y)
	}
	return false
}

// checkBuilderLit flags a lit call with any argument that is not literal text.
func (v *visitor) checkBuilderLit(call *ast.CallExpr) {
	if !isBuilderLit(call) {
		return
	}
	for _, arg := range call.Args {
		if !isLiteralText(arg) {
			v.record(call.Pos(), "builder-lit-non-literal", types.ExprString(call))
			return
		}
	}
}

// CountBuilderLits parses src as one Go file and returns how many method
// calls named lit it contains, literal argument or not. It exists so a test
// of CheckSource over generated output can prove the rule had something to
// look at: a clean result over zero calls is the same silence as a clean
// result over a thousand, and only the count tells them apart.
func CountBuilderLits(filename string, src []byte) (int, error) {
	file, err := parser.ParseFile(token.NewFileSet(), filename, src, 0)
	if err != nil {
		return 0, fmt.Errorf("sqlsafety: parse %s: %w", filename, err)
	}
	n := 0
	ast.Inspect(file, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok && isBuilderLit(call) {
			n++
		}
		return true
	})
	return n, nil
}

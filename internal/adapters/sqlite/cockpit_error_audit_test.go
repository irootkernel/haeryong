package sqlite

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// The restart writer is inline in a SQLite transaction. Inspect its literal
// response here so the cockpit unit check does not open a database.
var _ = It("audits the inline SQLite capture-recovery receipt", Label("unit"), func() {
	file, err := parser.ParseFile(token.NewFileSet(), "source_capture_recovery.go", nil, 0)
	Expect(err).NotTo(HaveOccurred())

	var writer *ast.FuncDecl
	for _, declaration := range file.Decls {
		if fn, ok := declaration.(*ast.FuncDecl); ok && fn.Name.Name == "recoverSourceCaptures" {
			writer = fn
			break
		}
	}
	Expect(writer).NotTo(BeNil())
	var savedStatus, savedCode, savedRetryable string
	ast.Inspect(writer, func(node ast.Node) bool {
		switch expr := node.(type) {
		case *ast.CompositeLit:
			for _, field := range expr.Elts {
				pair, ok := field.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, keyOK := pair.Key.(*ast.BasicLit)
				value, valueOK := pair.Value.(*ast.BasicLit)
				flag, flagOK := pair.Value.(*ast.Ident)
				switch {
				case keyOK && valueOK && key.Value == `"code"`:
					savedCode, err = strconv.Unquote(value.Value)
					Expect(err).NotTo(HaveOccurred())
				case keyOK && flagOK && key.Value == `"retryable"`:
					savedRetryable = flag.Name
				}
			}
		case *ast.CallExpr:
			call, ok := expr.Fun.(*ast.SelectorExpr)
			if !ok || call.Sel.Name != "CompleteOperation" || len(expr.Args) != 2 {
				break
			}
			response, ok := expr.Args[1].(*ast.CompositeLit)
			Expect(ok).To(BeTrue())
			for _, field := range response.Elts {
				pair := field.(*ast.KeyValueExpr)
				switch pair.Key.(*ast.Ident).Name {
				case "Status":
					savedStatus = pair.Value.(*ast.BasicLit).Value
				case "Body":
					Expect(pair.Value.(*ast.Ident).Name).To(Equal("body"))
				}
			}
		}
		return true
	})
	Expect(savedStatus).To(Equal("503"))
	Expect(savedCode).To(Equal("SERVICE_RECOVERING"))
	Expect(savedRetryable).To(Equal("false"))

	raw, err := os.ReadFile("../../../tests/contracts/operation-manifest.json")
	Expect(err).NotTo(HaveOccurred())
	var manifest struct {
		Errors []struct {
			Code       string
			HTTPStatus int    `json:"http_status"`
			Action     string `json:"action_class"`
			Retryable  *bool
		}
	}
	Expect(json.Unmarshal(raw, &manifest)).To(Succeed())
	for _, row := range manifest.Errors {
		if row.Code == savedCode {
			Expect(row.HTTPStatus).To(Equal(503))
			Expect(row.Retryable).To(HaveValue(BeFalse()))
			Expect(row.Action).NotTo(Equal("retry"))
			return
		}
	}
	Fail("missing cockpit error " + savedCode)
})

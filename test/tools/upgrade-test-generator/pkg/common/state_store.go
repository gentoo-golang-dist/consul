package common

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/go-memdb"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
	"github.com/dave/dst/dstutil"
)

const TableAllFuncNodes = "function_table"

var (
	// skippedDirectories lists the directories that won't be loaded into the state store
	skippedDirectories = []string{"test", "proto", "docs", "agent/grpc-external"}
)

// LoadAllCodeStateStore loads all functions in consulDir into a in-mem db
func LoadAllCodeStateStore(consulDir string) (*memdb.MemDB, error) {
	db, err := newStateStore()
	if err != nil {
		return nil, err
	}

	skipList := make([]string, len(skippedDirectories))
	for i, dir := range skippedDirectories {
		skipList[i] = filepath.Join(consulDir, dir) + "/"
	}

	if err := walkDirWriteToDB(consulDir, skipList, func(filename string) error {
		src, err := os.ReadFile(filename)
		if err != nil {
			return fmt.Errorf("error read file %s: %v", filename, err)
		}
		file, err := decorator.Parse(src)
		if err != nil {
			return fmt.Errorf("error parse file %s: %v", filename, err)
		}

		// Create a write transaction
		txn := db.Txn(true)

		var currFuncDecl *FuncDefinition
		dstutil.Apply(file,
			func(c *dstutil.Cursor) bool {
				n := c.Node()
				switch x := n.(type) {
				case *dst.CallExpr:
					if currFuncDecl == nil {
						return true
					}
					callName := GetCallName(x)
					if callName != "" {
						currFuncDecl.CallExprs = append(currFuncDecl.CallExprs, callName)
					}

				case *dst.FuncDecl:
					// This is a function declaration, so we create a new candidate test cases
					currFuncDecl = &FuncDefinition{
						Name:         x.Name.Name,
						FileName:     filename,
						PackageName:  file.Name.Name,
						NameFileName: x.Name.Name + "_" + filename,
						RootAstNode:  x,
						CallExprs:    []string{"place holder"},
					}

					// The following part is to determine if the FuncDecl is a test function
					if IsTestFunction(x) {
						currFuncDecl.IsTestFunction = true
					}
				}

				return true
			},
			func(c *dstutil.Cursor) bool {
				n := c.Node()
				switch x := n.(type) {
				case *dst.FuncDecl:
					// At the end of functional declaration

					if x.Name.Name == currFuncDecl.RootAstNode.Name.Name {
						// insert the function declaration to db
						if err := txn.Insert(TableAllFuncNodes, currFuncDecl); err != nil {
							panic(err)
						}
					}
					// reset currFunction
					currFuncDecl = nil
				}

				return true
			},
		)

		// Commit the transaction
		txn.Commit()
		return nil
	}); err != nil {
		return nil, err
	}

	return db, nil
}

// getCallName walks the selectors for callExpr to create a string for the call that includes all selectors
func GetCallName(callExpr *dst.CallExpr) string {
	return strings.Join(walkExprSelector(callExpr.Fun), ".")
}

func walkExprSelector(curr dst.Expr) []string {
	switch x := curr.(type) {
	case *dst.Ident:
		return []string{x.Name}
	case *dst.CompositeLit:
		return walkExprSelector(x.Type)
	case *dst.SelectorExpr:
		return append(walkExprSelector(x.X), x.Sel.Name)
	case *dst.CallExpr:
		return []string{GetCallName(x)}
	}
	return []string{}
}

// IsTestFunction returns true if the node is a Go test function
// based on the following heuristics:
// 1. The function prefix is "Test_"
// 2. parameter list must be "(t *testing.T)"
func IsTestFunction(node *dst.FuncDecl) bool {
	if !strings.HasPrefix(node.Name.Name, "Test") {
		return false
	}

	funcParams := node.Type.Params
	if funcParams == nil {
		return false
	}

	if len(funcParams.List) != 1 {
		return false
	}

	field := funcParams.List[0]

	if len(field.Names) != 1 {
		return false
	}

	name := field.Names[0]

	if name.Name != "t" {
		return false
	}

	expr, ok := field.Type.(*dst.StarExpr)
	if ok {
		selector, ok := expr.X.(*dst.SelectorExpr)
		if ok {
			id, ok := selector.X.(*dst.Ident)
			if ok {
				if id.Name == "testing" && selector.Sel.Name == "T" {
					return true
				}
			}
		}
	}

	return false
}

func skipFile(skippedDirectories []string, filename string) bool {
	for _, skipDir := range skippedDirectories {
		if strings.HasPrefix(filename, skipDir) {
			return true
		}
	}

	return false
}

func walkDirWriteToDB(dir string, skipList []string, writeToDb func(string) error) error {
	count := 0
	err := filepath.Walk(dir,
		func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}

			// skip if path is a directory
			if info.IsDir() {
				return nil
			}

			if skipFile(skipList, path) {
				return nil
			}

			// skip all non-go code
			if !strings.Contains(filepath.Ext(info.Name()), ".go") || len(filepath.Ext(info.Name())) != 3 {
				return nil
			}

			count++
			err = writeToDb(path)
			return err
		})
	if err != nil {
		fmt.Println(err)
		return err
	}

	return nil
}

// newStateStore builds a in-mem db
func newStateStore() (*memdb.MemDB, error) {
	schema := &memdb.DBSchema{
		Tables: map[string]*memdb.TableSchema{
			TableAllFuncNodes: {
				Name: TableAllFuncNodes,
				Indexes: map[string]*memdb.IndexSchema{
					"id": {
						Name:    "id",
						Unique:  true,
						Indexer: &memdb.StringFieldIndex{Field: "NameFileName"},
					},
					"call_exprs": {
						Name:   "call_exprs",
						Unique: false,
						Indexer: &memdb.StringSliceFieldIndex{
							Field:     "CallExprs",
							Lowercase: true,
						},
					},
					"is_test_function": {
						Name:   "is_test_function",
						Unique: false,
						Indexer: &memdb.BoolFieldIndex{
							Field: "IsTestFunction",
						},
					},
					"to_convert": {
						Name:   "to_convert",
						Unique: false,
						Indexer: &memdb.BoolFieldIndex{
							Field: "ToConvert",
						},
					},
				},
			},
		},
	}
	err := schema.Validate()
	if err != nil {
		return nil, fmt.Errorf("error validating schema: %v", err)
	}

	db, err := memdb.NewMemDB(schema)
	if err != nil {
		return nil, fmt.Errorf("error creating memdb: %v", err)
	}
	return db, nil
}

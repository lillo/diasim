// Package doccheck checks that the public packages are documented for go
// doc: every package has a package comment, and every exported constant,
// variable, type, function, method and struct field has a doc comment.
package doccheck

import (
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// root is the directory of the public packages, relative to this one.
const root = "../../pkg"

// packages returns the directories under root that hold a Go package
// (test-only directories excluded).
func packages(t *testing.T) []string {
	var dirs []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() || d.Name() == "testdata" {
			return err
		}
		files, _ := filepath.Glob(filepath.Join(path, "*.go"))
		for _, f := range files {
			if !strings.HasSuffix(f, "_test.go") {
				dirs = append(dirs, path)
				break
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(dirs)
	return dirs
}

// undocumented lists what go doc would show without documentation.
func undocumented(t *testing.T, dir string) []string {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var missing []string
	for _, p := range pkgs {
		d := doc.New(p, dir, 0)
		if strings.TrimSpace(d.Doc) == "" {
			missing = append(missing, "package "+d.Name)
		}
		values := func(vs []*doc.Value, kind string) {
			for _, v := range vs {
				if v.Doc != "" {
					continue
				}
				// a group without a group comment: each spec needs its own
				for _, s := range v.Decl.Specs {
					vs := s.(*ast.ValueSpec)
					if vs.Doc == nil && vs.Comment == nil {
						for _, n := range vs.Names {
							if n.IsExported() {
								missing = append(missing, kind+" "+n.Name)
							}
						}
					}
				}
			}
		}
		funcs := func(fs []*doc.Func, prefix string) {
			for _, f := range fs {
				if f.Doc == "" {
					missing = append(missing, "func "+prefix+f.Name)
				}
			}
		}
		values(d.Consts, "const")
		values(d.Vars, "var")
		funcs(d.Funcs, "")
		for _, ty := range d.Types {
			if ty.Doc == "" {
				missing = append(missing, "type "+ty.Name)
			}
			values(ty.Consts, "const")
			values(ty.Vars, "var")
			funcs(ty.Funcs, "")
			funcs(ty.Methods, ty.Name+".")
			for _, s := range ty.Decl.Specs {
				st, ok := s.(*ast.TypeSpec).Type.(*ast.StructType)
				if !ok {
					continue
				}
				for _, f := range st.Fields.List {
					if f.Doc != nil || f.Comment != nil {
						continue
					}
					for _, n := range f.Names {
						if n.IsExported() {
							missing = append(missing, "field "+ty.Name+"."+n.Name)
						}
					}
				}
			}
		}
	}
	return missing
}

// TestPublicPackagesDocumented fails on anything go doc would show
// undocumented in the public packages.
func TestPublicPackagesDocumented(t *testing.T) {
	for _, dir := range packages(t) {
		if m := undocumented(t, dir); len(m) > 0 {
			t.Errorf("%s: %d undocumented:\n  %s", dir, len(m), strings.Join(m, "\n  "))
		}
	}
}

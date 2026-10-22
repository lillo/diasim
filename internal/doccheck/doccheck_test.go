// Package doccheck checks that the public packages are documented for go
// doc: every package has a package comment, and every exported constant,
// variable, type, function, method, struct field and interface method has a
// doc comment; and that every command has a package comment, which go doc
// shows as its usage.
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
				// The fields of a struct and the methods of an interface.
				var list *ast.FieldList
				kind := "field "
				switch tt := s.(*ast.TypeSpec).Type.(type) {
				case *ast.StructType:
					list = tt.Fields
				case *ast.InterfaceType:
					list, kind = tt.Methods, "method "
				default:
					continue
				}
				for _, f := range list.List {
					if f.Doc != nil || f.Comment != nil {
						continue
					}
					for _, n := range f.Names {
						if n.IsExported() {
							missing = append(missing, kind+ty.Name+"."+n.Name)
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

// TestCommandsDocumented fails on a command without a package comment.
func TestCommandsDocumented(t *testing.T) {
	dirs, _ := filepath.Glob("../../cmd/*")
	for _, dir := range dirs {
		fset := token.NewFileSet()
		pkgs, err := parser.ParseDir(fset, dir, func(fi os.FileInfo) bool {
			return !strings.HasSuffix(fi.Name(), "_test.go")
		}, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range pkgs {
			if strings.TrimSpace(doc.New(p, dir, 0).Doc) == "" {
				t.Errorf("%s: no package comment", dir)
			}
		}
	}
}

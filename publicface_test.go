package humagen

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A program in another module builds on this package, and Go refuses it any
// package under internal/. So nothing a caller must write to use an exported
// function may be a type declared there: not a parameter, not a result, and
// not a method or field of a type this package gives a public name to
// (docs/rfcs/0015-distributions.md).
func TestPublicFaceNamesNoInternalType(t *testing.T) {
	pkg := publicFace(t)
	for _, name := range pkg.Scope().Names() {
		obj := pkg.Scope().Lookup(name)
		if !obj.Exported() {
			continue
		}
		for _, bad := range mustWrite(pkg, obj) {
			t.Errorf("%s: %s, which a program in another module cannot name", name, bad)
		}
	}
}

// The check has to find what it is for. withPlatform takes the platform's
// configuration, an internal type, which is why it is not exported.
func TestPublicFaceCheckFindsAnInternalType(t *testing.T) {
	pkg := publicFace(t)
	obj := pkg.Scope().Lookup("withPlatform")
	if obj == nil {
		t.Fatal("withPlatform is gone; check another function that takes an internal type")
	}
	bad := mustWrite(pkg, obj)
	if len(bad) != 1 || !strings.Contains(bad[0], "internal/platform.Config") {
		t.Fatalf("the check on withPlatform found %q, want the platform's Config", bad)
	}
}

// The check follows this module's own public types, not only their names: an
// interface a program implements is made of its methods. It did not, once,
// because the package was checked under the path "." and no type of the
// module looked like the module's.
func TestPublicFaceCheckFollowsTheModulesTypes(t *testing.T) {
	pkg := publicFace(t)
	if pkg.Path() != "github.com/urmzd/humagen" {
		t.Fatalf("the package was checked as %q", pkg.Path())
	}
	option := pkg.Scope().Lookup("WithBlobStore").Type().(*types.Signature)
	store, ok := option.Params().At(0).Type().Underlying().(*types.Interface)
	if !ok || store.NumMethods() == 0 {
		t.Fatal("WithBlobStore no longer takes an interface with methods; check another option")
	}
	c := &faceCheck{pkg: pkg, seen: map[types.Type]bool{}}
	c.name(option, "its signature")
	for i := range store.NumMethods() {
		if m := store.Method(i); !c.seen[m.Type()] {
			t.Errorf("the check on WithBlobStore did not reach blob.Store's %s", m.Name())
		}
	}
}

// mustWrite lists the internal types a caller would have to name to use obj.
func mustWrite(pkg *types.Package, obj types.Object) []string {
	c := &faceCheck{pkg: pkg, seen: map[types.Type]bool{}}
	switch o := obj.(type) {
	case *types.Func:
		c.name(o.Type(), "its signature")
	case *types.TypeName:
		if o.IsAlias() {
			c.shape(types.Unalias(o.Type()), "the type it stands for")
			break
		}
		// A type declared here has a public name. Only a struct's fields
		// are written by a caller; an Option's inside is this package's.
		if s, ok := o.Type().Underlying().(*types.Struct); ok {
			c.fields(s, "its")
		}
	}
	return c.bad
}

type faceCheck struct {
	pkg  *types.Package
	seen map[types.Type]bool
	bad  []string
	// reached is each named type of this module the walk came to: what the
	// public face is made of (publicface_record_test.go).
	reached map[*types.TypeName]bool
}

func (c *faceCheck) reach(o *types.TypeName) {
	if c.reached != nil {
		c.reached[o] = true
	}
}

func internalPath(p string) bool { return strings.Contains("/"+p+"/", "/internal/") }

// name walks a type a caller writes out, and reports each internal type in it.
func (c *faceCheck) name(t types.Type, where string) {
	if c.seen[t] {
		return
	}
	c.seen[t] = true
	switch t := t.(type) {
	case *types.Alias:
		p := t.Obj().Pkg()
		switch {
		case p == nil: // any
		case p == c.pkg:
			// A name this package gives: the caller writes the name, and
			// then implements or fills what it stands for.
			c.reach(t.Obj())
			c.shape(types.Unalias(t), where+", "+t.Obj().Name())
		default:
			// Another package's alias, an internal one included, is as
			// good as what it stands for: the caller writes that.
			c.name(t.Rhs(), where)
		}
	case *types.Named:
		p := t.Obj().Pkg()
		switch {
		case p == nil: // error
		case internalPath(p.Path()):
			c.bad = append(c.bad, fmt.Sprintf("%s names %s.%s", where, p.Path(), t.Obj().Name()))
		case p == c.pkg:
			// A type declared here has a public name. Only a struct's
			// fields are written by a caller; an Option's inside is this
			// package's own.
			c.reach(t.Obj())
			if s, ok := t.Underlying().(*types.Struct); ok {
				c.fields(s, where+", "+t.Obj().Name())
			}
		case strings.HasPrefix(p.Path(), c.pkg.Path()+"/"):
			// A public type of this module. The caller implements it, fills
			// it or writes it, so what it is made of is checked too.
			c.reach(t.Obj())
			c.shape(t, where+", "+p.Name()+"."+t.Obj().Name())
		}
		for i := range t.TypeArgs().Len() {
			c.name(t.TypeArgs().At(i), where)
		}
	case *types.Pointer:
		c.name(t.Elem(), where)
	case *types.Slice:
		c.name(t.Elem(), where)
	case *types.Array:
		c.name(t.Elem(), where)
	case *types.Chan:
		c.name(t.Elem(), where)
	case *types.Map:
		c.name(t.Key(), where)
		c.name(t.Elem(), where)
	case *types.Signature:
		c.tuple(t.Params(), where)
		c.tuple(t.Results(), where)
	case *types.Struct:
		c.fields(t, where)
	case *types.Interface:
		c.methods(t, where)
	}
}

// shape walks what a public name stands for. The type itself may be internal,
// since the caller writes the public name; what the caller implements (an
// interface's methods), fills (a struct's fields) or writes (a function) may
// not be.
func (c *faceCheck) shape(t types.Type, where string) {
	switch u := t.Underlying().(type) {
	case *types.Interface:
		c.methods(u, where)
	case *types.Struct:
		c.fields(u, where)
	case *types.Signature:
		c.name(u, where)
	}
}

func (c *faceCheck) tuple(tu *types.Tuple, where string) {
	for i := range tu.Len() {
		c.name(tu.At(i).Type(), where)
	}
}

func (c *faceCheck) fields(s *types.Struct, where string) {
	for i := range s.NumFields() {
		if f := s.Field(i); f.Exported() {
			c.name(f.Type(), where+" field "+f.Name())
		}
	}
}

func (c *faceCheck) methods(in *types.Interface, where string) {
	for i := range in.NumMethods() {
		m := in.Method(i)
		c.name(m.Type(), where+" method "+m.Name())
	}
}

// publicFace type-checks this package's own files against the export data
// the go command built for what they import.
func publicFace(t *testing.T) *types.Package {
	t.Helper()
	pkg, _ := loadFace(t)
	return pkg
}

// loadFace is publicFace with the importer it read through, for a type the
// package's own files do not name: what a registered kind returns.
func loadFace(t *testing.T) (*types.Package, types.Importer) {
	t.Helper()
	bp, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range bp.GoFiles {
		f, err := parser.ParseFile(fset, filepath.Join(bp.Dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	exports := exportFiles(t)
	lookup := func(path string) (io.ReadCloser, error) {
		file := exports[path]
		if file == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(file)
	}
	imp := importer.ForCompiler(fset, "gc", lookup)
	conf := types.Config{Importer: imp}
	pkg, err := conf.Check(modulePath(t), fset, files, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pkg, imp
}

// modulePath is this module's path, which is this package's import path: the
// package is the module's root. The check tells this module's public
// packages from another module's by it.
func modulePath(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if path, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.TrimSpace(path)
		}
	}
	t.Fatal("go.mod names no module")
	return ""
}

// exportFiles is where the go command keeps the export data of each package
// this one depends on. The build is the one this test was built with, so it
// is read from the cache and compiles nothing again.
func exportFiles(t *testing.T) map[string]string {
	t.Helper()
	args := []string{"list", "-export", "-deps", "-f", "{{.ImportPath}}\t{{.Export}}"}
	if raceBuild {
		args = append(args, "-race")
	}
	cmd := exec.Command("go", append(args, ".")...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -export: %v", err)
	}
	files := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if path, file, ok := strings.Cut(line, "\t"); ok && file != "" {
			files[path] = file
		}
	}
	return files
}

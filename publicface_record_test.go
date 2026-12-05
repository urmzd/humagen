package humagen

import (
	"flag"
	"fmt"
	"go/types"
	"os"
	"sort"
	"strings"
	"testing"
)

// publicFaceFile records what a program in another module builds against:
// every exported name of this package, what a kind in each slot returns, and
// every type of this module such a program must implement, fill or write to
// use one. A change to it is a
// change to that program's build (docs/reference/extending.md).
const publicFaceFile = "api/public-face.txt"

var updatePublicFace = flag.Bool("update-public-face", false, "rewrite "+publicFaceFile+" from the code")

// The record is checked in, so a change to the public face is a line in a
// pull request, and scripts/public-face-breaking.sh can tell a removal from
// an addition. Rewrite it with:
//
//	go test -run TestPublicFaceIsRecorded -update-public-face .
func TestPublicFaceIsRecorded(t *testing.T) {
	pkg, imp := loadFace(t)
	got := recordFace(t, pkg, imp)
	if *updatePublicFace {
		if err := os.WriteFile(publicFaceFile, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(publicFaceFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) == got {
		return
	}
	in := func(lines string) map[string]bool {
		set := map[string]bool{}
		for _, l := range strings.Split(lines, "\n") {
			set[l] = true
		}
		return set
	}
	recorded, now := in(string(want)), in(got)
	var diff []string
	for l := range recorded {
		if !now[l] {
			diff = append(diff, "- "+l)
		}
	}
	for l := range now {
		if !recorded[l] {
			diff = append(diff, "+ "+l)
		}
	}
	sort.Strings(diff)
	t.Fatalf("the public face is not what %s records. If the change is meant, run\n\n\tgo test -run TestPublicFaceIsRecorded -update-public-face .\n\nand read docs/reference/extending.md: a removed line is a breaking change.\n\n%s",
		publicFaceFile, strings.Join(diff, "\n"))
}

// kindTypes is what a registered kind returns, by slot: the type the platform
// asks a Factory's answer to be (build in internal/app). A Factory returns
// any, so no signature says it, and it is written here. A path with no dot
// in its first part is under this module.
var kindTypes = map[string][]string{
	Blobs:      {"pkg/blob.Store"},
	Bus:        {"github.com/urmzd/saige/orchestration/bus.Bus"},
	Connectors: {"pkg/catalog.Crawler", "pkg/catalog.Querier", "pkg/catalog.ReaderQuerier"},
	Embedder:   {"pkg/knowledge.Embedder"},
	Extensions: {".Extension"},
	Models:     {"github.com/urmzd/saige/orchestration/turn/native.ProviderFunc"},
	Realtime:   {"pkg/realtime.Provider"},
	Sandbox:    {"github.com/urmzd/saige/orchestration/isolation.Leaser"},
	Speech:     {"pkg/speech.Transcriber"},
	Tools:      {"github.com/urmzd/saige/orchestration/runtime.Catalog"},
}

// kindType finds one entry of kindTypes.
func kindType(t *testing.T, pkg *types.Package, imp types.Importer, entry string) *types.TypeName {
	t.Helper()
	i := strings.LastIndex(entry, ".")
	path, name := entry[:i], entry[i+1:]
	in := pkg
	if path != "" {
		if first, _, _ := strings.Cut(path, "/"); !strings.Contains(first, ".") {
			path = pkg.Path() + "/" + path
		}
		var err error
		if in, err = imp.Import(path); err != nil {
			t.Fatalf("kindTypes names %s: %v", entry, err)
		}
	}
	o, ok := in.Scope().Lookup(name).(*types.TypeName)
	if !ok {
		t.Fatalf("kindTypes names %s, and %s has no such type", entry, in.Path())
	}
	return o
}

// A slot with no entry in kindTypes is one whose kinds are neither checked
// nor recorded, so each slot constant of this package needs one.
func TestEverySlotSaysWhatItsKindsReturn(t *testing.T) {
	pkg, imp := loadFace(t)
	for _, name := range pkg.Scope().Names() {
		c, ok := pkg.Scope().Lookup(name).(*types.Const)
		if !ok || !c.Exported() {
			continue
		}
		slot := strings.Trim(c.Val().ExactString(), `"`)
		if len(kindTypes[slot]) == 0 {
			t.Errorf("%s (%q) has no entry in kindTypes", name, slot)
		}
	}
	// What a kind returns is written by a program in another module, as
	// what an option takes is.
	for slot, entries := range kindTypes {
		for _, entry := range entries {
			c := &faceCheck{pkg: pkg, seen: map[types.Type]bool{}}
			c.name(kindType(t, pkg, imp, entry).Type(), "what a "+slot+" kind returns")
			for _, bad := range c.bad {
				t.Errorf("%s: %s, which a program in another module cannot name", entry, bad)
			}
		}
	}
}

// recordFace writes the public face as text: one line for each name, and a
// block for each type, both in a fixed order.
func recordFace(t *testing.T, pkg *types.Package, imp types.Importer) string {
	module := pkg.Path()
	qual := func(p *types.Package) string {
		switch {
		case p == pkg:
			return pkg.Name()
		case strings.HasPrefix(p.Path(), module+"/"):
			return strings.TrimPrefix(p.Path(), module+"/")
		}
		return p.Path()
	}
	str := func(t types.Type) string { return types.TypeString(t, qual) }

	c := &faceCheck{pkg: pkg, seen: map[types.Type]bool{}, reached: map[*types.TypeName]bool{}}
	var names []string
	for _, name := range pkg.Scope().Names() {
		obj := pkg.Scope().Lookup(name)
		if !obj.Exported() {
			continue
		}
		switch o := obj.(type) {
		case *types.Const:
			names = append(names, fmt.Sprintf("const %s.%s = %s", pkg.Name(), name, o.Val().ExactString()))
		case *types.Func:
			names = append(names, fmt.Sprintf("func %s.%s%s", pkg.Name(), name, strings.TrimPrefix(str(o.Type()), "func")))
			c.name(o.Type(), "")
		case *types.TypeName:
			c.reach(o)
			if o.IsAlias() {
				c.shape(types.Unalias(o.Type()), "")
			} else if s, ok := o.Type().Underlying().(*types.Struct); ok {
				c.fields(s, "")
			}
		}
	}

	for slot, entries := range kindTypes {
		for _, entry := range entries {
			o := kindType(t, pkg, imp, entry)
			names = append(names, fmt.Sprintf("kind %s returns %s.%s", slot, qual(o.Pkg()), o.Name()))
			c.name(o.Type(), "")
		}
	}

	var blocks []string
	for o := range c.reached {
		blocks = append(blocks, recordType(o, pkg, qual))
	}
	sort.Strings(names)
	sort.Strings(blocks)
	var b strings.Builder
	b.WriteString("# What a program in another module builds against. Written by\n")
	b.WriteString("# go test -run TestPublicFaceIsRecorded -update-public-face .\n")
	b.WriteString("# A removed or changed line is a breaking change: docs/reference/extending.md.\n\n")
	b.WriteString(strings.Join(names, "\n"))
	b.WriteString("\n\n")
	b.WriteString(strings.Join(blocks, "\n"))
	return b.String()
}

// recordType writes one type. Every line names the type, so the same field
// or method on two types is two different lines. An interface a program
// implements breaks when a method is added, so its first line counts its
// methods: an addition changes that line, which reads as a removal.
func recordType(o *types.TypeName, pkg *types.Package, qual types.Qualifier) string {
	str := func(t types.Type) string { return types.TypeString(t, qual) }
	name := qual(o.Pkg()) + "." + o.Name()
	t := types.Unalias(o.Type())
	var b strings.Builder
	switch u := t.Underlying().(type) {
	case *types.Interface:
		fmt.Fprintf(&b, "type %s interface, %d methods\n", name, u.NumMethods())
		for i := range u.NumMethods() {
			m := u.Method(i)
			fmt.Fprintf(&b, "\t%s.%s%s\n", name, m.Name(), strings.TrimPrefix(str(m.Type()), "func"))
		}
		return b.String()
	case *types.Struct:
		fmt.Fprintf(&b, "type %s struct\n", name)
		for i := range u.NumFields() {
			if f := u.Field(i); f.Exported() {
				fmt.Fprintf(&b, "\t%s.%s %s\n", name, f.Name(), str(f.Type()))
			}
		}
	case *types.Signature:
		// A function type declared here is this package's own inside
		// (Option): a program names it and does not write it.
		if o.Pkg() == pkg && !o.IsAlias() {
			fmt.Fprintf(&b, "type %s func\n", name)
		} else {
			fmt.Fprintf(&b, "type %s %s\n", name, str(u))
		}
	default:
		fmt.Fprintf(&b, "type %s %s\n", name, str(u))
	}
	// What a program calls on a value of the type.
	ms := types.NewMethodSet(types.NewPointer(t))
	var methods []string
	for m := range ms.Methods() {
		if f := m.Obj(); f.Exported() {
			methods = append(methods, fmt.Sprintf("\t%s.%s%s\n", name, f.Name(), strings.TrimPrefix(str(f.Type()), "func")))
		}
	}
	sort.Strings(methods)
	b.WriteString(strings.Join(methods, ""))
	return b.String()
}

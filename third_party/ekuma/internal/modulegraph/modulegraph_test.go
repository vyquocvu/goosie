// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package modulegraph_test

import (
	"fmt"
	"maps"
	"testing"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/modulegraph"
)

// graph holds the nodes of a graph by the names of their modules.
type graph map[string]*modulegraph.Node[string]

// module returns the node of the source text module name, which it creates.
func (g graph) module(name string) *modulegraph.Node[string] {
	if g[name] == nil {
		n := modulegraph.NewSourceNode(name, &bytecode.Module{})
		g[name] = &n
	}
	return g[name]
}

// request adds a request of dep to n and returns its index.
func request(n, dep *modulegraph.Node[string]) int32 {
	n.AppendRequested(dep)
	return int32(len(n.Requested()) - 1)
}

// local adds exports of bindings of the module name, whose indices follow the order of exports.
func (g graph) local(name string, exports ...string) {
	code := g.module(name).Code()
	for _, e := range exports {
		code.LocalExports = append(code.LocalExports, bytecode.LocalExport{
			Name:    e,
			Binding: int32(len(code.LocalExports)),
		})
	}
}

// indirect adds the export of the binding importName of dep as export to the module name.
func (g graph) indirect(name, export, dep, importName string) {
	n := g.module(name)
	n.Code().IndirectExports = append(n.Code().IndirectExports, bytecode.IndirectExport{
		Name:       export,
		Request:    request(n, g.module(dep)),
		ImportName: importName,
	})
}

// star adds export * from each of deps to the module name.
func (g graph) star(name string, deps ...string) {
	n := g.module(name)
	for _, dep := range deps {
		n.Code().StarExports = append(n.Code().StarExports, request(n, g.module(dep)))
	}
}

// TestExportsOfManyNames checks the exports of a module with enough names that its star exports
// are resolved together when they form no cycle.
func TestExportsOfManyNames(t *testing.T) {
	for _, cyclic := range []bool{false, true} {
		t.Run(fmt.Sprintf("cyclic=%t", cyclic), func(t *testing.T) {
			g := graph{}
			want := map[string]string{}

			g.local("root", "own")
			want["own"] = "root.0"
			g.star("root", "a", "b", "c", "lower", "synthetic")

			var names []string
			for i := range 40 {
				name := fmt.Sprintf("name%d", i)
				names = append(names, name)
				want[name] = fmt.Sprintf("a.%d", i)
			}
			g.local("a", names...)
			g.local("a", "default", "own")

			// a, b and c provide different bindings of clash.
			g.local("a", "clash")
			g.local("b", "clash")
			g.local("c", "clash")

			// b and c provide the same binding of shared.
			g.local("d", "shared", "inner")
			g.star("b", "d")
			g.star("c", "d")
			want["shared"] = "d.0"
			g.indirect("c", "renamed", "d", "inner")
			want["renamed"] = "d.1"
			want["inner"] = "d.1"

			// b and c provide different bindings of d.
			g.indirect("b", "pair", "d", "shared")
			g.indirect("c", "pair", "d", "inner")

			// b provides its own binding, and c that of d.
			g.local("d", "overridden")
			g.local("b", "overridden")

			// The export of b hides that of its star export.
			g.star("b", "e")
			g.local("e", "unused", "hidden")
			g.local("b", "hidden")
			want["hidden"] = "b.2"
			want["unused"] = "e.0"

			// An export that does not resolve hides that of a star export, too.
			g.local("f", "dangling")
			g.star("c", "f")
			g.indirect("c", "dangling", "d", "missing")

			// A name that is ambiguous further down stays ambiguous.
			g.local("lower1", "lowerClash")
			g.local("lower2", "lowerClash")
			g.star("lower", "lower1", "lower2")

			// A synthetic module contributes named exports, including conflicting bindings.
			*g["synthetic"] = modulegraph.NewSyntheticNode("synthetic", []string{"default", "host", "hostClash"})
			g.local("e", "hostClash")
			want["host"] = "synthetic.1"

			if cyclic {
				g.star("d", "root")
			}

			got := map[string]string{}
			for _, e := range g["root"].Exports(nil) {
				got[e.Name] = fmt.Sprintf("%s.%d", e.Resolution.Module, e.Resolution.Binding)
			}
			if !maps.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

func BenchmarkExportsNoStarExports(b *testing.B) {
	g := graph{}
	var names []string
	for i := range 64 {
		names = append(names, fmt.Sprintf("export_%02d", i))
	}
	g.local("m", names...)
	root := g["m"]
	b.ReportAllocs()
	for b.Loop() {
		if got := root.Exports(nil); len(got) != len(names) {
			b.Fatalf("len(Exports) = %d, want %d", len(got), len(names))
		}
	}
}

func TestDeferredNamespaceExports(t *testing.T) {
	g := graph{}
	leaf := g.module("leaf")
	a := g.module("a")
	b := g.module("b")
	c := g.module("c")

	a.Code().IndirectExports = append(a.Code().IndirectExports, bytecode.IndirectExport{
		Name:     "ns",
		Request:  request(a, leaf),
		DeferAll: true,
	})
	b.Code().IndirectExports = append(b.Code().IndirectExports, bytecode.IndirectExport{
		Name:     "ns",
		Request:  request(b, leaf),
		DeferAll: true,
	})
	c.Code().IndirectExports = append(c.Code().IndirectExports, bytecode.IndirectExport{
		Name:    "ns",
		Request: request(c, leaf),
		All:     true,
	})

	g.star("diamond", "a", "b")
	got := g["diamond"].ResolveExport(nil, "ns")
	want := modulegraph.Resolution[string]{
		Kind:    modulegraph.Found,
		Module:  "leaf",
		Binding: modulegraph.BindingDeferredNamespace,
	}
	if got != want {
		t.Errorf("diamond ResolveExport(ns) = %+v, want %+v", got, want)
	}

	g.star("conflict", "a", "c")
	if got := g["conflict"].ResolveExport(nil, "ns"); got.Kind != modulegraph.Ambiguous {
		t.Errorf("conflict ResolveExport(ns) = %+v, want Ambiguous", got)
	}
}

func TestResolveExportDirectAllocs(t *testing.T) {
	g := graph{}
	g.local("m", "a", "b", "c")
	m := g.module("m")
	syn := modulegraph.NewSyntheticNode("syn", []string{"x", "y"})

	if allocs := testing.AllocsPerRun(100, func() {
		res := m.ResolveExport(nil, "b")
		if res.Kind != modulegraph.Found || res.Binding != 1 {
			t.Fatalf("unexpected local resolution: %+v", res)
		}
		sres := syn.ResolveExport(nil, "y")
		if sres.Kind != modulegraph.Found || sres.Binding != 1 {
			t.Fatalf("unexpected synthetic resolution: %+v", sres)
		}
	}); allocs != 0 {
		t.Errorf("direct ResolveExport allocs = %v, want 0", allocs)
	}
}

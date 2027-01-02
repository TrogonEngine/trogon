package usd

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestCollectionResolution(t *testing.T) {
	// ComputeBoundMaterial in OpenUSD 26.11 resolves each purpose before
	// falling back to any all-purpose binding in the namespace.
	scene := textLayer(t, `def Xform "A" {
  rel material:binding=</Default>
  rel material:binding:preview=</Preview>
  rel collection:First:includes=[</A/Red>,</A/Blue>,</A/Shared>]
  rel collection:First:excludes=</A/Blue/Outside>
  rel collection:Second:includes=[</A/Blue>,</A/Shared>]
  rel collection:Third:includes=</A/Shared>
  rel material:binding:collection:paint10=[</A.collection:Second>,</Blue>]
  rel material:binding:collection:paint2=[</Red>,</A.collection:First>]
  rel material:binding:collection:z=[</A.collection:Third>,</Gold>] (bindMaterialAs="strongerThanDescendants")
  rel material:binding:collection:full:best=[</A.collection:Third>,</Full>]
  def Cube "Plain" {}
  def Cube "Red" {rel material:binding=</Child>}
  def Cube "Blue" {
   def Cube "Outside" {}
  }
  def Cube "Shared" {
   def Sphere "Nested" {rel material:binding=</Child> rel material:binding:preview=</Local>}
  }
 }`)
	for _, tc := range []struct {
		purpose string
		want    []string
	}{
		{"", []string{"Default", "Child", "Red", "Blue", "Red", "Gold"}},
		{"preview", []string{"Preview", "Preview", "Preview", "Preview", "Preview", "Local"}},
		{"full", []string{"Default", "Child", "Red", "Blue", "Full", "Full"}},
	} {
		stage, err := (Composition{MaterialPurpose: tc.purpose}).Compose(t.Context(), "", scene)
		if err != nil {
			t.Fatal(err)
		}
		for i, path := range []string{"Plain", "Red", "Blue", "Blue/Outside", "Shared", "Shared/Nested"} {
			if got := stage.Paths["/A/"+path].Material; got != "/"+tc.want[i] {
				t.Errorf("purpose %q %s got %s want %s", tc.purpose, path, got, tc.want[i])
			}
		}
	}
}

func TestCollectionLayers(t *testing.T) {
	source := textLayer(t, `
 (defaultPrim="Lib")
 def Xform "Lib" {
  rel material:binding=</Lib/Base>
  rel collection:All:includes=</Lib/Group>
  rel collection:All:excludes=</Lib/Group/Out>
  uniform token collection:One:expansionRule="explicitOnly"
  rel collection:One:includes=</Lib/Group/Out/Back>
  rel collection:Paint:includes=[</Lib.collection:All>,</Lib.collection:One>]
  rel collection:Gold:includes=</Lib/Group>
  rel forward=</Lib/Paint>
  rel material:binding:collection:a=[</Lib.collection:Gold>,</Lib/Gold>]
  rel material:binding:collection:z=[</Lib.collection:Paint>,</Lib.forward>] (bindMaterialAs="strongerThanDescendants")
  def Cube "Group" {
   def Cube "Child" {rel material:binding=</Lib/Base>}
   def Cube "Out" { def Cube "Back" {def Cube "Next"{}} }
  }
  def Material "Base"{}
  def Material "Paint"{}
  def Material "Gold"{}
 }`)
	main := textLayer(t, `
 def "One" (references=@lib@){
  reorder properties=["material:binding:collection:z"]
  rel material:binding:collection:z=[<.collection:Paint>,</Teal>]
 }
 def "Two" (references=@lib@) {
  delete rel collection:All:includes=</Two/Group>
 }
 def "Three" (references=@lib@) {
  reorder properties=["material:binding:collection:z"]
  rel material:binding:collection:z (bindMaterialAs="weakerThanDescendants")
 }
 def Material "Teal" {}
 `)
	c := Composition{Load: func(_, _ string) (string, *Layer, error) { return "lib", source, nil }}
	stage, err := c.Compose(t.Context(), "", main)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/One/Group": "/Teal", "/One/Group/Child": "/Teal", "/One/Group/Out": "/One/Gold",
		"/One/Group/Out/Back": "/Teal", "/One/Group/Out/Back/Next": "/One/Gold",
		"/Two/Group": "/Two/Gold", "/Two/Group/Child": "/Two/Base",
		"/Three/Group": "/Three/Paint", "/Three/Group/Child": "/Three/Base",
	} {
		if got := stage.Paths[path].Material; got != want {
			t.Errorf("%s got %q want %q", path, got, want)
		}
	}
}

func TestCollectionRules(t *testing.T) {
	for _, tc := range []struct {
		attrs string
		want  []string
	}{
		{`uniform bool collection:Test:includeRoot=true rel collection:Test:excludes=</A/B>`, []string{"A", "C"}},
		{`uniform bool collection:Test:includeRoot=true uniform token collection:Test:expansionRule="explicitOnly" rel collection:Test:includes=</A/B>`, []string{"B"}},
		{`rel collection:Test:includes=[</A>,</A/B/Leaf>] rel collection:Test:excludes=</A/B>`, []string{"A", "Leaf", "C"}},
		{`rel collection:Test:includes=[</A.collection:Other>,</A/B>]`, []string{"B", "Leaf", "C"}},
		{`rel collection:Test:includes=[</A/B>,</A.collection:Other>]`, []string{"C"}},
		{`rel collection:Test:includes=</A/C> pathExpression collection:Test:membershipExpression="//B"`, []string{"C"}},
		{`uniform token collection:Test:mode="expression" rel collection:Test:includes=</A/C> pathExpression collection:Test:membershipExpression="//B"`, []string{"B"}},
	} {
		s := textLayer(t, `def Cube "A" {
   rel collection:Other:includes=</A/C>
   rel collection:Other:excludes=</A/B>
   rel material:binding:collection:Test=[</A.collection:Test>,</M>]
   `+tc.attrs+`
   def Cube "B"{def Sphere "Leaf"{}}
   def Cube "C"{}
  }
  def Cube "NotScoped"{}`)
		l, err := (Composition{}).Compose(t.Context(), "", s)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, path := range []string{"/A", "/A/B", "/A/B/Leaf", "/A/C", "/NotScoped"} {
			if p := l.Paths[path]; p.Material == "/M" {
				got = append(got, p.Name)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s got %v want %v", tc.attrs, got, tc.want)
		}
	}
}

func TestCollectionPatterns(t *testing.T) {
	source := textLayer(t, `(defaultPrim="Asset")
 def Xform "Asset"{
  pathExpression collection:Body:membershipExpression="/Asset//Panel?"
  pathExpression collection:Select:membershipExpression="%:Body - /Asset//Panel3"
  rel material:binding:collection:paint=[</Asset.collection:Select>,</Asset/M>]
  def Material "M" {}
  def Xform "Shell" (kind="component"){
   def Mesh "Panel1"{}
   def Cube "Panel2"(prepend apiSchemas=["MaterialBindingAPI"]){}
   def Mesh "Panel3"{}
   def Points "Trim" {}
  }
 }`)
	for _, tc := range []struct{ expr, want string }{
		{"%_", "Panel1 Panel2"},
		{"%_ + Shell/Trim", "Panel1 Panel2 Trim"},
		{"%:Body & //{isa:Cube or (isa:Mesh and not abstract)}", "Panel1 Panel2 Panel3"},
		{"%/Placed:Body & ~//P*2", "Panel1 Panel3"},
		{"//{kind:component}//{isa:PointBased}", "Panel1 Panel3 Trim"},
		{"//{isa:Gprim and hasAPI:MaterialBindingAPI}", "Panel2"},
		{"//Panel[12] //Trim - //Panel1", "Panel2 Trim"},
		{"//Panel1 + //Panel3 & //Panel2", ""},
		{"//Panel? - //Panel3 + //Panel1", "Panel2"},
		{"//Panel* & (//Panel[13] - //Panel1)", "Panel3"},
		{"//Panel1//", "Panel1"},
		{"//Panel1//*", ""},
	} {
		stage := textLayer(t, fmt.Sprintf(`def "Placed" (references=@asset@){
   pathExpression collection:Select:membershipExpression=%q
  }`, tc.expr))
		c := Composition{Load: func(_, _ string) (string, *Layer, error) { return "asset", source, nil }}
		result, err := c.Compose(t.Context(), "", stage)
		if err != nil {
			t.Fatalf("%q: %v", tc.expr, err)
		}
		var names []string
		for _, p := range result.Paths["/Placed/Shell"].Children {
			if p.Material == "/Placed/M" {
				names = append(names, p.Name)
			}
		}
		if got := strings.Join(names, " "); got != tc.want {
			t.Errorf("%s got %q want %q", tc.expr, got, tc.want)
		}
	}
}

func TestCollectionLimits(t *testing.T) {
	for _, attrs := range []string{
		`rel collection:a:includes=</P.collection:b> rel collection:b:includes=</P.collection:a>`,
		`pathExpression collection:a:membershipExpression="%:b" pathExpression collection:b:membershipExpression="%:a"`,
		`pathExpression collection:a:membershipExpression="(/P//"`,
		`pathExpression collection:a:membershipExpression="//{unknownPredicate}"`,
		`rel collection:a:includes=</P.forward> rel forward=</P.forward>`,
		`pathExpression collection:a:membershipExpression="` + strings.Repeat("~", 257) + `//P"`,
	} {
		stage := textLayer(t, `def Cube "P"{ rel material:binding:collection:bad=[</P.collection:a>,</M>] `+attrs+`}`)
		if _, err := (Composition{}).Compose(t.Context(), "", stage); err == nil {
			t.Errorf("accepted %.60s", attrs)
		}
	}
}

func TestPropertyOrder(t *testing.T) {
	names := []string{"a2", "a12", "A3", "a4", "a01", "a001", "a1", "a10", "a11", "B", "b", "a", "_A", "cat", "cAt", "c1", "cZ", "c_", "c2i"}
	slices.SortFunc(names, dictionaryOrder)
	if got := strings.Join(names, " "); got != "_A a a1 a01 a001 a2 A3 a4 a10 a11 a12 B b c1 c2i c_ cAt cat cZ" {
		t.Fatal(got)
	}
}

func TestCollectionRelativeAndVariant(t *testing.T) {
	scene := textLayer(t, `
        def Cube "A" (variantSets="shape" variants={string shape="Square"}) {
            pathExpression collection:here:membershipExpression="."
            pathExpression collection:round:membershipExpression="/A{variant(shape=Round)}//"
            rel material:binding:collection:a=[</A.collection:round>,</Round>]
            rel material:binding:collection:b=[</A.collection:here>,</Here>]
            variantSet "shape"={
                "Round" {def Sphere "Model" {}}
                "Square" {def Cube "Model" {}}
            }
        }`)
	for _, shape := range []string{"Square", "Round"} {
		stage, err := (Composition{Selections: map[string]map[string]string{"/A": {"shape": shape}}}).Compose(t.Context(), "", scene)
		if err != nil {
			t.Fatal(err)
		}
		a, b := stage.Paths["/A"].Material, stage.Paths["/A/Model"].Material
		if shape == "Square" && (a != "/Here" || b != "") || shape == "Round" && (a != "/Round" || b != "/Round") {
			t.Fatal(shape, a, b)
		}
	}
}

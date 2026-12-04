package bindgen

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The types below live in package bindgen itself. Pointing Spec.ModulePath at this package's
// import path and Spec.ModuleDir at a temp dir lets each test supply the source the generator
// reads for them.

const selfPath = "github.com/BorrowedMirror/divvy/internal/bindgen"

type plainSvc struct{}

func (plainSvc) Do(int)              {}
func (plainSvc) Get() plainEnum      { return "" }
func (plainSvc) Empty() emptyPayload { return emptyPayload{} }

type plainEnum string

type emptyPayload struct{}

type mismatchSvc struct{}

func (mismatchSvc) F(a, b int) {}

type badParamSvc struct{}

func (badParamSvc) F(m map[int]string) {}

type badResultSvc struct{}

func (badResultSvc) F() (int, int) { return 0, 0 }

type tooManySvc struct{}

func (tooManySvc) F() (int, int, error) { return 0, 0, nil }

type badStructSvc struct{}

func (badStructSvc) F() withChan { return withChan{} }

type failSvc struct{}

func (failSvc) F() error { return nil }

type withChan struct {
	C chan int `json:"c"`
}

type embedBase struct {
	A int `json:"a"`
}

type embedPtr struct {
	B bool `json:"b"`
}

type EmbedLit struct{}

type EmbedCode string

type embedder struct {
	embedBase
	*embedPtr
	EmbedLit
	EmbedCode
	N    int `json:"n,string"`
	Skip int `json:"-"`
	Bare int
}

type badEmbedder struct {
	withChan
}

func writeSource(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600))
	}
	return dir
}

func sourceSpec(t *testing.T, svc reflect.Type, src string) Spec {
	t.Helper()
	return Spec{
		Service:    svc,
		ModulePath: selfPath,
		ModuleDir:  writeSource(t, map[string]string{"svc.go": "package bindgen\n\n" + src}),
	}
}

func TestGenerateFromSuppliedSource(t *testing.T) {
	s := sourceSpec(t, reflect.TypeFor[plainSvc](), `
func (plainSvc) Do(int) {}

func (plainSvc) Get() plainEnum { return "" }

func (plainSvc) Empty() emptyPayload { return emptyPayload{} }

const (
	EnumX plainEnum = "x"
	EnumY plainEnum = "y"
)
`)
	out, err := Generate(s)
	require.NoError(t, err)
	got := string(out)
	assert.Contains(t, got, "\tdo: (_: number) => invoke<null>(\"do\", { _ }),\n")
	assert.Contains(t, got, "\tdo: [\""+selfPath+".plainSvc.Do\", [\"_\"]],\n")
	assert.Contains(t, got, "\tget: () => invoke<plainEnum>(\"get\", {}),\n")
	assert.Contains(t, got, "export type plainEnum = \"x\" | \"y\";\n")
	assert.Contains(t, got, "export type emptyPayload = Record<string, never>;\n")
	assert.Contains(t, got, "/** Events */\nexport const events = {\n\n};")
}

func TestGenerateErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		svc    reflect.Type
		src    string
		mutate func(s *Spec)
		want   string
	}{
		{
			name: "parameter names disagree with the binary",
			svc:  reflect.TypeFor[mismatchSvc](),
			src:  "func (mismatchSvc) F(a int) {}\n",
			want: "F: could not read parameter names from source",
		},
		{
			name: "unsupported parameter",
			svc:  reflect.TypeFor[badParamSvc](),
			src:  "func (badParamSvc) F(m map[int]string) {}\n",
			want: "F(m): map key int: only string keys have a JSON object form",
		},
		{
			name: "second result is not an error",
			svc:  reflect.TypeFor[badResultSvc](),
			src:  "func (badResultSvc) F() (int, int) {}\n",
			want: "F: second result must be error",
		},
		{
			name: "three results",
			svc:  reflect.TypeFor[tooManySvc](),
			src:  "func (tooManySvc) F() (int, int, error) {}\n",
			want: "F: too many results",
		},
		{
			name:   "unsupported error type",
			svc:    reflect.TypeFor[failSvc](),
			src:    "func (failSvc) F() error {}\n",
			mutate: func(s *Spec) { s.Error = reflect.TypeFor[map[int]string]() },
			want:   "error type: map key int",
		},
		{
			name: "unsupported event payload",
			svc:  reflect.TypeFor[plainSvc](),
			src:  "func (plainSvc) Do(int) {}\nfunc (plainSvc) Get() {}\nfunc (plainSvc) Empty() {}\n",
			mutate: func(s *Spec) {
				s.Events = []Event{{Name: "bad", Wire: "bad", Payload: reflect.TypeFor[chan int]()}}
			},
			want: "event bad: unsupported type chan int",
		},
		{
			name: "unsupported struct field",
			svc:  reflect.TypeFor[badStructSvc](),
			src:  "func (badStructSvc) F() withChan {}\n",
			want: "withChan.C: unsupported type chan int",
		},
		{
			name:   "unreadable service source",
			svc:    reflect.TypeFor[plainSvc](),
			mutate: func(s *Spec) { s.ModuleDir = filepath.Join(s.ModuleDir, "missing") },
			want:   "missing: no such file or directory",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := sourceSpec(t, tc.svc, tc.src)
			if tc.mutate != nil {
				tc.mutate(&s)
			}
			_, err := Generate(s)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestRef(t *testing.T) {
	for _, tc := range []struct {
		typ     reflect.Type
		want    string
		wantErr string
	}{
		{typ: reflect.TypeFor[time.Time](), want: "string"},
		{typ: reflect.TypeFor[*int](), want: "number | null"},
		{typ: reflect.TypeFor[[]*int](), want: "(number | null)[]"},
		{typ: reflect.TypeFor[[2]bool](), want: "boolean[]"},
		{typ: reflect.TypeFor[map[string]uint8](), want: "{ [key in string]: number }"},
		{typ: reflect.TypeFor[float32](), want: "number | null"},
		{typ: reflect.TypeFor[string](), want: "string"},
		{typ: reflect.TypeFor[any](), want: "unknown"},
		{typ: reflect.TypeFor[*embedBase](), want: "embedBase_Deserialize | null"},
		{typ: reflect.TypeFor[map[int]bool](), wantErr: "map key int: only string keys have a JSON object form"},
		{typ: reflect.TypeFor[time.Duration](), wantErr: "time.Duration: named number type needs a Literal entry"},
		{typ: reflect.TypeFor[struct{ A int }](), wantErr: "anonymous struct struct { A int }: give it a name"},
		{typ: reflect.TypeFor[func()](), wantErr: "unsupported type func()"},
		{typ: reflect.TypeFor[[]chan int](), wantErr: "unsupported type chan int"},
	} {
		t.Run(tc.typ.String(), func(t *testing.T) {
			g := &gen{named: map[string]reflect.Type{}, docs: map[string]*pkgDocs{}}
			got, err := g.ref(tc.typ, de)
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestFieldsFlattenEmbeddedStructs(t *testing.T) {
	g := &gen{
		spec:  Spec{Literal: map[reflect.Type]string{reflect.TypeFor[EmbedLit](): "{}"}},
		named: map[string]reflect.Type{}, docs: map[string]*pkgDocs{},
	}
	fields, err := g.fields(reflect.TypeFor[embedder]())
	require.NoError(t, err)
	type nameTS struct{ name, ser string }
	var got []nameTS
	for _, f := range fields {
		got = append(got, nameTS{f.name, f.ser})
	}
	assert.Equal(t, []nameTS{
		{"a", "number"},
		{"b", "boolean"},
		{"EmbedLit", "EmbedLit"},
		{"EmbedCode", "EmbedCode"},
		{"n", "string"},
		{"Bare", "number"},
	}, got)

	_, err = g.fields(reflect.TypeFor[badEmbedder]())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "withChan.C: unsupported type chan int")
}

func TestPkgReadsOnlyDefaultBuildGoFiles(t *testing.T) {
	dir := writeSource(t, map[string]string{
		"a.go": `package bindgen

// Grouped declares a struct and a string type in one declaration.
type (
	// Grouped is a struct.
	Grouped struct {
		// F is a field.
		F int
	}
	// Kind is a string type.
	Kind string
)

func Free() {}

func (a Grouped, b Grouped) Two() {}

func (g *Generic[T]) M() {}

func (g *Grouped) Ptr(x int, _ string) {}

const Untyped = "u"

// Lone has its comment on the declaration.
const Lone Kind = "lone"

const (
	Number Kind = 1
	// Pair are two kinds.
	PairA, PairB Kind = "pa", "pb"
	Iota Kind
	Foreign other.Kind = "f"
)
`,
		"a_test.go": "package bindgen\n\nfunc (Grouped) Tested() {}\n",
		"README.md": "not go",
		"tagged.go": "//go:build bindgen_never\n\npackage bindgen\n\nfunc (Grouped) Tagged() {}\n",
	})
	require.NoError(t, os.Mkdir(filepath.Join(dir, "nested.go"), 0o700))
	g := &gen{spec: Spec{ModulePath: selfPath, ModuleDir: dir}, docs: map[string]*pkgDocs{}}
	pd, err := g.pkg(selfPath)
	require.NoError(t, err)

	require.Len(t, pd.methods["Grouped"], 1)
	assert.Equal(t, methodDecl{name: "Ptr", params: []string{"x", "_"}, pos: pd.methods["Grouped"][0].pos}, pd.methods["Grouped"][0])
	assert.Len(t, pd.methods, 1)
	assert.Equal(t, []enumValue{
		{name: "Lone", value: "lone", doc: "Lone has its comment on the declaration.\n"},
		{name: "PairA", value: "pa", doc: "Pair are two kinds.\n"},
		{name: "PairB", value: "pb", doc: "Pair are two kinds.\n"},
	}, pd.enums["Kind"])
	assert.Len(t, pd.enums, 1)
	assert.Equal(t, "Grouped is a struct.\n", pd.types["Grouped"])
	assert.Equal(t, "Kind is a string type.\n", pd.types["Kind"])
	assert.Equal(t, map[string]map[string]string{"Grouped": {"F": "F is a field.\n"}}, pd.fields)

	again, err := g.pkg(selfPath)
	require.NoError(t, err)
	assert.Same(t, pd, again)
}

func TestPkgOutsideTheModuleHasNoDocs(t *testing.T) {
	for _, path := range []string{"fmt", selfPath + "x", ""} {
		g := &gen{spec: Spec{ModulePath: selfPath, ModuleDir: t.TempDir()}, docs: map[string]*pkgDocs{}}
		pd, err := g.pkg(path)
		require.NoError(t, err, path)
		assert.Empty(t, pd.types, path)
		assert.Empty(t, pd.methods, path)
	}
}

func TestPkgWithoutGoFilesHasNoDocs(t *testing.T) {
	g := &gen{spec: Spec{ModulePath: selfPath, ModuleDir: writeSource(t, map[string]string{"notes.txt": "x"})}, docs: map[string]*pkgDocs{}}
	pd, err := g.pkg(selfPath)
	require.NoError(t, err)
	assert.Empty(t, pd.types)
}

func TestPkgErrors(t *testing.T) {
	t.Run("parse error", func(t *testing.T) {
		g := &gen{spec: Spec{ModulePath: selfPath, ModuleDir: writeSource(t, map[string]string{"bad.go": "package"})}, docs: map[string]*pkgDocs{}}
		_, err := g.pkg(selfPath)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "bad.go")
	})
	t.Run("unreadable file", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.Symlink(filepath.Join(dir, "gone"), filepath.Join(dir, "dangling.go")))
		g := &gen{spec: Spec{ModulePath: selfPath, ModuleDir: dir}, docs: map[string]*pkgDocs{}}
		_, err := g.pkg(selfPath)
		require.Error(t, err)
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("docs of an unreadable package are empty", func(t *testing.T) {
		g := &gen{spec: Spec{ModulePath: selfPath, ModuleDir: filepath.Join(t.TempDir(), "missing")}, docs: map[string]*pkgDocs{}}
		assert.Empty(t, g.typeDoc(reflect.TypeFor[embedBase]()))
		g.docs = map[string]*pkgDocs{}
		assert.Empty(t, g.fieldDoc(reflect.TypeFor[embedBase](), "A"))
	})
	t.Run("string type in an unreadable package", func(t *testing.T) {
		g := &gen{spec: Spec{ModulePath: selfPath, ModuleDir: filepath.Join(t.TempDir(), "missing")}, docs: map[string]*pkgDocs{}}
		_, err := g.enum(reflect.TypeFor[plainEnum]())
		require.Error(t, err)
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
}

func TestJSDoc(t *testing.T) {
	assert.Empty(t, jsdoc("  \n", "\t"))
	assert.Equal(t, "\t/** One line with *\\/ inside. */\n", jsdoc("One line with */ inside.\n", "\t"))
	assert.Equal(t, "\t/**\n\t * First.\n\t *\n\t * Second.\n\t */\n", jsdoc("First.\n\nSecond.", "\t"))
}

func TestLowerFirst(t *testing.T) {
	assert.Empty(t, lowerFirst(""))
	assert.Equal(t, "élan", lowerFirst("Élan"))
}

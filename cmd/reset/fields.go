package main

import (
	"fmt"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

type renderer struct {
	pkg         *types.Package
	body        strings.Builder
	reflectName string
	usesReflect bool
	index       int
	used        map[string]bool
}

func (r *renderer) fresh(base string) string {
	n := base
	for i := 1; r.used[n]; i++ {
		n = fmt.Sprintf("%s%d", base, i)
	}
	r.used[n] = true
	return n
}
func (r *renderer) reflect() string { r.usesReflect = true; return r.reflectName }
func (r *renderer) zero(expr string) {
	fmt.Fprintf(&r.body, "%s.ValueOf(&(%s)).Elem().SetZero()\n", r.reflect(), expr)
}
func (r *renderer) notNil(expr string) string {
	if r.pkg.Scope().Lookup("nil") == nil {
		return "(" + expr + ") != nil"
	}
	return fmt.Sprintf("!%s.ValueOf(%s).IsNil()", r.reflect(), expr)
}

func hasReset(t types.Type, pkg *types.Package) bool {
	obj, _, _ := types.LookupFieldOrMethod(t, true, pkg, "Reset")
	f, ok := obj.(*types.Func)
	if !ok {
		return false
	}
	sig, ok := f.Type().(*types.Signature)
	return ok && sig.Params().Len() == 0 && sig.Results().Len() == 0 && sig.TypeParams().Len() == 0
}

func (r *renderer) emit(expr string, typ types.Type) error {
	typ = types.Unalias(typ)
	if _, ok := typ.(*types.TypeParam); ok {
		return fmt.Errorf("type parameters are not supported: %s", typ)
	}
	switch u := typ.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Kind() == types.UnsafePointer:
			r.zero(expr)
		case u.Info()&types.IsBoolean != 0:
			fmt.Fprintf(&r.body, "%s = (%s) && !(%s)\n", expr, expr, expr)
		case u.Info()&types.IsString != 0:
			fmt.Fprintf(&r.body, "%s = \"\"\n", expr)
		case u.Info()&(types.IsInteger|types.IsFloat|types.IsComplex) != 0:
			fmt.Fprintf(&r.body, "%s = 0\n", expr)
		default:
			return fmt.Errorf("unsupported basic type %s", typ)
		}
	case *types.Slice:
		fmt.Fprintf(&r.body, "%s = (%s)[:0]\n", expr, expr)
	case *types.Map:
		if r.pkg.Scope().Lookup("clear") == nil {
			fmt.Fprintf(&r.body, "clear(%s)\n", expr)
		} else {
			fmt.Fprintf(&r.body, "%s.ValueOf(%s).Clear()\n", r.reflect(), expr)
		}
	case *types.Pointer:
		fmt.Fprintf(&r.body, "if %s {\n", r.notNil(expr))
		elem := types.Unalias(u.Elem())
		if _, ok := elem.Underlying().(*types.Struct); ok && hasReset(typ, r.pkg) {
			saved := r.fresh("_resetPointer")
			fmt.Fprintf(&r.body, "func() {\n%s := %s\n", saved, expr)
			r.zero(expr)
			fmt.Fprintf(&r.body, "defer func() { %s = %s }()\n%s.Reset()\n}()\n", expr, saved, saved)
		} else if err := r.emit("*("+expr+")", u.Elem()); err != nil {
			return err
		}
		r.body.WriteString("}\n")
	case *types.Array:
		r.index++
		index := r.fresh(fmt.Sprintf("_resetIndex%d", r.index))
		fmt.Fprintf(&r.body, "for %s := range %s {\n", index, expr)
		if err := r.emit(fmt.Sprintf("(%s)[%s]", expr, index), u.Elem()); err != nil {
			return err
		}
		r.body.WriteString("}\n")
	case *types.Struct:
		if hasReset(types.NewPointer(typ), r.pkg) {
			fmt.Fprintf(&r.body, "(%s).Reset()\n", expr)
		} else {
			r.zero(expr)
		}
	case *types.Interface, *types.Chan, *types.Signature:
		r.zero(expr)
	default:
		return fmt.Errorf("unsupported type %s", typ)
	}
	return nil
}

func containsTypeParam(t types.Type, seen map[types.Type]bool) bool {
	t = types.Unalias(t)
	if seen[t] {
		return false
	}
	seen[t] = true
	switch x := t.(type) {
	case *types.TypeParam:
		return true
	case *types.Named:
		if x.TypeArgs() != nil {
			for i := 0; i < x.TypeArgs().Len(); i++ {
				if containsTypeParam(x.TypeArgs().At(i), seen) {
					return true
				}
			}
		}
		return containsTypeParam(x.Underlying(), seen)
	case *types.Pointer:
		return containsTypeParam(x.Elem(), seen)
	case *types.Slice:
		return containsTypeParam(x.Elem(), seen)
	case *types.Array:
		return containsTypeParam(x.Elem(), seen)
	case *types.Map:
		return containsTypeParam(x.Key(), seen) || containsTypeParam(x.Elem(), seen)
	case *types.Chan:
		return containsTypeParam(x.Elem(), seen)
	case *types.Struct:
		for i := 0; i < x.NumFields(); i++ {
			if containsTypeParam(x.Field(i).Type(), seen) {
				return true
			}
		}
	case *types.Signature:
		for _, tuple := range []*types.Tuple{x.Params(), x.Results()} {
			for i := 0; i < tuple.Len(); i++ {
				if containsTypeParam(tuple.At(i).Type(), seen) {
					return true
				}
			}
		}
	}
	return false
}

func render(pkg *packages.Package, p markedPackage) ([]byte, error) {
	r := &renderer{pkg: pkg.Types, used: map[string]bool{}}
	for _, name := range pkg.Types.Scope().Names() {
		r.used[name] = true
	}
	r.reflectName = r.fresh("_resetReflect")
	for _, name := range p.names {
		obj, ok := pkg.Types.Scope().Lookup(name).(*types.TypeName)
		if !ok {
			return nil, fmt.Errorf("missing type %s in %s", name, p.dir)
		}
		named, ok := obj.Type().(*types.Named)
		if !ok {
			return nil, fmt.Errorf("not a named type: %s", name)
		}
		st, ok := named.Underlying().(*types.Struct)
		if !ok {
			return nil, fmt.Errorf("not a struct: %s", name)
		}
		recv := r.fresh("_resetValue")
		fmt.Fprintf(&r.body, "func (%s *%s) Reset() {\n", recv, name)
		fmt.Fprintf(&r.body, "if !(%s) { return }\n", r.notNil(recv))
		for i := 0; i < st.NumFields(); i++ {
			field := st.Field(i)
			if field.Name() == "_" {
				continue
			}
			if containsTypeParam(field.Type(), map[types.Type]bool{}) {
				return nil, fmt.Errorf("type parameter in %s.%s", name, field.Name())
			}
			if err := r.emit(recv+"."+field.Name(), field.Type()); err != nil {
				return nil, fmt.Errorf("%s.%s: %w", name, field.Name(), err)
			}
		}
		r.body.WriteString("}\n")
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%spackage %s\n", generatedHeader, p.name)
	if r.usesReflect {
		fmt.Fprintf(&out, "import %s \"reflect\"\n", r.reflectName)
	}
	out.WriteString(r.body.String())
	return []byte(out.String()), nil
}

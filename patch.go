package breeze

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// edit is an insertion of text at a byte offset of a Go source file.
type edit struct {
	at   int
	text string
}

// applyEdits inserts each edit into src, then formats the result.
func applyEdits(src []byte, edits []edit) ([]byte, error) {
	slices.SortStableFunc(edits, func(a, b edit) int { return b.at - a.at })
	out := slices.Clone(src)
	for _, e := range edits {
		out = slices.Insert(out, e.at, []byte(e.text)...)
	}

	formatted, err := format.Source(out)
	if err != nil {
		return nil, fmt.Errorf("the updated file doesn't parse: %w", err)
	}

	return formatted, nil
}

func parseGo(src []byte) (*token.FileSet, *ast.File, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.ParseComments)

	return fset, file, err
}

// importEdit returns the edit that imports importPath under alias, or nil when
// the file already imports it. The import joins the file's group of
// non-standard imports when it has one.
func importEdit(fset *token.FileSet, file *ast.File, importPath, alias string) *edit {
	for _, spec := range file.Imports {
		if p, _ := strconv.Unquote(spec.Path.Value); p == importPath {
			return nil
		}
	}

	line := strconv.Quote(importPath)
	if alias != "" {
		line = alias + " " + line
	}

	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.IMPORT {
			continue
		}
		if !gen.Lparen.IsValid() {
			// A single import without parentheses: add a second declaration.
			return &edit{at: fset.Position(gen.End()).Offset, text: "\nimport " + line + "\n"}
		}
		for _, spec := range gen.Specs {
			imp := spec.(*ast.ImportSpec)
			p, _ := strconv.Unquote(imp.Path.Value)
			if strings.Contains(strings.SplitN(p, "/", 2)[0], ".") {
				start := imp.Pos()
				if imp.Name != nil {
					start = imp.Name.Pos()
				}

				return &edit{at: fset.Position(start).Offset, text: line + "\n\t"}
			}
		}

		return &edit{at: fset.Position(gen.Rparen).Offset, text: "\n" + line + "\n"}
	}

	return &edit{at: fset.Position(file.Name.End()).Offset, text: "\n\nimport " + line + "\n"}
}

// returnedLiteral finds the composite literal that the named function returns
// first.
func returnedLiteral(file *ast.File, function string) *ast.CompositeLit {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != function || fn.Body == nil {
			continue
		}

		var found *ast.CompositeLit
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if found != nil {
				return false
			}
			if ret, ok := n.(*ast.ReturnStmt); ok && len(ret.Results) > 0 {
				found, _ = ret.Results[0].(*ast.CompositeLit)

				return false
			}

			return true
		})

		return found
	}

	return nil
}

// keyed returns the value of the field or map key named key in lit.
func keyed(lit *ast.CompositeLit, key string) (ast.Expr, bool) {
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		switch k := kv.Key.(type) {
		case *ast.Ident:
			if k.Name == key {
				return kv.Value, true
			}
		case *ast.BasicLit:
			if s, _ := strconv.Unquote(k.Value); s == key || strings.HasPrefix(s, key+".") {
				return kv.Value, true
			}
		}
	}

	return nil, false
}

// appendElement returns the edit that adds text as the last element of lit.
func appendElement(fset *token.FileSet, src []byte, lit *ast.CompositeLit, text string) edit {
	at := fset.Position(lit.Rbrace).Offset
	if len(lit.Elts) == 0 {
		return edit{at: at, text: text}
	}

	last := fset.Position(lit.Elts[len(lit.Elts)-1].End()).Offset
	if fset.Position(lit.Lbrace).Line == fset.Position(lit.Rbrace).Line {
		return edit{at: last, text: ", " + text}
	}
	between := string(src[last:at])
	if strings.Contains(between, ",") {
		return edit{at: at, text: text + ",\n"}
	}

	return edit{at: last, text: ",\n" + text + ",\n"}
}

// userMethods are the methods Breeze's handlers need on the User model:
// MailAddress for password reset and verification emails, and
// auth.MustVerifyEmail's methods for email verification. New applications
// implement only auth.Authenticatable.
var userMethods = []struct{ name, text, imports string }{
	{"MailAddress", `
// MailAddress returns the address that password reset and email verification
// links are sent to.
func (u User) MailAddress() mail.Address {
	return mail.Address{Name: u.Name, Email: u.Email}
}
`, "go.laravel.com/mail"},
	{"HasVerifiedEmail", `
// HasVerifiedEmail reports whether the user verified their email address.
func (u User) HasVerifiedEmail() bool {
	return u.EmailVerifiedAt != nil
}
`, ""},
	{"EmailForVerification", `
// EmailForVerification returns the email address to verify.
func (u User) EmailForVerification() string {
	return u.Email
}
`, ""},
}

// addUserMethods gives the User model the userMethods it lacks.
func addUserMethods(src []byte) ([]byte, error) {
	fset, file, err := parseGo(src)
	if err != nil {
		return nil, err
	}

	have := map[string]bool{}
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv != nil {
			have[fn.Name.Name] = true
		}
	}

	var text strings.Builder
	var edits []edit
	for _, m := range userMethods {
		if have[m.name] {
			continue
		}
		text.WriteString(m.text)
		if m.imports != "" {
			if e := importEdit(fset, file, m.imports, ""); e != nil {
				edits = append(edits, *e)
			}
		}
	}
	if text.Len() == 0 {
		return src, nil
	}

	return applyEdits(src, append(edits, edit{at: len(src), text: text.String()}))
}

// addPackage lists Breeze in the application's packages, and, for the Inertia
// stacks, shares the logged-in user with every page as auth.user.
func addPackage(shareUser bool) func(src []byte) ([]byte, error) {
	return func(src []byte) ([]byte, error) {
		fset, file, err := parseGo(src)
		if err != nil {
			return nil, err
		}

		var edits []edit

		options := returnedLiteral(file, "Options")
		if options == nil {
			return nil, errors.New("the Options function doesn't return a laravel.Options literal")
		}
		if !bytes.Contains(src, []byte("breeze.New(")) {
			if packages, ok := keyed(options, "Packages"); ok {
				lit, ok := packages.(*ast.CompositeLit)
				if !ok {
					return nil, errors.New("add breeze.New() to Packages yourself: it isn't a slice literal")
				}
				edits = append(edits, appendElement(fset, src, lit, "breeze.New()"))
			} else {
				edits = append(edits, edit{
					at:   fset.Position(options.Lbrace).Offset + 1,
					text: "\nPackages: []laravel.Package{breeze.New()},\n",
				})
			}
			if e := importEdit(fset, file, ModulePath, "breeze"); e != nil {
				edits = append(edits, *e)
			}
		}

		if shareUser {
			share := returnedLiteral(file, "share")
			if share == nil {
				return nil, errors.New(`share "auth.user": models.CurrentUser(r) with your Inertia pages yourself: the share function is missing`)
			}
			if _, ok := keyed(share, "auth"); !ok {
				edits = append(edits, appendElement(fset, src, share, `"auth.user": models.CurrentUser(r)`))
				module, _ := modulePathFromImports(file)
				if e := importEdit(fset, file, module+"/models", ""); e != nil {
					edits = append(edits, *e)
				}
			}
		}

		if len(edits) == 0 {
			return src, nil
		}

		return applyEdits(src, edits)
	}
}

// modulePathFromImports guesses the application's module path from the
// import of its bootstrap's sibling packages, falling back to "app".
func modulePathFromImports(file *ast.File) (string, bool) {
	for _, spec := range file.Imports {
		p, _ := strconv.Unquote(spec.Path.Value)
		for _, pkg := range []string{"/models", "/routes", "/resources"} {
			if before, ok := strings.CutSuffix(p, pkg); ok {
				return before, true
			}
		}
	}

	return "app", false
}

// viteConfig updates vite.config.ts for a stack.
func viteConfig(stack string) func(src []byte) ([]byte, error) {
	return func(src []byte) ([]byte, error) {
		s := string(src)
		switch stack {
		case StackVue:
			s = strings.Replace(s, "import react from '@vitejs/plugin-react';", "import vue from '@vitejs/plugin-vue';", 1)
			s = strings.Replace(s, "react(),", `vue({
            template: {
                transformAssetUrls: {
                    base: null,
                    includeAbsolute: false,
                },
            },
        }),`, 1)
			s = strings.Replace(s, "'resources/js/app.tsx'", "'resources/js/app.ts'", 1)
		case StackHTML:
			if !strings.Contains(s, "resources/js/breeze.ts") {
				input := regexp.MustCompile(`input:\s*\[([^\]]*)\]`)
				loc := input.FindStringSubmatchIndex(s)
				if loc == nil {
					return nil, errors.New("add 'resources/js/breeze.ts' to the laravel plugin's input yourself")
				}
				items := strings.TrimRight(strings.TrimSpace(s[loc[2]:loc[3]]), ",")
				s = s[:loc[2]] + items + ", 'resources/js/breeze.ts'" + s[loc[3]:]
			}
		}

		return []byte(s), nil
	}
}

// npmPackages lists the packages each stack adds to and removes from
// package.json.
var npmPackages = map[string]struct {
	add, addDev map[string]string
	remove      []string
}{
	StackReact: {
		add:    map[string]string{"@headlessui/react": "^2.2.10"},
		addDev: map[string]string{"@tailwindcss/forms": "^0.5.11"},
	},
	StackVue: {
		add: map[string]string{
			"@inertiajs/vue3":    "^3.8.0",
			"@vitejs/plugin-vue": "^6.1.1",
			"vue":                "^3.5.47",
		},
		addDev: map[string]string{"@tailwindcss/forms": "^0.5.11"},
		remove: []string{
			"@inertiajs/react", "@types/react", "@types/react-dom",
			"@vitejs/plugin-react", "react", "react-dom",
		},
	},
	StackHTML: {
		add:    map[string]string{"alpinejs": "^3.17.6"},
		addDev: map[string]string{"@tailwindcss/forms": "^0.5.11", "@types/alpinejs": "^3.17.0"},
	},
}

func (in *installer) updatePackageJSON(stack string) error {
	name := in.path("package.json")
	src, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		in.opts.Log.Warn("package.json is missing, so it wasn't updated")

		return nil
	}
	if err != nil {
		return err
	}

	out, err := updatePackages(src, stack)
	if err != nil {
		return fmt.Errorf("updating package.json: %w", err)
	}

	return os.WriteFile(name, out, 0o644)
}

func updatePackages(src []byte, stack string) ([]byte, error) {
	doc, err := decodeOrdered(src)
	if err != nil {
		return nil, err
	}

	change := npmPackages[stack]
	for _, section := range []string{"dependencies", "devDependencies"} {
		deps := map[string]string{}
		if raw, ok := doc.values[section]; ok {
			if err := json.Unmarshal(raw, &deps); err != nil {
				return nil, fmt.Errorf("%s: %w", section, err)
			}
		}
		for _, name := range change.remove {
			delete(deps, name)
		}
		add := change.add
		if section == "devDependencies" {
			add = change.addDev
		}
		for name, version := range add {
			if _, ok := deps[name]; !ok {
				deps[name] = version
			}
		}

		// Encoding a map sorts its keys, as Breeze does.
		var raw bytes.Buffer
		enc := json.NewEncoder(&raw)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(deps); err != nil {
			return nil, err
		}
		doc.set(section, bytes.TrimSpace(raw.Bytes()))
	}

	return doc.encode()
}

// ordered is a JSON object that keeps its keys' order.
type ordered struct {
	keys   []string
	values map[string]json.RawMessage
}

func decodeOrdered(src []byte) (*ordered, error) {
	dec := json.NewDecoder(bytes.NewReader(src))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("package.json isn't a JSON object")
	}

	doc := &ordered{values: map[string]json.RawMessage{}}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := tok.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		doc.set(key, raw)
	}

	return doc, nil
}

func (o *ordered) set(key string, raw json.RawMessage) {
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = raw
}

func (o *ordered) encode() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("{\n")
	for i, key := range o.keys {
		name, _ := json.Marshal(key)
		var value bytes.Buffer
		if err := json.Indent(&value, o.values[key], "    ", "    "); err != nil {
			return nil, err
		}
		fmt.Fprintf(&buf, "    %s: %s", name, value.Bytes())
		if i < len(o.keys)-1 {
			buf.WriteByte(',')
		}
		buf.WriteByte('\n')
	}
	buf.WriteString("}\n")

	return buf.Bytes(), nil
}

package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// focusGo is CLI-only. Never expose source reads over the path-only MCP service.
func focusGo(path, symbols string, budget int) (string, error) {
	if !filepath.IsLocal(path) || filepath.Ext(path) != ".go" {
		return "", fmt.Errorf("use a relative .go path inside the working directory")
	}
	root, e := os.OpenRoot(".")
	if e != nil {
		return "", e
	}
	defer root.Close()
	f, e := root.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("regular Go source required")
	}
	src, e := io.ReadAll(io.LimitReader(f, 8<<20+1))
	if e != nil || len(src) > 8<<20 {
		return "", fmt.Errorf("cannot read source within 8 MiB")
	}
	fs := gotoken.NewFileSet()
	tree, e := parser.ParseFile(fs, path, src, 0)
	if e != nil {
		return "", e
	}
	seen := map[string]bool{}
	wanted := map[string]bool{}
	for _, s := range strings.Split(symbols, ",") {
		s = strings.TrimSpace(s)
		if !gotoken.IsIdentifier(s) {
			return "", fmt.Errorf("supply comma separated Go identifiers")
		}
		wanted[s] = true
	}
	var b bytes.Buffer
	for _, d := range tree.Decls {
		var names []string
		switch v := d.(type) {
		case *ast.FuncDecl:
			names = append(names, v.Name.Name)
		case *ast.GenDecl:
			for _, spec := range v.Specs {
				switch x := spec.(type) {
				case *ast.TypeSpec:
					names = append(names, x.Name.Name)
				case *ast.ValueSpec:
					for _, id := range x.Names {
						names = append(names, id.Name)
					}
				}
			}
		}
		match := false
		for _, name := range names {
			if seen[name] {
				return "", fmt.Errorf("ambiguous symbol %s", name)
			}
			if wanted[name] {
				seen[name] = true
				delete(wanted, name)
				match = true
			}
		}
		if match {
			start, end := fs.PositionFor(d.Pos(), false).Offset, fs.PositionFor(d.End(), false).Offset
			if end-start+1+b.Len() > budget {
				return "", fmt.Errorf("declarations exceed byte budget")
			}
			b.Write(src[start:end])
			b.WriteByte('\n')
		}
	}
	if len(wanted) > 0 {
		return "", fmt.Errorf("declaration missing: %s", symbols)
	}
	return b.String(), nil
}

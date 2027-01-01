package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func TestAppEventsContractMatchesFrontend(t *testing.T) {
	fset := token.NewFileSet()
	goPath := filepath.Join("pkg", "appevents", "events.go")
	file, err := parser.ParseFile(fset, goPath, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", goPath, err)
	}

	backendEvents := make(map[string]string)
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				val, unqErr := strconv.Unquote(lit.Value)
				if unqErr == nil && val != "" {
					backendEvents[val] = name.Name
				}
			}
		}
	}
	if len(backendEvents) == 0 {
		t.Fatal("parsed zero backend events from pkg/appevents/events.go")
	}

	tsPath := filepath.Join("frontend", "src", "lib", "wails", "events.ts")
	tsBytes, err := os.ReadFile(tsPath)
	if err != nil {
		t.Fatalf("read %s: %v", tsPath, err)
	}
	tsContent := string(tsBytes)
	startIdx := strings.Index(tsContent, "export interface AppEventMap {")
	if startIdx == -1 {
		t.Fatalf("could not find AppEventMap interface in %s", tsPath)
	}
	sub := tsContent[startIdx:]
	endIdx := strings.Index(sub, "\n}")
	if endIdx == -1 {
		t.Fatalf("could not find closing brace of AppEventMap in %s", tsPath)
	}
	block := sub[:endIdx]

	keyRe := regexp.MustCompile(`'([^']+)'\s*:`)
	matches := keyRe.FindAllStringSubmatch(block, -1)
	frontendEvents := make(map[string]struct{}, len(matches))
	for _, m := range matches {
		if len(m) >= 2 {
			frontendEvents[m[1]] = struct{}{}
		}
	}

	var missing []string
	for ev, constName := range backendEvents {
		if _, ok := frontendEvents[ev]; !ok {
			missing = append(missing, ev+" ("+constName+")")
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("backend events missing from frontend AppEventMap:\n  %s", strings.Join(missing, "\n  "))
	}
}

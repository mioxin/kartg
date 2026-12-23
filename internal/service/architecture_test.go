package service_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestStorageBoundaries проверяет производственный код без интеграционных тестов,
// которым нужны реальные реализации для подготовки SQLite.
func TestStorageBoundaries(t *testing.T) {
	const root = "github.com/mioxin/kartg/internal/"
	storage := []string{"database/sql", "gorm.io/", "github.com/mattn/go-sqlite3", root + "database", root + "repository"}
	sql := regexp.MustCompile(`(?i)^\s*(SELECT |INSERT INTO |UPDATE .+ SET |DELETE FROM |PRAGMA |CREATE TABLE )`)
	for dir, forbidden := range map[string][]string{
		".":                  storage,
		"../gateway":         append(storage, root+"service"),
		"../repository/gorm": {root + "service", root + "database", "gorm.io/driver/", "github.com/mattn/go-sqlite3"},
	} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("cannot inspect %s (%v)", dir, err)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range file.Imports {
				path, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				for _, prefix := range forbidden {
					if strings.HasPrefix(path, prefix) {
						t.Errorf("%s imports %s", name, path)
					}
				}
			}
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				value, _ := strconv.Unquote(lit.Value)
				if strings.Contains(strings.ToLower(value), "rowid") || (dir != "../repository/gorm" && sql.MatchString(value)) {
					t.Errorf("%s contains a storage-specific query", fset.Position(lit.Pos()))
				}
				return true
			})
		}
	}
}

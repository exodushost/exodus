package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestDetect(t *testing.T) {
	cases := []struct {
		env     map[string]string
		english bool
	}{
		{nil, true},
		{map[string]string{"LANG": "ru_RU.UTF-8"}, false},
		{map[string]string{"LANG": "en_US.UTF-8"}, true},
		{map[string]string{"LANG": "ru_RU.UTF-8", "LC_ALL": "C"}, true},
		{map[string]string{"LANG": "en_US.UTF-8", "EXODUS_LANG": "ru"}, false},
		{map[string]string{"LANG": "ru_RU.UTF-8", "EXODUS_LANG": "en"}, true},
	}
	none := func(string) string { return "" }
	if detect(none, func() string { return "ru-RU" }) || !detect(none, func() string { return "en-US" }) {
		t.Error("without variables the system language decides")
	}
	if !detect(func(k string) string { return map[string]string{"EXODUS_LANG": "en"}[k] }, func() string { return "ru-RU" }) {
		t.Error("a variable wins over the system language")
	}
	for _, c := range cases {
		if got := detect(func(k string) string { return c.env[k] }, func() string { return "" }); got != c.english {
			t.Errorf("%v: english = %v, want %v", c.env, got, c.english)
		}
	}
}

func TestPlural(t *testing.T) {
	defer Use(Tag())
	Use("ru")
	for n, want := range map[int64]string{1: "файл", 3: "файла", 5: "файлов", 11: "файлов", 21: "файл", 112: "файлов"} {
		if got := Plural(n, "файл", "файла", "файлов", "file", "files"); got != want {
			t.Errorf("ru %d: %s, want %s", n, got, want)
		}
	}
	Use("en")
	if Plural(1, "файл", "файла", "файлов", "file", "files") != "file" || Plural(21, "файл", "файла", "файлов", "file", "files") != "files" {
		t.Error("en plural")
	}
}

var cyrillic = regexp.MustCompile(`[а-яА-ЯёЁ]`)

// Russian text that is not a message: the answers "д" and "да" to a yes/no
// question, and the tier descriptions, which are stored as a pair of fields.
var ruOnly = map[string]bool{
	"д": true, "да": true,
	"общие vCPU, порт до 1 Гбит/с": true, "vCPU с повышенным приоритетом, порт до 10 Гбит/с": true,
	"выделенные физические ядра, порт до 10 Гбит/с": true,
}

// Every Russian string in the CLI must be the first argument of T, Error or
// Plural, next to its English text; otherwise English users see Russian.
func TestEveryRussianTextHasEnglish(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "testapi" || d.Name() == "dist") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		paired := map[*ast.BasicLit]bool{}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "i18n" {
				return true
			}
			// Which arguments are Russian: T(ru, en), Error(ru, en), Plural(n, ru, ru, ru, en, en).
			first, end := 0, 0
			switch sel.Sel.Name {
			case "T", "Error":
				end = 1
			case "Plural":
				first, end = 1, 4
			}
			for i, arg := range call.Args {
				lit, ok := arg.(*ast.BasicLit)
				if !ok {
					continue
				}
				if i >= first && i < end {
					paired[lit] = true
				} else if cyrillic.MatchString(lit.Value) {
					t.Errorf("%s: Russian text in the English argument: %s", fset.Position(lit.Pos()), lit.Value)
				}
			}
			return true
		})
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING || paired[lit] || !cyrillic.MatchString(lit.Value) {
				return true
			}
			if s, err := strconv.Unquote(lit.Value); err == nil && ruOnly[s] {
				return true
			}
			t.Errorf("%s: Russian text without an English pair: %s", fset.Position(lit.Pos()), lit.Value)
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

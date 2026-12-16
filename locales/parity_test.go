package locales

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Check every string, including the notes' order and matching conditions.
// Raw JSON fields and fact identifiers are shared by all languages.
func TestEnglishParity(t *testing.T) {
	ru, err := Load("ru")
	if err != nil {
		t.Fatal(err)
	}
	en, err := Load("en")
	if err != nil {
		t.Fatal(err)
	}
	placeholders := regexp.MustCompile(`\{[a-zA-Z0-9._]+\}`)
	fields := func(s string) []string { f := placeholders.FindAllString(s, -1); slices.Sort(f); return f }
	var compare func(string, reflect.Value, reflect.Value)
	compare = func(path string, a, b reflect.Value) {
		if !b.IsValid() {
			t.Errorf("%s missing", path)
			return
		}
		switch a.Kind() {
		case reflect.Struct:
			for i := range a.NumField() {
				k := a.Type().Field(i).Name
				if k != "Language" {
					compare(path+"."+k, a.Field(i), b.Field(i))
				}
			}
		case reflect.Map:
			if a.Len() != b.Len() {
				t.Errorf("%s key counts %d and %d", path, a.Len(), b.Len())
			}
			for _, k := range a.MapKeys() {
				compare(path+"."+k.String(), a.MapIndex(k), b.MapIndex(k))
			}
		case reflect.Slice:
			if a.Len() != b.Len() {
				t.Errorf("%s row counts differ", path)
				return
			}
			for i := range a.Len() {
				compare(fmt.Sprintf("%s[%d]", path, i), a.Index(i), b.Index(i))
			}
		case reflect.String:
			x, y := a.String(), b.String()
			if (x == "") != (y == "") || !slices.Equal(fields(x), fields(y)) {
				t.Errorf("%s: check missing text or placeholders %v vs %v", path, fields(x), fields(y))
			}
			if strings.HasSuffix(path, ".Fact") && x != y {
				t.Errorf("%s: note condition changed", path)
			}
			if strings.HasPrefix(x, "|") && strings.Count(x, "|") != strings.Count(y, "|") {
				t.Errorf("%s: table width differs", path)
			}
		case reflect.Bool:
			if a.Bool() != b.Bool() {
				t.Errorf("%s: note visibility differs", path)
			}
		default:
			t.Fatalf("unexpected type %v", a.Type())
		}
	}
	compare("locale", reflect.ValueOf(*ru), reflect.ValueOf(*en))
	for n, want := range map[int]string{0: "issues", 1: "issue", 2: "issues", 11: "issues", 21: "issues"} {
		if got := Plural(n, en.Health["problem_forms"]); got != want {
			t.Errorf("n=%d: %s", n, got)
		}
	}
	if ru.Decimal("2.5") != "2,5" || en.Decimal("2.5") != "2.5" {
		t.Fatal("decimal separator")
	}
	if got := en.Note(map[string]string{"http.class": "5xx", "http.status": "503"}, true); got != "The server returned error 503." {
		t.Fatal(got)
	}
}

package policy

// The published JSON Schema (docs/design/v3/04-grammar.md, "JSON Schema") is
// written by hand. These tests check it against the loader. It covers shape and
// enums only; the rules that relate fields, and glob and template syntax, stay
// with the loader.

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dills122/kyn/internal/conformance"
	"gopkg.in/yaml.v3"
)

const (
	schemaFile = "../../docs/site/schema/v3.json"
	schemaURL  = "https://dills122.github.io/kyn/schema/v3.json"
)

// jsonSchema is the schema with a validator for only the keywords it uses.
type jsonSchema struct{ root map[string]any }

// loadSchema reads the schema and fails on any keyword validate does not check,
// so that no part of the schema can go unchecked.
func loadSchema(t *testing.T) *jsonSchema {
	t.Helper()
	src, err := os.ReadFile(schemaFile)
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	s := &jsonSchema{}
	if err := json.Unmarshal(src, &s.root); err != nil {
		t.Fatalf("parse schema: %v", err)
	}
	s.checkKeywords(t, "#", s.root)
	return s
}

func (s *jsonSchema) checkKeywords(t *testing.T, at string, node any) {
	t.Helper()
	m, ok := node.(map[string]any)
	if !ok {
		t.Fatalf("%s: a subschema must be an object, not %T", at, node)
	}
	for key, val := range m {
		where := at + "/" + key
		switch key {
		case "$schema", "$id", "title", "description":
		case "definitions", "properties":
			subs, ok := val.(map[string]any)
			if !ok {
				t.Fatalf("%s: must be an object", where)
			}
			for name, sub := range subs {
				s.checkKeywords(t, where+"/"+name, sub)
			}
		case "items", "propertyNames":
			s.checkKeywords(t, where, val)
		case "additionalProperties":
			if val != false {
				s.checkKeywords(t, where, val)
			}
		case "anyOf":
			subs, ok := val.([]any)
			if !ok || len(subs) == 0 {
				t.Fatalf("%s: must be a non-empty array", where)
			}
			for i, sub := range subs {
				s.checkKeywords(t, fmt.Sprintf("%s/%d", where, i), sub)
			}
		case "$ref":
			ref, _ := val.(string)
			if s.definition(ref) == nil {
				t.Fatalf("%s: %q names no definition", where, ref)
			}
			// Draft 7 ignores the keywords beside a $ref.
			for other := range m {
				if other != "$ref" && other != "description" {
					t.Fatalf("%s: %q beside $ref would be ignored", at, other)
				}
			}
		case "type":
			switch val {
			case "object", "array", "string", "integer", "boolean":
			default:
				t.Fatalf("%s: the test does not check type %v", where, val)
			}
		case "pattern":
			p, _ := val.(string)
			if _, err := regexp.Compile(p); err != nil || p == "" {
				t.Fatalf("%s: bad pattern %v: %v", where, val, err)
			}
		case "minLength", "minItems", "minProperties":
			if _, ok := val.(float64); !ok {
				t.Fatalf("%s: must be a number", where)
			}
		case "enum", "required":
			if _, ok := val.([]any); !ok {
				t.Fatalf("%s: must be an array", where)
			}
		case "const":
		default:
			t.Fatalf("%s: the test does not check the keyword %q; add it to the validator", at, key)
		}
	}
}

func (s *jsonSchema) definition(ref string) map[string]any {
	name, ok := strings.CutPrefix(ref, "#/definitions/")
	defs, _ := s.root["definitions"].(map[string]any)
	def, _ := defs[name].(map[string]any)
	if !ok {
		return nil
	}
	return def
}

func (s *jsonSchema) validate(v any) error { return s.check("#", s.root, v) }

// check validates one value, with the meaning draft 7 gives each keyword: a
// keyword for one type says nothing about a value of another.
func (s *jsonSchema) check(at string, node map[string]any, v any) error {
	if ref, ok := node["$ref"].(string); ok {
		return s.check(at, s.definition(ref), v)
	}
	if want, ok := node["type"]; ok && !hasType(v, want.(string)) {
		return fmt.Errorf("%s: %v is not of type %s", at, v, want)
	}
	if want, ok := node["const"]; ok && !jsonEqual(v, want) {
		return fmt.Errorf("%s: %v is not %v", at, v, want)
	}
	if want, ok := node["enum"].([]any); ok && !slices.ContainsFunc(want, func(w any) bool { return jsonEqual(v, w) }) {
		return fmt.Errorf("%s: %v is not one of %v", at, v, want)
	}
	if subs, ok := node["anyOf"].([]any); ok && !slices.ContainsFunc(subs, func(sub any) bool {
		return s.check(at, sub.(map[string]any), v) == nil
	}) {
		return fmt.Errorf("%s: %v matches no alternative", at, v)
	}
	switch v := v.(type) {
	case string:
		if p, ok := node["pattern"].(string); ok && !regexp.MustCompile(p).MatchString(v) {
			return fmt.Errorf("%s: %q does not match %s", at, v, p)
		}
		if n, ok := node["minLength"].(float64); ok && utf8.RuneCountInString(v) < int(n) {
			return fmt.Errorf("%s: %q is too short", at, v)
		}
	case []any:
		if n, ok := node["minItems"].(float64); ok && len(v) < int(n) {
			return fmt.Errorf("%s: too few items", at)
		}
		if items, ok := node["items"].(map[string]any); ok {
			for i, item := range v {
				if err := s.check(fmt.Sprintf("%s/%d", at, i), items, item); err != nil {
					return err
				}
			}
		}
	case map[string]any:
		if n, ok := node["minProperties"].(float64); ok && len(v) < int(n) {
			return fmt.Errorf("%s: too few properties", at)
		}
		required, _ := node["required"].([]any)
		for _, name := range required {
			if _, ok := v[name.(string)]; !ok {
				return fmt.Errorf("%s: %s is required", at, name)
			}
		}
		props, _ := node["properties"].(map[string]any)
		for name, val := range v {
			if names, ok := node["propertyNames"].(map[string]any); ok {
				if err := s.check(at+" key", names, name); err != nil {
					return err
				}
			}
			sub, ok := props[name].(map[string]any)
			if !ok {
				if node["additionalProperties"] == false {
					return fmt.Errorf("%s: unknown property %q", at, name)
				}
				sub, ok = node["additionalProperties"].(map[string]any)
			}
			if ok {
				if err := s.check(at+"/"+name, sub, val); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// hasType follows JSON, where 3.0 is the integer 3.
func hasType(v any, want string) bool {
	switch want {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	}
	n, ok := number(v)
	return ok && n == math.Trunc(n)
}

func jsonEqual(a, b any) bool {
	if x, ok := number(a); ok {
		y, ok := number(b)
		return ok && x == y
	}
	return reflect.DeepEqual(a, b)
}

// yamlSchema validates a YAML file's value, as an editor does.
func (s *jsonSchema) yamlSchema(src []byte) error {
	var v any
	if err := yaml.Unmarshal(src, &v); err != nil {
		return fmt.Errorf("yaml: %w", err)
	}
	return s.validate(v)
}

func TestSchemaID(t *testing.T) {
	s := loadSchema(t)
	if s.root["$id"] != schemaURL {
		t.Errorf("$id = %v, want %s", s.root["$id"], schemaURL)
	}
	page, err := os.ReadFile("../../docs/site/config.md")
	if err != nil {
		t.Fatal(err)
	}
	// An editor given a wrong URL checks nothing and says little about it.
	for _, url := range regexp.MustCompile(`https://[^\s"'()]*\.json`).FindAllString(string(page), -1) {
		if url != schemaURL {
			t.Errorf("config.md names %s, want %s", url, schemaURL)
		}
	}
	if !strings.Contains(string(page), "$schema="+schemaURL) {
		t.Errorf("config.md does not show the schema comment for %s", schemaURL)
	}
}

// TestSchemaAcceptsValidConfigs: what the loader accepts, the schema accepts.
func TestSchemaAcceptsValidConfigs(t *testing.T) {
	s := loadSchema(t)
	configs := map[string][]byte{}
	addFiles := func(pattern string, want int) {
		t.Helper()
		paths, err := filepath.Glob(pattern)
		if err != nil || len(paths) < want {
			t.Fatalf("%s: found %v (%v), want at least %d", pattern, paths, err, want)
		}
		for _, p := range paths {
			src, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			configs[p] = src
		}
	}
	addFiles("../cli/presets/*.yaml", 4)
	addFiles("../../e2e/projects/*/kyn.config.yaml", 4)
	headlines := conformance.Headlines()
	if len(headlines) != 6 {
		t.Fatalf("%d headline cases, want 6", len(headlines))
	}
	for _, c := range headlines {
		configs["headline/"+c.Name] = c.Config
	}

	for name, src := range configs {
		if _, err := Parse("kyn.config.yaml", src); err != nil {
			t.Errorf("%s: the loader rejects it: %v", name, err)
		}
		if err := s.yamlSchema(src); err != nil {
			t.Errorf("%s: the schema rejects it: %v", name, err)
		}
	}
}

// Every case of the invalid corpus is in one of these three lists.
var (
	// Shape and enum errors: the schema rejects them too.
	schemaRejects = []string{
		"doc-bad-rule-id", "doc-rules-absent", "doc-rules-empty", "doc-rules-list",
		"doc-rules-null", "doc-rules-scalar", "doc-unknown-key", "doc-version-2",
		"doc-version-absent", "doc-version-string", "r1-unknown-field",
		"r2-match-absent", "r3-list-related", "r5-expect-absent",
		"r5-expect-missing", "r6-skipif-removed",
	}
	// Rules that relate fields, glob and template syntax, and checks made
	// against real paths: only the loader and the engine apply them.
	loaderOnly = []string{
		"r10-self", "r11-dotdot", "r2-bracket", "r2-capture-between-stars",
		"r2-repeated-alternative", "r3-coverage", "r3-repeated-variable", "r3-self",
		"r4-blank-in-braces", "r4-capture-without-related", "r4-unused-capture",
		"r4-v2-variable", "r5-contradiction", "r6-excluderelated-no-related",
		"r6-related-absent", "r6-skipif-absent-asserting", "r6-skipif-no-related",
		"r7-never-fails", "r7-never-passes", "r8-none-severity", "r8-none-silent",
		"r9-overlap",
	}
	// Errors no schema can state, because they are gone once the YAML is read:
	// JSON has one number for 3 and 3.0, and no mapping with a key twice (the
	// YAML parser reports that one itself).
	beyondSchema = map[string]string{
		"doc-version-float": "",
		"r1-duplicate-id":   "already defined",
	}
)

func TestSchemaInvalidCorpus(t *testing.T) {
	s := loadSchema(t)
	listed := map[string]int{}
	for _, name := range slices.Concat(schemaRejects, loaderOnly) {
		listed[name]++
	}
	for name := range beyondSchema {
		listed[name]++
	}
	for _, c := range conformance.Invalid() {
		if listed[c.Name] != 1 {
			t.Errorf("%s: list it once, in schemaRejects, loaderOnly or beyondSchema (listed %d times)", c.Name, listed[c.Name])
		}
		delete(listed, c.Name)
		err := s.yamlSchema(c.Config)
		parseError, beyond := beyondSchema[c.Name]
		switch {
		case slices.Contains(schemaRejects, c.Name):
			if err == nil {
				t.Errorf("%s: the schema accepts it", c.Name)
			} else if strings.HasPrefix(err.Error(), "yaml: ") {
				t.Errorf("%s: it does not reach the schema: %v", c.Name, err)
			}
		case beyond && parseError != "":
			if err == nil || !strings.Contains(err.Error(), parseError) {
				t.Errorf("%s: error = %v, want the YAML parser's %q", c.Name, err, parseError)
			}
		default:
			if err != nil {
				t.Errorf("%s: the schema rejects it: %v", c.Name, err)
			}
		}
	}
	for name := range listed {
		t.Errorf("%s: listed, but not in the corpus", name)
	}
}

// loaderWords is every string literal in the loader. Field names and enum
// values are matched as literals, so whatever the loader accepts is among them.
func loaderWords(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var words []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				word, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				words = append(words, word)
			}
			return true
		})
	}
	return words
}

// schemaWords is every property name and enum value in the schema.
func schemaWords(node any) []string {
	var words []string
	switch n := node.(type) {
	case []any:
		for _, sub := range n {
			words = append(words, schemaWords(sub)...)
		}
	case map[string]any:
		for key, val := range n {
			if props, ok := val.(map[string]any); ok && key == "properties" {
				for name := range props {
					words = append(words, name)
				}
			}
			if values, ok := val.([]any); ok && key == "enum" {
				for _, v := range values {
					words = append(words, fmt.Sprint(v))
				}
			}
			words = append(words, schemaWords(val)...)
		}
	}
	return words
}

type object = map[string]any

// verdicts reports whether the loader and the schema accept a document. The
// loader reads it as JSON, which is YAML with every string quoted.
func (s *jsonSchema) verdicts(t *testing.T, doc any) (loader, schema bool, loadErr error) {
	t.Helper()
	src, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	_, loadErr = Parse("kyn.config.yaml", src)
	var v any
	if err := json.Unmarshal(src, &v); err != nil {
		t.Fatal(err)
	}
	return loadErr == nil, s.validate(v) == nil, loadErr
}

// probeRule is a valid rule with the given fields set or replaced.
func probeRule(fields object) object {
	rule := object{"match": "a.go", "related": "b.md", "expect": "touched"}
	for k, v := range fields {
		rule[k] = v
	}
	return rule
}

func probeDoc(rule any) object {
	return object{"version": 3, "rules": object{"r": rule}}
}

// TestSchemaFieldsMatchLoader probes every top-level key and rule field the
// loader or the schema could know, one at a time.
func TestSchemaFieldsMatchLoader(t *testing.T) {
	s := loadSchema(t)
	words := slices.Concat(loaderWords(t), schemaWords(s.root), []string{"families", "groups", "name"})
	slices.Sort(words)
	words = slices.Compact(words)

	var top, fields []string
	for _, word := range words {
		doc := probeDoc(probeRule(nil))
		if _, known := doc[word]; !known {
			doc[word] = "x"
		}
		_, schema, err := s.verdicts(t, doc)
		loader := err == nil || !strings.Contains(err.Error(), "unknown top-level key")
		if loader {
			top = append(top, word)
		}
		if loader != schema {
			t.Errorf("top-level key %q: the loader knows it: %v; the schema accepts it: %v", word, loader, schema)
		}

		// A value the field accepts, so that the schema rejects only the name.
		rule := probeRule(nil)
		if _, known := rule[word]; !known {
			rule[word] = "x"
			switch word {
			case "exclude":
				rule[word] = "c.go"
			case "excludeRelated":
				rule[word] = true
			case "skipIf":
				rule[word] = "missing"
			case "changeType":
				rule[word] = "added"
			case "severity":
				rule[word] = "warn"
			}
		}
		_, schema, err = s.verdicts(t, probeDoc(rule))
		loader = err == nil || !strings.Contains(err.Error(), ruleFieldsText)
		if loader {
			fields = append(fields, word)
		}
		if loader != schema {
			t.Errorf("rule field %q: the loader knows it: %v; the schema accepts it: %v", word, loader, schema)
		}
	}
	if want := []string{"rules", "version"}; !slices.Equal(top, want) {
		t.Errorf("top-level keys = %v, want %v", top, want)
	}
	// The loader's own message lists the fields.
	_, list, _ := strings.Cut(ruleFieldsText, "the rule fields are ")
	want := strings.Split(list, ", ")
	slices.Sort(want)
	if !slices.Equal(fields, want) {
		t.Errorf("rule fields = %v, want %v", fields, want)
	}
}

// TestSchemaValuesMatchLoader probes every value of each enum field.
func TestSchemaValuesMatchLoader(t *testing.T) {
	s := loadSchema(t)
	words := slices.Concat(loaderWords(t), schemaWords(s.root),
		[]string{"deleted", "copied", "warning", "debug", "never", "Touched", "ERROR", ""})
	slices.Sort(words)
	words = slices.Compact(words)

	// The other fields a value needs, so that no rule relating fields rejects it.
	contexts := map[string][]object{
		"expect":     {{"message": "m"}},
		"changeType": {{}},
		"severity":   {{}},
		"skipIf":     {{"expect": "untouched"}, {"expect": "none", "message": "m"}},
	}
	for field, others := range contexts {
		accepted := 0
		for _, word := range words {
			var loader, schema bool
			for _, other := range others {
				rule := probeRule(other)
				rule[field] = word
				l, sc, _ := s.verdicts(t, probeDoc(rule))
				loader, schema = loader || l, schema || sc
			}
			if loader {
				accepted++
			}
			if loader != schema {
				t.Errorf("%s: value %q: the loader accepts it: %v; the schema: %v", field, word, loader, schema)
			}
		}
		if accepted < 2 {
			t.Errorf("%s: the loader accepted %d values; the probe is broken", field, accepted)
		}
	}
}

// TestSchemaShapesMatchLoader probes each field with each kind of value. The one
// difference is deliberate: the loader reads an unquoted number or boolean as a
// string (message: 42), and the schema asks for quotes.
func TestSchemaShapesMatchLoader(t *testing.T) {
	s := loadSchema(t)
	compare := func(name string, doc any) {
		t.Helper()
		loader, schema, err := s.verdicts(t, doc)
		if loader != schema {
			t.Errorf("%s: the loader accepts it: %v (%v); the schema: %v", name, loader, err, schema)
		}
	}

	samples := object{
		"match": "a.go", "exclude": "c.go", "excludeRelated": true, "related": "b.md",
		"expect": "touched", "skipIf": "missing", "changeType": "added",
		"severity": "warn", "message": "m", "why": "m", "flags": "f",
	}
	var readAsText []string // fields that show the difference
	for field, sample := range samples {
		values := []any{sample, []any{sample}, []any{sample, sample}, []any{}, []any{[]any{sample}},
			[]any{nil}, []any{""}, object{"k": sample}, "", nil}
		for _, v := range values {
			compare(fmt.Sprintf("%s: %#v", field, v), probeDoc(probeRule(object{field: v})))
		}
		for _, v := range []any{true, false, 42, 1.5, []any{42}, []any{true}} {
			if _, isBool := v.(bool); isBool && field == "excludeRelated" {
				compare(fmt.Sprintf("%s: %v", field, v), probeDoc(probeRule(object{field: v})))
				continue
			}
			loader, schema, _ := s.verdicts(t, probeDoc(probeRule(object{field: v})))
			if schema {
				t.Errorf("%s: %v: the schema accepts it", field, v)
			} else if loader {
				readAsText = append(readAsText, field)
			}
		}
	}
	slices.Sort(readAsText)
	readAsText = slices.Compact(readAsText)
	if want := []string{"exclude", "flags", "match", "message", "related", "why"}; !slices.Equal(readAsText, want) {
		t.Errorf("fields the loader reads an unquoted number or boolean in = %v, want %v", readAsText, want)
	}

	for _, v := range []any{3, 2, 4, 0, "3", true, nil, []any{3}, 3.5} {
		compare(fmt.Sprintf("version: %#v", v), object{"version": v, "rules": object{"r": probeRule(nil)}})
	}
	for _, v := range []any{object{}, nil, []any{}, []any{probeRule(nil)}, "x"} {
		compare(fmt.Sprintf("rules: %#v", v), object{"version": 3, "rules": v})
	}
	for _, v := range []any{object{}, nil, []any{}, "x"} {
		compare(fmt.Sprintf("rule: %#v", v), probeDoc(v))
	}
	for _, id := range []string{"a", "A.b_c-1", "9", "a..b", "-a", ".a", "_a", "my rule", "a/b", "a:b", "é", "a\n", ""} {
		compare(fmt.Sprintf("rule ID %q", id), object{"version": 3, "rules": object{id: probeRule(nil)}})
	}
}

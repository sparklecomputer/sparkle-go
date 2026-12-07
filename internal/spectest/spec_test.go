// Package spectest checks the SDK against the API's OpenAPI spec: every operation has a method, every
// request is valid, and every response field has somewhere to go. The mock responses are built from
// the spec's schemas. It is a module of its own so that the SDK's has no dependencies.
package spectest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

const sdkRoot = "../.."

type object = map[string]any

// spec is the OpenAPI document as plain JSON values.
type spec struct{ doc object }

type operation struct {
	id       string
	method   string
	path     string
	pathItem object
	object
}

func loadSpec(t *testing.T) *spec {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(sdkRoot, "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed any
	if err := yaml.Unmarshal(b, &parsed); err != nil {
		t.Fatal(err)
	}
	// Through JSON, for the number types the validator expects.
	asJSON, err := json.Marshal(parsed)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(string(asJSON)))
	if err != nil {
		t.Fatal(err)
	}
	return &spec{doc.(object)}
}

func (s *spec) operations() map[string]operation {
	ops := map[string]operation{}
	for path, item := range s.doc["paths"].(object) {
		for method, op := range item.(object) {
			if op, ok := op.(object); ok && op["operationId"] != nil {
				id := op["operationId"].(string)
				ops[id] = operation{id, strings.ToUpper(method), path, item.(object), op}
			}
		}
	}
	return ops
}

// resolve follows a schema's $ref.
func (s *spec) resolve(schema object) object {
	for {
		ref, ok := schema["$ref"].(string)
		if !ok {
			return schema
		}
		var at any = s.doc
		for key := range strings.SplitSeq(strings.TrimPrefix(ref, "#/"), "/") {
			at = at.(object)[key]
		}
		schema = at.(object)
	}
}

// validate checks a value against a schema of the document.
func (s *spec) validate(schema object, value any) error {
	// A resource of its own, so that an inline schema is checked like a named one.
	wrapped := object{"components": s.doc["components"], "allOf": []any{schema}}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.AssertFormat()
	if err := compiler.AddResource("schema.json", wrapped); err != nil {
		return err
	}
	compiled, err := compiler.Compile("schema.json")
	if err != nil {
		return err
	}
	return compiled.Validate(value)
}

// variants are the schemas a value may have instead of this one, and whether null is one of them.
func variants(schema object) (schemas []object, nullable bool) {
	for _, key := range []string{"anyOf", "oneOf"} {
		list, _ := schema[key].([]any)
		for _, v := range list {
			if v := v.(object); v["type"] == "null" {
				nullable = true
			} else {
				schemas = append(schemas, v)
			}
		}
	}
	if types, ok := schema["type"].([]any); ok {
		nullable = nullable || slices.Contains(types, any("null"))
	}
	return schemas, nullable
}

func schemaType(schema object) string {
	switch typ := schema["type"].(type) {
	case string:
		return typ
	case []any:
		for _, t := range typ {
			if t != "null" {
				return t.(string)
			}
		}
	}
	return ""
}

// example builds values from schemas. A full one sets every optional field and no null; the other
// leaves optional fields out and makes everything nullable null.
type example struct {
	spec *spec
	full bool
	n    int
}

// value gives each string its field's name and each number its own value, so that two fields of one
// type can't stand in for each other.
func (e *example) value(name string, schema object) any {
	options, nullable := variants(schema)
	if nullable && !e.full {
		return nil
	}
	if len(options) > 0 {
		return e.value(name, options[0])
	}
	schema = e.spec.resolve(schema)
	if options, _ := variants(schema); len(options) > 0 {
		return e.value(name, schema)
	}
	if enum, ok := schema["enum"].([]any); ok {
		return enum[0]
	}
	e.n++
	switch schemaType(schema) {
	case "object":
		return e.object(schema)
	case "array":
		if !e.full {
			return []any{}
		}
		return []any{e.value(name, schema["items"].(object))}
	case "integer":
		return json.Number(strconv.Itoa(e.n))
	case "number":
		return json.Number(fmt.Sprintf("%d.5", e.n))
	case "boolean":
		return e.full
	case "string":
		if schema["format"] == "date-time" {
			return fmt.Sprintf("2026-12-03T15:%02d:%02dZ", e.n/60%60, e.n%60)
		}
		return name
	}
	return "anything"
}

func (e *example) object(schema object) any {
	out := object{}
	required, _ := schema["required"].([]any)
	properties, _ := schema["properties"].(object)
	for _, name := range slices.Sorted(maps.Keys(properties)) {
		if e.full || slices.Contains(required, any(name)) {
			out[name] = e.value(name, properties[name].(object))
		}
	}
	if extra, ok := schema["additionalProperties"].(object); ok && e.full && properties == nil {
		out["key"] = e.value("value", extra)
	}
	return out
}

// api is a transport that answers as the spec says, and fails a request the spec doesn't allow.
type api struct {
	spec *spec
	full bool

	called   operation
	request  any
	response any
}

func (a *api) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := a.roundTrip(r)
	if err != nil {
		// A response the SDK doesn't retry, with the reason in its error.
		resp = respond(r, http.StatusTeapot, err.Error())
	}
	return resp, nil
}

func (a *api) roundTrip(r *http.Request) (*http.Response, error) {
	op, pathParams, err := a.match(r)
	if err != nil {
		return nil, err
	}
	a.called = op
	if err := a.checkParameters(r, pathParams); err != nil {
		return nil, err
	}
	if err := a.checkBody(r); err != nil {
		return nil, err
	}

	responses := op.object["responses"].(object)
	for _, code := range slices.Sorted(maps.Keys(responses)) {
		status, err := strconv.Atoi(code)
		if err != nil || status >= 300 {
			continue
		}
		content, ok := responses[code].(object)["content"].(object)
		if !ok {
			return respond(r, status, ""), nil
		}
		e := &example{spec: a.spec, full: a.full}
		if media, ok := content["application/json"].(object); ok {
			schema := media["schema"].(object)
			a.response = e.value("", schema)
			if err := a.spec.validate(schema, a.response); err != nil {
				return nil, fmt.Errorf("the example response is invalid: %w", err)
			}
			b, err := json.Marshal(a.response)
			return respond(r, status, string(b)), err
		}
		return a.stream(r, e, content["text/event-stream"].(object)["schema"].(object))
	}
	return nil, errors.New("the operation has no success response")
}

// stream sends one event of each type the stream can, conversation.ended last.
func (a *api) stream(r *http.Request, e *example, schema object) (*http.Response, error) {
	var events []any
	for _, v := range schema["items"].(object)["oneOf"].([]any) {
		events = append(events, e.value("", v.(object)["properties"].(object)["data"].(object)))
	}
	slices.SortStableFunc(events, func(x, y any) int {
		ended := func(v any) int {
			if v.(object)["type"] == "conversation.ended" {
				return 1
			}
			return 0
		}
		return ended(x) - ended(y)
	})
	var body strings.Builder
	for i, event := range events {
		b, err := json.Marshal(event)
		if err != nil {
			return nil, err
		}
		_, _ = fmt.Fprintf(&body, "id: %d-0\ndata: %s\n\n", i+1, b)
	}
	a.response = events
	return respond(r, http.StatusOK, body.String()), nil
}

func respond(r *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
}

// match finds the request's operation, preferring a literal path over a parameter.
func (a *api) match(r *http.Request) (operation, map[string]string, error) {
	base := a.spec.doc["servers"].([]any)[0].(object)["url"].(string)
	path, ok := strings.CutPrefix(r.URL.Scheme+"://"+r.URL.Host+r.URL.EscapedPath(), base)
	if !ok {
		return operation{}, nil, fmt.Errorf("%s is not under %s", r.URL, base)
	}
	segments := strings.Split(path, "/")
	var found operation
	var foundParams map[string]string
	for _, op := range a.spec.operations() {
		template := strings.Split(op.path, "/")
		if op.method != r.Method || len(template) != len(segments) {
			continue
		}
		params := map[string]string{}
		matches := true
		for i, segment := range template {
			if strings.HasPrefix(segment, "{") {
				value, err := url.PathUnescape(segments[i])
				matches = matches && err == nil && value != ""
				params[strings.Trim(segment, "{}")] = value
			} else {
				matches = matches && segment == segments[i]
			}
		}
		if matches && (foundParams == nil || len(params) < len(foundParams)) {
			found, foundParams = op, params
		}
	}
	if foundParams == nil {
		return operation{}, nil, fmt.Errorf("the spec has no %s %s", r.Method, path)
	}
	return found, foundParams, nil
}

func (a *api) checkParameters(r *http.Request, pathParams map[string]string) error {
	if r.Header.Get("X-API-Key") == "" {
		return errors.New("no X-API-Key")
	}
	query := r.URL.Query()
	declaredKey := false
	shared, _ := a.called.pathItem["parameters"].([]any)
	own, _ := a.called.object["parameters"].([]any)
	for _, p := range slices.Concat(shared, own) {
		param := a.spec.resolve(p.(object))
		name := param["name"].(string)
		var value string
		switch param["in"] {
		case "path":
			value = pathParams[name]
		case "query":
			value = query.Get(name)
			query.Del(name)
		case "header":
			value = r.Header.Get(name)
			declaredKey = declaredKey || name == "Idempotency-Key"
		}
		if value == "" {
			// A full request sends everything a call can; Last-Event-Id only resumes a stream.
			if param["required"] == true || param["in"] == "query" {
				return fmt.Errorf("no %s parameter %s", param["in"], name)
			}
			continue
		}
		schema := param["schema"].(object)
		var typed any = value
		if typ := schemaType(a.spec.resolve(schema)); typ == "integer" || typ == "boolean" {
			if err := json.Unmarshal([]byte(value), &typed); err != nil {
				return fmt.Errorf("parameter %s: %w", name, err)
			}
		}
		if err := a.spec.validate(schema, typed); err != nil {
			return fmt.Errorf("parameter %s: %w", name, err)
		}
	}
	if len(query) > 0 {
		return fmt.Errorf("query parameters the spec doesn't have: %v", query)
	}
	if !declaredKey && r.Header.Get("Idempotency-Key") != "" {
		return errors.New("an Idempotency-Key the operation doesn't take")
	}
	return nil
}

func (a *api) checkBody(r *http.Request) error {
	var sent []byte
	if r.Body != nil {
		var err error
		if sent, err = io.ReadAll(r.Body); err != nil {
			return err
		}
	}
	body, ok := a.called.object["requestBody"].(object)
	if !ok {
		if len(sent) > 0 {
			return fmt.Errorf("a body the operation doesn't take: %s", sent)
		}
		return nil
	}
	if got := r.Header.Get("Content-Type"); got != "application/json" {
		return fmt.Errorf("Content-Type %q", got)
	}
	value, err := jsonschema.UnmarshalJSON(strings.NewReader(string(sent)))
	if err != nil {
		return err
	}
	a.request = value
	schema := body["content"].(object)["application/json"].(object)["schema"].(object)
	return a.spec.validate(schema, value)
}

// missing lists the properties of a schema, at any depth, that a value leaves out.
func (s *spec) missing(at string, schema object, value any) []string {
	schema = s.resolve(schema)
	if options, _ := variants(schema); len(options) > 0 {
		schema = s.resolve(options[0])
	}
	var list []string
	switch value := value.(type) {
	case []any:
		if len(value) == 0 {
			return []string{at + "[]"}
		}
		return s.missing(at+"[]", schema["items"].(object), value[0])
	case object:
		properties, _ := schema["properties"].(object)
		for _, name := range slices.Sorted(maps.Keys(properties)) {
			if v, ok := value[name]; ok {
				list = append(list, s.missing(at+"."+name, properties[name].(object), v)...)
			} else {
				list = append(list, at+"."+name)
			}
		}
	}
	return list
}

// walk visits a schema and every schema in it, each named one once.
func (s *spec) walk(at string, schema object, seen map[string]bool, visit func(at string, schema object)) {
	if ref, ok := schema["$ref"].(string); ok {
		if seen[ref] {
			return
		}
		seen[ref] = true
		schema = s.resolve(schema)
	}
	visit(at, schema)
	options, _ := variants(schema)
	for _, option := range options {
		s.walk(at, option, seen, visit)
	}
	if items, ok := schema["items"].(object); ok {
		s.walk(at+"[]", items, seen, visit)
	}
	properties, _ := schema["properties"].(object)
	for name, property := range properties {
		s.walk(at+"."+name, property.(object), seen, visit)
	}
}

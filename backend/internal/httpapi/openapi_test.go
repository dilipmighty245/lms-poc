package httpapi

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type openAPIDoc struct {
	Root yaml.Node
}

func loadOpenAPI(t *testing.T) (*openAPIDoc, []byte) {
	t.Helper()
	path := filepath.Join("..", "..", "api", "openapi.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var d openAPIDoc
	if err := yaml.Unmarshal(b, &d.Root); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	if got := scalar(field(&d.Root, "openapi")); got != "3.0.3" {
		t.Fatalf("openapi = %q, want 3.0.3", got)
	}
	return &d, b
}

func entries(n *yaml.Node) map[string]*yaml.Node {
	out := map[string]*yaml.Node{}
	if n == nil {
		return out
	}
	if n.Kind == yaml.DocumentNode && len(n.Content) != 0 {
		return entries(n.Content[0])
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		out[n.Content[i].Value] = n.Content[i+1]
	}
	return out
}
func (d *openAPIDoc) paths() map[string]*yaml.Node { return entries(field(&d.Root, "paths")) }
func (d *openAPIDoc) schema(name string) *yaml.Node {
	return entries(field(field(&d.Root, "components"), "schemas"))[name]
}
func (d *openAPIDoc) response(name string) *yaml.Node {
	return entries(field(field(&d.Root, "components"), "responses"))[name]
}

func validateSchema(d *openAPIDoc, schema *yaml.Node, value any, path string) error {
	if all := field(schema, "allOf"); all != nil {
		for _, part := range all.Content {
			if err := validateSchema(d, part, value, path); err != nil {
				return err
			}
		}
		return nil
	}
	if ref := scalar(field(schema, "$ref")); ref != "" {
		parts := strings.Split(strings.TrimPrefix(ref, "#/components/schemas/"), "/")
		if !strings.HasPrefix(ref, "#/components/schemas/") || len(parts) != 1 || d.schema(parts[0]) == nil {
			return fmt.Errorf("%s unresolved schema %q", path, ref)
		}
		return validateSchema(d, d.schema(parts[0]), value, path)
	}
	if value == nil && scalar(field(schema, "nullable")) == "true" {
		return nil
	}
	typ := scalar(field(schema, "type"))
	switch typ {
	case "object":
		obj, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("%s expected object, got %T", path, value)
		}
		props := entries(field(schema, "properties"))
		for _, req := range field(schema, "required").Content {
			if _, ok := obj[req.Value]; !ok {
				return fmt.Errorf("%s missing required property %s", path, req.Value)
			}
		}
		for key, val := range obj {
			prop := props[key]
			if prop == nil {
				if scalar(field(schema, "additionalProperties")) == "false" {
					return fmt.Errorf("%s undeclared property %s", path, key)
				}
				continue
			}
			if err := validateSchema(d, prop, val, path+"."+key); err != nil {
				return err
			}
		}
	case "array":
		arr, ok := value.([]any)
		if !ok {
			return fmt.Errorf("%s expected array, got %T", path, value)
		}
		item := field(schema, "items")
		for i, v := range arr {
			if err := validateSchema(d, item, v, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case "string":
		if _, ok := value.(string); !ok {
			return fmt.Errorf("%s expected string, got %T", path, value)
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s expected boolean, got %T", path, value)
		}
	case "integer":
		if _, ok := value.(float64); !ok {
			return fmt.Errorf("%s expected integer, got %T", path, value)
		} else if value.(float64) != float64(int64(value.(float64))) {
			return fmt.Errorf("%s expected integer value", path)
		}
	case "number":
		if _, ok := value.(float64); !ok {
			return fmt.Errorf("%s expected number, got %T", path, value)
		}
	}
	if enum := field(schema, "enum"); enum != nil {
		found := false
		for _, candidate := range enum.Content {
			if fmt.Sprint(value) == scalar(candidate) {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("%s value %v is outside enum", path, value)
		}
	}
	return nil
}

func responseSchema(d *openAPIDoc, response *yaml.Node) *yaml.Node {
	if ref := scalar(field(response, "$ref")); strings.HasPrefix(ref, "#/components/responses/") {
		response = d.response(strings.TrimPrefix(ref, "#/components/responses/"))
	}
	return field(field(field(response, "content"), "application/json"), "schema")
}

func TestResponseSchemaValidator(t *testing.T) {
	d, _ := loadOpenAPI(t)
	var good any
	if err := json.Unmarshal([]byte(`{"accessToken":"token","expiresAt":"2026-12-27T00:00:00Z"}`), &good); err != nil {
		t.Fatal(err)
	}
	if err := validateSchema(d, d.schema("Session"), good, "session"); err != nil {
		t.Fatal(err)
	}
	var extra any
	_ = json.Unmarshal([]byte(`{"accessToken":"token","expiresAt":"2026-12-27T00:00:00Z","unexpected":true}`), &extra)
	if err := validateSchema(d, d.schema("Session"), extra, "session"); err == nil {
		t.Fatal("expected undeclared property rejection")
	}
}

func TestErrorResponseRefValidatesRequiredBody(t *testing.T) {
	d, _ := loadOpenAPI(t)
	var response yaml.Node
	if err := yaml.Unmarshal([]byte("$ref: '#/components/responses/Error'\n"), &response); err != nil {
		t.Fatal(err)
	}
	schema := responseSchema(d, &response)
	var body any
	if err := json.Unmarshal([]byte(`{"message":"missing required error"}`), &body); err != nil {
		t.Fatal(err)
	}
	if err := validateSchema(d, schema, body, "error response"); err == nil {
		t.Fatal("expected missing required error property to fail validation")
	}
}

func scalar(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	if n.Kind == yaml.DocumentNode && len(n.Content) != 0 {
		return scalar(n.Content[0])
	}
	return n.Value
}
func field(n *yaml.Node, name string) *yaml.Node {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.DocumentNode && len(n.Content) != 0 {
		return field(n.Content[0], name)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == name {
			return n.Content[i+1]
		}
	}
	return nil
}
func routeKey(method, path string) string { return strings.ToUpper(method) + " " + path }
func specPath(pattern string) string {
	return regexp.MustCompile(`\{([^}]+)\}`).ReplaceAllString(pattern, "{$1}")
}
func specPermission(policy string) string {
	switch policy {
	case Public:
		return "public"
	case Authenticated:
		return "authenticated"
	default:
		return policy
	}
}

func TestRegistrySpecBidirectional(t *testing.T) {
	d, _ := loadOpenAPI(t)
	s := New(nil, nil, nil, Config{})
	want := map[string]RouteInfo{}
	for _, r := range s.Routes() {
		want[routeKey(r.Method, r.Pattern)] = r
	}
	seen := map[string]bool{}
	for path, item := range d.paths() {
		for method, op := range entries(item) {
			key := routeKey(method, specPath(path))
			r, ok := want[key]
			if !ok {
				t.Errorf("spec operation has no registry route: %s", key)
				continue
			}
			seen[key] = true
			action := r.Audit.Action
			if r.Audit.NoAudit {
				action = "none"
			}
			if got := scalar(field(op, "x-permission")); got != specPermission(r.Policy) {
				t.Errorf("%s x-permission=%q registry=%q", key, got, specPermission(r.Policy))
			}
			if got := scalar(field(op, "x-audit")); got != action {
				t.Errorf("%s x-audit=%q registry=%q", key, got, action)
			}
		}
	}
	for key := range want {
		if !seen[key] {
			t.Errorf("registry route missing from spec: %s", key)
		}
	}
}

func TestOpenAPISelfCheck(t *testing.T) {
	d, _ := loadOpenAPI(t)
	ids := map[string]string{}
	var checkRefs func(*yaml.Node)
	checkRefs = func(n *yaml.Node) {
		if n == nil {
			return
		}
		if n.Kind == yaml.DocumentNode {
			for _, c := range n.Content {
				checkRefs(c)
			}
			return
		}
		if n.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(n.Content); i += 2 {
				k, v := n.Content[i].Value, n.Content[i+1]
				if k == "$ref" {
					ref := scalar(v)
					if !strings.HasPrefix(ref, "#/components/") {
						t.Errorf("unsupported ref %q", ref)
						continue
					}
					parts := strings.Split(strings.TrimPrefix(ref, "#/components/"), "/")
					if len(parts) != 2 || (parts[0] != "schemas" && parts[0] != "responses") {
						t.Errorf("unresolved ref %q", ref)
						continue
					}
					if parts[0] == "schemas" && d.schema(parts[1]) == nil || parts[0] == "responses" && d.response(parts[1]) == nil {
						t.Errorf("unresolved ref %q", ref)
					}
				}
				checkRefs(v)
			}
		} else {
			for _, c := range n.Content {
				checkRefs(c)
			}
		}
	}
	var root yaml.Node
	if err := yaml.Unmarshal(mustReadSpec(t), &root); err != nil {
		t.Fatal(err)
	}
	checkRefs(&root)
	for path, item := range d.paths() {
		for method, op := range entries(item) {
			id := scalar(field(op, "operationId"))
			if id == "" || ids[id] != "" {
				t.Errorf("%s %s has missing or duplicate operationId %q", method, path, id)
			}
			ids[id] = path
			responses := field(op, "responses")
			has2xx := false
			for i := 0; responses != nil && i+1 < len(responses.Content); i += 2 {
				code, body := responses.Content[i].Value, responses.Content[i+1]
				if strings.HasPrefix(code, "2") {
					has2xx = true
				}
				if strings.HasPrefix(code, "4") || strings.HasPrefix(code, "5") {
					ref := field(body, "$ref")
					if scalar(ref) != "#/components/responses/Error" {
						t.Errorf("%s %s %s must use Error response", method, path, code)
					}
				}
			}
			if !has2xx {
				t.Errorf("%s %s has no 2xx response", method, path)
			}
		}
	}
}

func mustReadSpec(t *testing.T) []byte { t.Helper(); _, b := loadOpenAPI(t); return b }

func TestOpenAPIReadable(t *testing.T) {
	d, _ := loadOpenAPI(t)
	if len(d.paths()) == 0 {
		t.Fatal("no paths")
	}
}

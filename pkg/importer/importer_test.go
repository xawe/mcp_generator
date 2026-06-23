package importer

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"mcp_generator/pkg/config"

	"gopkg.in/yaml.v3"
)

func TestIsURL(t *testing.T) {
	tests := []struct {
		input    string
		expected bool
	}{
		{"http://example.com", true},
		{"https://example.com/api", true},
		{"ftp://example.com", false},
		{"/path/to/file.json", false},
		{"relative/path.yaml", false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.input, func(t *testing.T) {
			result := isURL(tc.input)
			if result != tc.expected {
				t.Errorf("isURL(%q) = %v; want %v", tc.input, result, tc.expected)
			}
		})
	}
}

func TestParseSelection(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		max       int
		expected  []int
		expectErr bool
	}{
		{"all", "all", 5, []int{1, 2, 3, 4, 5}, false},
		{"none", "none", 5, []int{}, false},
		{"simple list", "1,3,5", 5, []int{1, 3, 5}, false},
		{"range", "1-3,5", 5, []int{1, 2, 3, 5}, false},
		{"range reversed", "3-1,5", 5, []int{1, 2, 3, 5}, false},
		{"empty input", "", 5, nil, true},
		{"whitespace list", " 1 , 3 , 5 ", 5, []int{1, 3, 5}, false},
		{"out of bounds", "1,6", 5, nil, true},
		{"invalid format", "abc", 5, nil, true},
		{"invalid range format", "1-2-3", 5, nil, true},
		{"invalid range number", "1-a", 5, nil, true},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			result, err := parseSelection(tc.input, tc.max)
			if (err != nil) != tc.expectErr {
				t.Fatalf("parseSelection(%q, %d) unexpected error status: %v", tc.input, tc.max, err)
			}
			if !tc.expectErr {
				if !reflect.DeepEqual(result, tc.expected) {
					t.Errorf("parseSelection(%q, %d) = %v; want %v", tc.input, tc.max, result, tc.expected)
				}
			}
		})
	}
}

func TestParseEndpoints(t *testing.T) {
	spec := []byte(`
swagger: "2.0"
paths:
  /users:
    get:
      summary: "List users"
    post:
      description: "Create user"
  /users/{id}:
    parameters:
      - name: id
        in: path
        required: true
        type: string
    get:
      summary: "Get user"
`)

	endpoints, err := parseEndpoints(spec)
	if err != nil {
		t.Fatalf("parseEndpoints failed: %v", err)
	}

	expected := []Endpoint{
		{Path: "/users", Method: "GET", Description: "List users"},
		{Path: "/users", Method: "POST", Description: "Create user"},
		{Path: "/users/{id}", Method: "GET", Description: "Get user"},
	}

	if len(endpoints) != len(expected) {
		t.Fatalf("got %d endpoints, want %d", len(endpoints), len(expected))
	}

	for i, ep := range endpoints {
		if ep.Path != expected[i].Path || ep.Method != expected[i].Method || ep.Description != expected[i].Description {
			t.Errorf("endpoint[%d] = %+v; want %+v", i, ep, expected[i])
		}
	}
}

func TestUpdateYAMLConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	// 1. Write initial config
	initialConfig := []byte(`
server:
  name: "test-server"
  version: "0.1.0"
`)
	if err := os.WriteFile(configPath, initialConfig, 0644); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}

	// 2. Add API
	selectedEndpoints := []Endpoint{
		{Path: "/pets", Method: "GET", Description: "List pets"},
		{Path: "/pets", Method: "POST", Description: "Create pet"},
	}

	imp := NewImporter(os.Stdin, os.Stdout)
	err := imp.updateYAMLConfig(configPath, "petstore", "https://petstore.swagger.io/v2/swagger.json", selectedEndpoints)
	if err != nil {
		t.Fatalf("updateYAMLConfig failed: %v", err)
	}

	// Read and verify updated config
	updatedBytes, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to read updated config: %v", err)
	}

	var cfg config.Config
	if err := yaml.Unmarshal(updatedBytes, &cfg); err != nil {
		t.Fatalf("failed to parse updated config: %v", err)
	}

	if len(cfg.APIs) != 1 {
		t.Fatalf("expected 1 API config, got %d", len(cfg.APIs))
	}

	api := cfg.APIs[0]
	if api.Name != "petstore" || api.SwaggerURL != "https://petstore.swagger.io/v2/swagger.json" {
		t.Errorf("unexpected API name/URL: %+v", api)
	}

	methods, ok := api.IncludePaths["/pets"]
	if !ok {
		t.Fatalf("missing '/pets' path in include_paths")
	}

	sort.Strings(methods)
	expectedMethods := []string{"get", "post"}
	if !reflect.DeepEqual(methods, expectedMethods) {
		t.Errorf("include_paths methods = %v; want %v", methods, expectedMethods)
	}

	// 3. Update existing API
	updatedEndpoints := []Endpoint{
		{Path: "/pets", Method: "GET", Description: "List pets"},
		{Path: "/pets/{id}", Method: "GET", Description: "Get pet"},
	}

	err = imp.updateYAMLConfig(configPath, "petstore", "https://petstore.swagger.io/v2/swagger.json", updatedEndpoints)
	if err != nil {
		t.Fatalf("updating existing config failed: %v", err)
	}

	// Read and verify again
	updatedBytes, err = os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to read updated config: %v", err)
	}

	if err := yaml.Unmarshal(updatedBytes, &cfg); err != nil {
		t.Fatalf("failed to parse updated config: %v", err)
	}

	if len(cfg.APIs) != 1 {
		t.Fatalf("expected 1 API config, got %d", len(cfg.APIs))
	}

	api = cfg.APIs[0]
	if len(api.IncludePaths) != 2 {
		t.Errorf("expected 2 paths in include_paths, got %d", len(api.IncludePaths))
	}
}

func TestResolveSwaggerSpecLocal(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "local_spec.json")
	content := []byte(`{"swagger": "2.0"}`)
	if err := os.WriteFile(filePath, content, 0644); err != nil {
		t.Fatalf("failed to write test spec file: %v", err)
	}

	imp := NewImporter(os.Stdin, os.Stdout)
	bytes, resolved, err := imp.resolveSwaggerSpec(filePath)
	if err != nil {
		t.Fatalf("resolveSwaggerSpec failed: %v", err)
	}
	if resolved != filePath {
		t.Errorf("expected resolved path %q, got %q", filePath, resolved)
	}
	if string(bytes) != string(content) {
		t.Errorf("expected content %q, got %q", string(content), string(bytes))
	}

	// Non-existent file error case
	_, _, err = imp.resolveSwaggerSpec(filepath.Join(tmpDir, "non_existent.json"))
	if err == nil {
		t.Error("expected error for non-existent file, got nil")
	}
}

func TestResolveSwaggerSpecURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/swagger.json" {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"swagger": "2.0"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	imp := NewImporter(os.Stdin, os.Stdout)
	bytes, resolved, err := imp.resolveSwaggerSpec(server.URL)
	if err != nil {
		t.Fatalf("resolveSwaggerSpec URL failed: %v", err)
	}
	expectedResolved := server.URL + "/swagger.json"
	if resolved != expectedResolved {
		t.Errorf("expected resolved URL %q, got %q", expectedResolved, resolved)
	}
	if !strings.Contains(string(bytes), "swagger") {
		t.Errorf("unexpected content: %s", string(bytes))
	}

	// Try with an invalid URL/unreachable
	_, _, err = imp.resolveSwaggerSpec("http://localhost:9999/does-not-exist")
	if err == nil {
		t.Error("expected error for unreachable URL, got nil")
	}
}

func TestRunSwaggerImporter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{
			"swagger": "2.0",
			"paths": {
				"/pets": {
					"get": {
						"summary": "List pets"
					}
				}
			}
		}`))
	}))
	defer server.Close()

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	initialConfig := []byte(`
server:
  name: "test-server"
  version: "0.1.0"
`)
	if err := os.WriteFile(configPath, initialConfig, 0644); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}

	in := strings.NewReader("all\ntestapi\n")
	var out bytes.Buffer

	imp := NewImporter(in, &out)
	err := imp.RunSwaggerImporter(configPath, server.URL)
	if err != nil {
		t.Fatalf("RunSwaggerImporter failed: %v", err)
	}

	configBytes, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to read updated config: %v", err)
	}

	var cfg config.Config
	if err := yaml.Unmarshal(configBytes, &cfg); err != nil {
		t.Fatalf("failed to unmarshal updated config: %v", err)
	}

	if len(cfg.APIs) != 1 {
		t.Fatalf("expected 1 API config, got %d", len(cfg.APIs))
	}
	api := cfg.APIs[0]
	if api.Name != "testapi" {
		t.Errorf("expected api name 'testapi', got %q", api.Name)
	}
}

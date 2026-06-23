package generator

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"mcp_generator/pkg/config"
)

func TestMapSwaggerTypeToGo(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"integer", "integer"},
		{"number", "number"},
		{"boolean", "boolean"},
		{"array", "array"},
		{"object", "object"},
		{"string", "string"},
		{"xyz", "string"},
	}

	for _, tc := range tests {
		result := mapSwaggerTypeToGo(tc.input)
		if result != tc.expected {
			t.Errorf("mapSwaggerTypeToGo(%q) = %q; want %q", tc.input, result, tc.expected)
		}
	}
}

func TestMapToGoTypeMethod(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"integer", "Integer"},
		{"number", "Number"},
		{"boolean", "Boolean"},
		{"array", "Array"},
		{"object", "Object"},
		{"string", "String"},
		{"xyz", "String"},
	}

	for _, tc := range tests {
		result := mapToGoTypeMethod(tc.input)
		if result != tc.expected {
			t.Errorf("mapToGoTypeMethod(%q) = %q; want %q", tc.input, result, tc.expected)
		}
	}
}

func TestCleanToolName(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"hello-world", "hello_world"},
		{"hello.world", "hello_world"},
		{"hello world", "hello_world"},
		{"123hello", "_123hello"},
		{"hello_world_123", "hello_world_123"},
		{"hello@#$world", "helloworld"},
		{"@123", "_123"},
	}

	for _, tc := range tests {
		result := config.CleanToolName(tc.input)
		if result != tc.expected {
			t.Errorf("config.CleanToolName(%q) = %q; want %q", tc.input, result, tc.expected)
		}
	}
}

func TestResolveVal(t *testing.T) {
	g := NewGenerator("", "")
	doc := map[string]interface{}{
		"definitions": map[string]interface{}{
			"Pet": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type": "string",
					},
				},
			},
		},
	}

	// Case 1: Simple value without ref
	val1 := map[string]interface{}{"type": "string"}
	res1 := g.resolveVal(doc, val1)
	if !reflect.DeepEqual(res1, val1) {
		t.Errorf("resolveVal simple value mismatch")
	}

	// Case 2: Value with ref
	val2 := map[string]interface{}{"$ref": "#/definitions/Pet"}
	res2 := g.resolveVal(doc, val2)
	expected2 := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"name": map[string]interface{}{
				"type": "string",
			},
		},
	}
	if !reflect.DeepEqual(res2, expected2) {
		t.Errorf("resolveVal ref mismatch: got %+v, want %+v", res2, expected2)
	}

	// Case 3: Circular Reference detection
	// User has a circular reference to itself or another entity.
	// For instance: Pet has Owner, Owner has Pet.
	// Let's verify that resolveVal doesn't stack overflow.
	docCircular := map[string]interface{}{
		"definitions": map[string]interface{}{
			"Pet": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"owner": map[string]interface{}{
						"$ref": "#/definitions/Owner",
					},
				},
			},
			"Owner": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"pet": map[string]interface{}{
						"$ref": "#/definitions/Pet",
					},
				},
			},
		},
	}

	// This should resolve the top-level ref and return a struct that keeps the circular ref intact,
	// without throwing stack overflow.
	valCircular := map[string]interface{}{"$ref": "#/definitions/Pet"}
	// We want to verify it completes and does not panic
	resCircular := g.resolveVal(docCircular, valCircular)
	if resCircular == nil {
		t.Errorf("resolveVal circular ref returned nil")
	}
}

func TestParseSwagger(t *testing.T) {
	tmpDir := t.TempDir()
	swaggerPath := filepath.Join(tmpDir, "swagger.yaml")

	swaggerContent := []byte(`
swagger: "2.0"
host: "petstore.swagger.io"
basePath: "/v2"
schemes:
  - "https"
paths:
  /pet/{petId}:
    get:
      summary: "Get pet by ID"
      operationId: "getPetById"
      parameters:
        - name: "petId"
          in: "path"
          required: true
          type: "integer"
    post:
      summary: "Update pet"
      operationId: "updatePet"
      parameters:
        - name: "body"
          in: "body"
          required: true
          schema:
            $ref: "#/definitions/Pet"
definitions:
  Pet:
    type: "object"
    required:
      - "name"
    properties:
      id:
        type: "integer"
      name:
        type: "string"
`)

	if err := os.WriteFile(swaggerPath, swaggerContent, 0644); err != nil {
		t.Fatalf("failed to write swagger file: %v", err)
	}

	g := NewGenerator("", "")
	apiConf := config.APIConfig{
		Name:       "petstore",
		SwaggerURL: swaggerPath,
	}

	apiData, err := g.parseSwagger(apiConf)
	if err != nil {
		t.Fatalf("parseSwagger failed: %v", err)
	}

	if apiData.Name != "petstore" {
		t.Errorf("expected API name 'petstore', got %q", apiData.Name)
	}

	if len(apiData.Tools) != 2 {
		t.Fatalf("expected 2 tools, got %d", len(apiData.Tools))
	}

	// Test first tool: getPetById
	var tool1 APIToolTemplateData
	for _, tool := range apiData.Tools {
		if tool.ToolName == "getPetById" {
			tool1 = tool
			break
		}
	}
	if tool1.ToolName == "" {
		t.Fatalf("getPetById tool not found")
	}

	if tool1.BaseURL != "https://petstore.swagger.io/v2" {
		t.Errorf("expected BaseURL 'https://petstore.swagger.io/v2', got %q", tool1.BaseURL)
	}
	if tool1.Path != "/pet/{petId}" || tool1.Method != "GET" {
		t.Errorf("unexpected path/method: %s %s", tool1.Method, tool1.Path)
	}
	if len(tool1.PathParams) != 1 || tool1.PathParams[0].Name != "petId" || tool1.PathParams[0].Type != "integer" {
		t.Errorf("unexpected path params: %+v", tool1.PathParams)
	}

	// Test second tool: updatePet with body params
	var tool2 APIToolTemplateData
	for _, tool := range apiData.Tools {
		if tool.ToolName == "updatePet" {
			tool2 = tool
			break
		}
	}
	if tool2.ToolName == "" {
		t.Fatalf("updatePet tool not found")
	}
	if !tool2.HasBody {
		t.Errorf("expected HasBody to be true")
	}
	if len(tool2.BodyParams) != 2 {
		t.Fatalf("expected 2 body parameters, got %d", len(tool2.BodyParams))
	}

	var hasName, hasID bool
	for _, bp := range tool2.BodyParams {
		if bp.Name == "name" {
			hasName = true
			if bp.Type != "string" || !bp.Required {
				t.Errorf("unexpected 'name' body parameter properties: %+v", bp)
			}
		} else if bp.Name == "id" {
			hasID = true
			if bp.Type != "integer" || bp.Required {
				t.Errorf("unexpected 'id' body parameter properties: %+v", bp)
			}
		}
	}
	if !hasName || !hasID {
		t.Errorf("missing name or id body parameter")
	}
}

func TestGenerate(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")
	outputDir := filepath.Join(tmpDir, "output")
	swaggerPath := filepath.Join(tmpDir, "swagger.json")

	// 1. Create a dummy swagger file
	swaggerContent := []byte(`{
		"swagger": "2.0",
		"host": "localhost",
		"paths": {
			"/info": {
				"get": {
					"operationId": "getInfo",
					"responses": {
						"200": { "description": "OK" }
					}
				}
			}
		}
	}`)
	if err := os.WriteFile(swaggerPath, swaggerContent, 0644); err != nil {
		t.Fatalf("failed to write swagger file: %v", err)
	}

	// 2. Create config YAML
	configContent := []byte(fmt.Sprintf(`
server:
  name: "my-generated-mcp-server"
  version: "1.2.3"
  description: "A cool description"
database:
  dsn: "root:password@tcp(localhost:3306)/mydb"
  queries:
    - name: "find_user"
      description: "Find a user"
      sql: "SELECT id, name FROM users WHERE id = ?"
      params:
        - name: "id"
          type: "integer"
          description: "User ID"
          required: true
apis:
  - name: "local_api"
    swagger_url: %q
`, swaggerPath))

	if err := os.WriteFile(configPath, configContent, 0644); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	// 3. Generate
	gen := NewGenerator(configPath, outputDir)
	if err := gen.Generate(); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	// 4. Verify generated files exist
	expectedFiles := []string{
		"go.mod",
		"main.go",
		"db.go",
		"db_test.go",
		"api.go",
		"api_test.go",
		"README.md",
	}

	for _, f := range expectedFiles {
		p := filepath.Join(outputDir, f)
		info, err := os.Stat(p)
		if err != nil {
			t.Errorf("expected file %s does not exist: %v", f, err)
			continue
		}
		if info.IsDir() {
			t.Errorf("expected file %s is a directory", f)
		}

		content, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("failed to read generated file %s: %v", f, err)
			continue
		}

		contentStr := string(content)
		switch f {
		case "go.mod":
			if !strings.Contains(contentStr, "module my-generated-mcp-server") {
				t.Errorf("go.mod missing correct module name: %s", contentStr)
			}
		case "main.go":
			if !strings.Contains(contentStr, `initDB(dsn)`) || !strings.Contains(contentStr, `dsn = "root:password@tcp(localhost:3306)/mydb"`) {
				t.Errorf("main.go missing database initialization: %s", contentStr)
			}
			if !strings.Contains(contentStr, "registerDBTools(s, db)") {
				t.Errorf("main.go missing db tool registration: %s", contentStr)
			}
			if !strings.Contains(contentStr, "registerAPITools(s)") {
				t.Errorf("main.go missing API tool registration: %s", contentStr)
			}
		case "db.go":
			if !strings.Contains(contentStr, `mcp.NewTool("find_user"`) {
				t.Errorf("db.go missing find_user tool definition: %s", contentStr)
			}
			if !strings.Contains(contentStr, `mcp.WithInteger("id"`) {
				t.Errorf("db.go missing parameter definition: %s", contentStr)
			}
		case "db_test.go":
			if !strings.Contains(contentStr, "func TestRegisterDBTools") {
				t.Errorf("db_test.go missing TestRegisterDBTools function: %s", contentStr)
			}
			if !strings.Contains(contentStr, `"find_user": true`) {
				t.Errorf("db_test.go missing find_user tool check: %s", contentStr)
			}
		case "api.go":
			if !strings.Contains(contentStr, `func registerAPITools`) {
				t.Errorf("api.go missing registerAPITools: %s", contentStr)
			}
			if !strings.Contains(contentStr, `"getInfo"`) {
				t.Errorf("api.go missing tool name getInfo: %s", contentStr)
			}
		case "api_test.go":
			if !strings.Contains(contentStr, "func TestRegisterAPITools") {
				t.Errorf("api_test.go missing TestRegisterAPITools function: %s", contentStr)
			}
			if !strings.Contains(contentStr, "func TestHandleAPI_getInfo") {
				t.Errorf("api_test.go missing TestHandleAPI_getInfo function: %s", contentStr)
			}
		}
	}

	// 5. Run tests inside the generated output directory to ensure they compile and pass.
	cmd := exec.Command("go", "test", "-v", "./...")
	cmd.Dir = outputDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Errorf("go test inside generated directory failed: %v", err)
	}
}

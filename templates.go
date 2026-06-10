package main

const goModTemplate = `module {{.ServerName}}

go 1.23

require (
	github.com/mark3labs/mcp-go v0.54.1
	github.com/go-sql-driver/mysql v1.7.1
)
`

const mainTemplate = `package main

import (
	"fmt"
	"log"
	"os"

	"github.com/mark3labs/mcp-go/server"
)

func main() {
	// 1. Initialize MCP Server
	s := server.NewMCPServer(
		"{{.ServerName}}",
		"{{.ServerVersion}}",
		server.WithLogging(),
	)

	// 2. Initialize Database if configured
	{{if .HasDatabase}}
	db, err := initDB("{{.DatabaseDSN}}")
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()
	
	// Register DB query tools
	registerDBTools(s, db)
	{{end}}

	// 3. Register Swagger API tools
	{{if .HasAPIs}}
	registerAPITools(s)
	{{end}}

	// 4. Start MCP Server using the standard Stdio transport
	fmt.Fprintln(os.Stderr, "Starting MCP server on stdio...")
	if err := server.ServeStdio(s); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}
`

const dbTemplate = `package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"

	_ "github.com/go-sql-driver/mysql"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func initDB(dsn string) (*sql.DB, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		return nil, err
	}
	return db, nil
}

func registerDBTools(s *server.MCPServer, db *sql.DB) {
	{{range .Queries}}
	// Tool: {{.Name}}
	{{.Name}}Tool := mcp.NewTool("{{.Name}}",
		mcp.WithDescription("{{.Description}}"),
		{{range .Params}}
		mcp.With{{.TypeMethod}}("{{.Name}}", {{if .Required}}mcp.Required(), {{end}}mcp.Description("{{.Description}}")),
		{{end}}
	)
	s.AddTool({{.Name}}Tool, handleDB_{{.Name}}(db))
	{{end}}
}

// Generic helper to format rows as a JSON array of objects
func executeQueryToJSON(db *sql.DB, query string, args ...interface{}) (string, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return "", err
	}

	count := len(columns)
	tableData := make([]map[string]interface{}, 0)
	values := make([]interface{}, count)
	valuePtrs := make([]interface{}, count)

	for rows.Next() {
		for i := 0; i < count; i++ {
			valuePtrs[i] = &values[i]
		}
		if err := rows.Scan(valuePtrs...); err != nil {
			return "", err
		}

		entry := make(map[string]interface{})
		for i, col := range columns {
			var val interface{}
			valBytes, ok := values[i].([]byte)
			if ok {
				val = string(valBytes)
			} else {
				val = values[i]
			}
			entry[col] = val
		}
		tableData = append(tableData, entry)
	}

	jsonData, err := json.MarshalIndent(tableData, "", "  ")
	if err != nil {
		return "", err
	}
	return string(jsonData), nil
}

{{range .Queries}}
func handleDB_{{.Name}}(db *sql.DB) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args, _ := request.Params.Arguments.(map[string]interface{})
		
		// Parse and prepare SQL arguments in order
		sqlArgs := []interface{}{}
		{{range $idx, $param := .Params}}
		var arg_{{$param.Name}} interface{}
		if val, ok := args["{{$param.Name}}"]; ok {
			{{if eq $param.Type "integer"}}
			// Convert to int64 or float64 depending on how JSON unmarshals numbers
			if num, ok := val.(float64); ok {
				arg_{{$param.Name}} = int64(num)
			} else {
				arg_{{$param.Name}} = val
			}
			{{else if eq $param.Type "boolean"}}
			arg_{{$param.Name}} = val
			{{else}}
			arg_{{$param.Name}} = fmt.Sprintf("%v", val)
			{{end}}
		} else {
			{{if $param.Required}}
			return mcp.NewToolResultError(fmt.Sprintf("missing required argument: %s", "{{$param.Name}}")), nil
			{{else}}
			arg_{{$param.Name}} = nil
			{{end}}
		}
		sqlArgs = append(sqlArgs, arg_{{$param.Name}})
		{{end}}

		sqlQuery := "{{.SQL}}"
		fmt.Fprintf(os.Stderr, "Executing SQL query for tool {{.Name}}: %s with args %v\n", sqlQuery, sqlArgs)

		jsonResult, err := executeQueryToJSON(db, sqlQuery, sqlArgs...)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("database query failed: %v", err)), nil
		}

		return mcp.NewToolResultText(jsonResult), nil
	}
}
{{end}}
`

const apiTemplate = `package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// Prevent unused import errors
var _ = bytes.MinRead
var _ = json.Marshal
var _ = strings.Replace

var httpClient = &http.Client{
	Timeout: 30 * time.Second,
}

func registerAPITools(s *server.MCPServer) {
	{{range .APIs}}
	{{range .Tools}}
	// Tool: {{.ToolName}}
	{{.ToolName}}Tool := mcp.NewTool("{{.ToolName}}",
		mcp.WithDescription("{{.Description}}"),
		{{range .Params}}
		mcp.With{{.TypeMethod}}("{{.Name}}", {{if .Required}}mcp.Required(), {{end}}mcp.Description("{{.Description}}")),
		{{end}}
	)
	s.AddTool({{.ToolName}}Tool, handleAPI_{{.ToolName}}())
	{{end}}
	{{end}}
}

{{range .APIs}}
{{range .Tools}}
func handleAPI_{{.ToolName}}() server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args, _ := request.Params.Arguments.(map[string]interface{})

		// Base URL
		baseURL := "{{.BaseURL}}"
		pathPattern := "{{.Path}}"
		method := "{{.Method}}"

		// 1. Resolve path parameters
		{{range .PathParams}}
		if val, ok := args["{{.Name}}"]; ok {
			strVal := fmt.Sprintf("%v", val)
			pathPattern = strings.Replace(pathPattern, "{{"{"}}{{.Name}}{{"}"}}", url.PathEscape(strVal), -1)
		} else {
			return mcp.NewToolResultError(fmt.Sprintf("missing path parameter: %s", "{{.Name}}")), nil
		}
		{{end}}

		reqURL, err := url.Parse(baseURL + pathPattern)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to parse URL: %v", err)), nil
		}

		// 2. Resolve query parameters
		queryParams := reqURL.Query()
		{{range .QueryParams}}
		if val, ok := args["{{.Name}}"]; ok {
			{{if eq .Type "array"}}
			if slice, ok := val.([]interface{}); ok {
				for _, item := range slice {
					queryParams.Add("{{.Name}}", fmt.Sprintf("%v", item))
				}
			} else {
				queryParams.Add("{{.Name}}", fmt.Sprintf("%v", val))
			}
			{{else}}
			queryParams.Add("{{.Name}}", fmt.Sprintf("%v", val))
			{{end}}
		} else {
			{{if .Required}}
			return mcp.NewToolResultError(fmt.Sprintf("missing required query parameter: %s", "{{.Name}}")), nil
			{{end}}
		}
		{{end}}
		reqURL.RawQuery = queryParams.Encode()

		// 3. Resolve request body
		var bodyReader io.Reader
		{{if .HasBody}}
		bodyMap := make(map[string]interface{})
		{{range .BodyParams}}
		if val, ok := args["{{.Name}}"]; ok {
			bodyMap["{{.Name}}"] = val
		} else if {{.Required}} {
			return mcp.NewToolResultError(fmt.Sprintf("missing required body parameter: %s", "{{.Name}}")), nil
		}
		{{end}}

		// If the entire body can be sent, or single parameters
		if len(bodyMap) > 0 {
			jsonBytes, err := json.Marshal(bodyMap)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("failed to marshal request body: %v", err)), nil
			}
			bodyReader = bytes.NewReader(jsonBytes)
		}
		{{end}}

		// Create request
		req, err := http.NewRequestWithContext(ctx, method, reqURL.String(), bodyReader)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to create HTTP request: %v", err)), nil
		}

		// Set content type if body is present
		if bodyReader != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		fmt.Fprintf(os.Stderr, "Calling API: %s %s\n", method, reqURL.String())

		// Execute request
		resp, err := httpClient.Do(req)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("API request failed: %v", err)), nil
		}
		defer resp.Body.Close()

		respBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to read API response: %v", err)), nil
		}

		respText := string(respBytes)
		if resp.StatusCode >= 400 {
			return mcp.NewToolResultError(fmt.Sprintf("API returned status %d: %s", resp.StatusCode, respText)), nil
		}

		return mcp.NewToolResultText(respText), nil
	}
}
{{end}}
{{end}}
`

const readmeTemplate = `# {{.ServerName}} (MCP Server)

This is an MCP Server generated automatically from the ` + "`mcp_generator`" + ` tool. It exposes database queries and external APIs as tools for LLMs.

## Features

- **Database Tools**: Automatically runs custom, parameterized SQL queries on MySQL.
- **API Tools**: Automatically targets external REST services using client wrappers built from OpenAPI/Swagger definitions.

## How to Build and Run

1. Make sure you have Go installed (1.23+).
2. Inside this directory, download the dependencies:
   ` + "`" + `go mod tidy` + "`" + `
3. Build the server executable:
   ` + "`" + `go build -o {{.ServerName}}` + "`" + `
4. To run the server (which uses stdio for communications):
   ` + "`" + `./{{.ServerName}}` + "`" + `

## Integration with Claude Desktop

To configure this server in Claude Desktop, add the following to your ` + "`claude_desktop_config.json`" + ` configuration file:

### macOS/Linux
` + "```json" + `
{
  "mcpServers": {
    "{{.ServerName}}": {
      "command": "/absolute/path/to/{{.ServerName}}",
      "args": []
    }
  }
}
` + "```" + `

---

## Architectural Guidelines: Exposing Data via MCP

When exposing data or endpoints to LLMs, it is important to choose the right format under the Model Context Protocol.

### 1. Tools (Ferramentas)
**When to use**: 
- When the operation accepts dynamic parameters (e.g. searching a user by username, fetching a specific page, running a query with a where clause).
- When the operation performs an action or side-effect (e.g. updating database records, sending POST/PUT HTTP requests).
- **In this server**: All SQL queries with placeholders and all OpenAPI client methods are generated as **Tools**.

### 2. Resources (Recursos)
**When to use**:
- When the data is static or can be referenced by a URI (e.g. exposing database schemas, files, documentation).
- When you want the LLM to pull the information as raw background context instead of treating it as an active capability.
- **Tip**: You can extend this generated server by adding static resources in ` + "`main.go`" + ` using:
  ` + "```go" + `
  s.AddResource(mcp.NewResource("resource-name", "resource://uri", ...))
  ` + "```" + `

### 3. Prompts
**When to use**:
- To provide pre-defined instructions, templates, or workflows to the LLM (e.g. "Generate a bug report for this database error").
`

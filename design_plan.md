# Design Plan: Go MCP Generator

This document outlines the design and implementation plan for `mcp_generator`, a CLI tool written in Go that generates an MCP (Model Context Protocol) server based on a YAML configuration file. The generated server exposes custom MySQL queries and Swagger/OpenAPI endpoints as MCP Tools.

---

## 1. Project Architecture

The project consists of two parts:
1. **The Generator CLI (`mcp_generator`)**: A Go tool that reads a configuration file (`config.yaml`), downloads and parses Swagger specs, parses the MySQL tool specifications, and writes a complete, compilable Go project to a destination directory.
2. **The Generated Server**: The output codebase, which will be a self-contained Go module that utilizes the `github.com/mark3labs/mcp-go` SDK, connects to a MySQL database, performs HTTP calls to external APIs, and registers everything as MCP Tools.

```mermaid
graph TD
    YAML[config.yaml] --> Generator[mcp_generator CLI]
    Swagger[Swagger Spec URL/File] --> Generator
    Generator -->|Generates Code| Server[Generated MCP Server]
    Server -->|Uses SDK| MCPGo[github.com/mark3labs/mcp-go]
    Server -->|Executes Queries| MySQL[(MySQL Database)]
    Server -->|Calls APIs| ExternalAPIs(External OpenAPI REST APIs)
```

---

## 2. YAML Configuration Schema

The generator will expect a `config.yaml` file with the following format:

```yaml
server:
  name: "my-mcp-server"
  version: "1.0.0"
  description: "MySQL and API MCP Server"

database:
  dsn: "user:pass@tcp(127.0.0.1:3306)/dbname"
  queries:
    - name: "get_users_by_status"
      description: "Gets users filtered by status and minimum age"
      sql: "SELECT id, name, email, status, age FROM users WHERE status = ? AND age >= ?"
      params:
        - name: "status"
          type: "string"
          description: "Status filter (e.g. active, pending)"
          required: true
        - name: "min_age"
          type: "integer"
          description: "Minimum age filter"
          required: false

apis:
  - name: "petstore"
    swagger_url: "https://petstore.swagger.io/v2/swagger.json"
    include_paths:
      "/pet/{petId}": ["get"]
      "/pet/findByStatus": ["get"]
```

---

## 3. Output Codebase Structure

The generated output folder will contain:
- `go.mod`: Initialized with the server's name and dependencies.
- `main.go`: Initializes the MCP server, DB connections, registers tools, and runs the stdin/stdout transport.
- `db.go`: Contains the database setup, connection pool, and tool handler implementations for executing the configured MySQL queries.
- `api.go`: Contains the HTTP client logic and tool handler implementations for the parsed Swagger endpoints.
- `README.md`: Explains how to compile, run, and configure the server, and documents the architectural guidelines for Tools vs Resources.

---

## 4. Implementation Details

### A. MySQL Queries Implementation
- In the generated `db.go`, the SQL queries will be prepared and run against the database.
- Results will be fetched dynamically (using `rows.Columns()` and `rows.Scan()` with `interface{}` slices) to allow arbitrary queries.
- Rows will be compiled into `[]map[string]interface{}` (JSON array of objects) and returned to the MCP tool client as stringified JSON.

### B. Swagger/OpenAPI Code Generation
- The generator CLI will fetch the OpenAPI/Swagger JSON or YAML.
- It will parse the spec to extract the operations matched by the `include_paths` filter.
- For each endpoint operation:
  - Extract parameters (path, query, body).
  - Map Swagger data types (string, integer, boolean, etc.) to JSON schema types for MCP registration.
  - Generate a Go helper function in the generated `api.go` that constructs the URL (replacing path parameters), appends query parameters, sets content headers, formats request bodies, sends the HTTP request, and returns the response body as JSON/text.

### C. Data Exposure Guidelines (README.md)
The generated README will detail:
- **Tools**: Best for actions requiring arguments or mutations (e.g., executing SQL queries with arguments, updating a user status, making API calls with dynamic arguments).
- **Resources**: Best for read-only static or semi-static data (e.g., exposing the database schema, providing documentation/instructions).

---

## 5. Development Steps

1. **Initialize the Generator CLI Module**: Set up a Go project with dependencies for YAML parsing (`gopkg.in/yaml.v3`) and OpenAPI parsing (`github.com/getkin/kin-openapi`).
2. **Build the CLI logic**: Parse arguments (`--config` and `--output`), read/validate YAML config.
3. **Develop Code Templates**: Embed Go templates for the generated server files.
4. **Implement OpenAPI/Swagger Resolver**: Fetch and decode the schema, extract endpoints, map parameters.
5. **Implement Code Generation Engine**: Populate templates with the resolved DB queries and API endpoints, formatting them correctly.
6. **Generate Output**: Write output files, automatically call `go mod tidy` in the output directory to verify compilation and download dependencies.
7. **Test & Validate**: Verify the generated code with a test configuration.

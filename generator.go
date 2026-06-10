package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"

	"gopkg.in/yaml.v3"
)

type Generator struct {
	ConfigPath string
	OutputDir  string
}

func NewGenerator(configPath, outputDir string) *Generator {
	return &Generator{
		ConfigPath: configPath,
		OutputDir:  outputDir,
	}
}

func (g *Generator) Generate() error {
	// 1. Read YAML config
	configBytes, err := os.ReadFile(g.ConfigPath)
	if err != nil {
		return fmt.Errorf("failed to read config file: %w", err)
	}

	var config Config
	if err := yaml.Unmarshal(configBytes, &config); err != nil {
		return fmt.Errorf("failed to parse config file: %w", err)
	}

	// 2. Prepare templates data
	templateData := GeneratorParams{
		ServerName:    config.Server.Name,
		ServerVersion: config.Server.Version,
		HasDatabase:   config.Database.DSN != "",
		DatabaseDSN:   config.Database.DSN,
	}

	if templateData.ServerName == "" {
		templateData.ServerName = "mcp-server"
	}
	if templateData.ServerVersion == "" {
		templateData.ServerVersion = "1.0.0"
	}

	// Populate database queries
	for _, q := range config.Database.Queries {
		qData := QueryTemplateData{
			Name:        q.Name,
			Description: q.Description,
			SQL:         q.SQL,
		}
		for _, p := range q.Params {
			typeMethod := mapToGoTypeMethod(p.Type)
			qData.Params = append(qData.Params, ParamTemplateData{
				Name:        p.Name,
				Type:        p.Type,
				TypeTitle:   strings.Title(p.Type),
				TypeMethod:  typeMethod,
				Description: p.Description,
				Required:    p.Required,
			})
		}
		templateData.Queries = append(templateData.Queries, qData)
	}

	// Populate Swagger APIs
	if len(config.APIs) > 0 {
		templateData.HasAPIs = true
		for _, apiConf := range config.APIs {
			apiData, err := g.parseSwagger(apiConf)
			if err != nil {
				return fmt.Errorf("failed to parse swagger for api %s: %w", apiConf.Name, err)
			}
			templateData.APIs = append(templateData.APIs, apiData)
		}
	}

	// 3. Write generated files
	if err := os.MkdirAll(g.OutputDir, 0755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	filesToGenerate := []struct {
		filename string
		tmpl     string
	}{
		{"go.mod", goModTemplate},
		{"main.go", mainTemplate},
		{"README.md", readmeTemplate},
	}

	if templateData.HasDatabase {
		filesToGenerate = append(filesToGenerate, struct {
			filename string
			tmpl     string
		}{"db.go", dbTemplate}, struct {
			filename string
			tmpl     string
		}{"db_test.go", dbTestTemplate})
	}

	if templateData.HasAPIs {
		filesToGenerate = append(filesToGenerate, struct {
			filename string
			tmpl     string
		}{"api.go", apiTemplate}, struct {
			filename string
			tmpl     string
		}{"api_test.go", apiTestTemplate})
	}

	for _, file := range filesToGenerate {
		outputPath := filepath.Join(g.OutputDir, file.filename)
		if err := g.renderTemplate(outputPath, file.tmpl, templateData); err != nil {
			return fmt.Errorf("failed to render file %s: %w", file.filename, err)
		}
	}

	// 4. Run go mod tidy in the output directory to fetch dependencies and compile check
	fmt.Printf("Generated server code at: %s\nRunning 'go mod tidy' to fetch dependencies...\n", g.OutputDir)
	cmd := exec.Command("go", "mod", "tidy")
	cmd.Dir = g.OutputDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: 'go mod tidy' returned an error: %v. You may need to run it manually.\n", err)
	}

	return nil
}

func (g *Generator) renderTemplate(outputPath, tmplStr string, data interface{}) error {
	tmpl, err := template.New(outputPath).Parse(tmplStr)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return err
	}

	return os.WriteFile(outputPath, buf.Bytes(), 0644)
}

// Custom OpenAPI / Swagger Parser
func (g *Generator) parseSwagger(apiConf APIConfig) (APITemplateData, error) {
	apiData := APITemplateData{
		Name: apiConf.Name,
	}

	var specBytes []byte
	var err error

	if strings.HasPrefix(apiConf.SwaggerURL, "http://") || strings.HasPrefix(apiConf.SwaggerURL, "https://") {
		resp, err := http.Get(apiConf.SwaggerURL)
		if err != nil {
			return apiData, fmt.Errorf("failed to fetch swagger from URL: %w", err)
		}
		defer resp.Body.Close()
		specBytes, err = io.ReadAll(resp.Body)
		if err != nil {
			return apiData, fmt.Errorf("failed to read response body: %w", err)
		}
	} else {
		specBytes, err = os.ReadFile(apiConf.SwaggerURL)
		if err != nil {
			return apiData, fmt.Errorf("failed to read local swagger file: %w", err)
		}
	}

	var doc map[string]interface{}
	if err := yaml.Unmarshal(specBytes, &doc); err != nil {
		return apiData, fmt.Errorf("failed to parse spec: %w", err)
	}

	baseURL := ""
	if servers, ok := doc["servers"].([]interface{}); ok && len(servers) > 0 {
		if serverMap, ok := servers[0].(map[string]interface{}); ok {
			baseURL = fmt.Sprintf("%v", serverMap["url"])
		}
	}
	if baseURL == "" {
		host := ""
		if h, ok := doc["host"].(string); ok {
			host = h
		}
		basePath := ""
		if bp, ok := doc["basePath"].(string); ok {
			basePath = bp
		}
		scheme := "https"
		if schemes, ok := doc["schemes"].([]interface{}); ok && len(schemes) > 0 {
			scheme = fmt.Sprintf("%v", schemes[0])
		}
		if host != "" {
			baseURL = fmt.Sprintf("%s://%s%s", scheme, host, basePath)
		}
	}

	baseURL = strings.TrimSuffix(baseURL, "/")

	paths, ok := doc["paths"].(map[string]interface{})
	if !ok {
		return apiData, fmt.Errorf("invalid spec: 'paths' field is missing or not an object")
	}

	for pathName, pathVal := range paths {
		pathMethods, ok := pathVal.(map[string]interface{})
		if !ok {
			continue
		}

		var pathLevelParams []interface{}
		if plp, ok := pathMethods["parameters"].([]interface{}); ok {
			pathLevelParams = plp
		}

		for method, methodVal := range pathMethods {
			method = strings.ToLower(method)
			if method == "parameters" {
				continue
			}

			if len(apiConf.IncludePaths) > 0 {
				methods, pathIncluded := apiConf.IncludePaths[pathName]
				if !pathIncluded {
					continue
				}
				methodIncluded := false
				for _, m := range methods {
					if strings.ToLower(m) == method {
						methodIncluded = true
						break
					}
				}
				if !methodIncluded {
					continue
				}
			}

			methodMap, ok := methodVal.(map[string]interface{})
			if !ok {
				continue
			}

			description := ""
			if desc, ok := methodMap["summary"].(string); ok {
				description = desc
			} else if desc, ok := methodMap["description"].(string); ok {
				description = desc
			}

			operationId := ""
			if opId, ok := methodMap["operationId"].(string); ok {
				operationId = opId
			}

			toolName := operationId
			if toolName == "" {
				cleanPath := strings.ReplaceAll(pathName, "/", "_")
				cleanPath = strings.ReplaceAll(cleanPath, "{", "")
				cleanPath = strings.ReplaceAll(cleanPath, "}", "")
				toolName = fmt.Sprintf("%s_%s%s", apiConf.Name, method, cleanPath)
			}
			toolName = cleanToolName(toolName)

			tool := APIToolTemplateData{
				ToolName:    toolName,
				Description: description,
				BaseURL:     baseURL,
				Path:        pathName,
				Method:      strings.ToUpper(method),
			}

			var params []interface{}
			if methodParams, ok := methodMap["parameters"].([]interface{}); ok {
				params = append(params, methodParams...)
			}
			params = append(params, pathLevelParams...)

			for _, paramVal := range params {
				resolvedParam := g.resolveVal(doc, paramVal)
				pMap, ok := resolvedParam.(map[string]interface{})
				if !ok {
					continue
				}

				pName, _ := pMap["name"].(string)
				pIn, _ := pMap["in"].(string)
				pDesc, _ := pMap["description"].(string)
				pRequired, _ := pMap["required"].(bool)

				pType := "string"
				if t, ok := pMap["type"].(string); ok {
					pType = t
				} else if schemaVal, ok := pMap["schema"].(map[string]interface{}); ok {
					resolvedSchema := g.resolveVal(doc, schemaVal)
					if rsMap, ok := resolvedSchema.(map[string]interface{}); ok {
						if t, ok := rsMap["type"].(string); ok {
							pType = t
						}
					}
				}
				pType = mapSwaggerTypeToGo(pType)

				pData := ParamTemplateData{
					Name:        pName,
					Type:        pType,
					TypeTitle:   strings.Title(pType),
					TypeMethod:  mapToGoTypeMethod(pType),
					Description: pDesc,
					Required:    pRequired,
				}

				tool.Params = append(tool.Params, pData)

				switch pIn {
				case "path":
					tool.PathParams = append(tool.PathParams, pData)
				case "query":
					tool.QueryParams = append(tool.QueryParams, pData)
				case "body":
					tool.HasBody = true
					if schemaVal, ok := pMap["schema"].(map[string]interface{}); ok {
						resolvedSchema := g.resolveVal(doc, schemaVal)
						if rsMap, ok := resolvedSchema.(map[string]interface{}); ok {
							props, ok := rsMap["properties"].(map[string]interface{})
							if ok {
								for propName, propVal := range props {
									resolvedProp := g.resolveVal(doc, propVal)
									rpMap, ok := resolvedProp.(map[string]interface{})
									if !ok {
										continue
									}
									propType, _ := rpMap["type"].(string)
									propType = mapSwaggerTypeToGo(propType)
									propDesc, _ := rpMap["description"].(string)
									
									reqList, _ := rsMap["required"].([]interface{})
									propRequired := false
									for _, reqName := range reqList {
										if fmt.Sprintf("%v", reqName) == propName {
											propRequired = true
											break
										}
									}

									bodyParam := ParamTemplateData{
										Name:        propName,
										Type:        propType,
										TypeTitle:   strings.Title(propType),
										TypeMethod:  mapToGoTypeMethod(propType),
										Description: propDesc,
										Required:    propRequired,
									}
									tool.BodyParams = append(tool.BodyParams, bodyParam)
									tool.Params = append(tool.Params, bodyParam)
								}
							} else {
								tool.BodyParams = append(tool.BodyParams, pData)
							}
						}
					} else {
						tool.BodyParams = append(tool.BodyParams, pData)
					}
				}
			}

			if reqBodyVal, ok := methodMap["requestBody"].(map[string]interface{}); ok {
				resolvedReqBody := g.resolveVal(doc, reqBodyVal)
				if rbMap, ok := resolvedReqBody.(map[string]interface{}); ok {
					content, ok := rbMap["content"].(map[string]interface{})
					if ok {
						if jsonContent, ok := content["application/json"].(map[string]interface{}); ok {
							schemaVal, ok := jsonContent["schema"].(map[string]interface{})
							if ok {
								resolvedSchema := g.resolveVal(doc, schemaVal)
								if rsMap, ok := resolvedSchema.(map[string]interface{}); ok {
									tool.HasBody = true
									props, ok := rsMap["properties"].(map[string]interface{})
									if ok {
										for propName, propVal := range props {
											resolvedProp := g.resolveVal(doc, propVal)
											rpMap, ok := resolvedProp.(map[string]interface{})
											if !ok {
												continue
											}
											propType, _ := rpMap["type"].(string)
											propType = mapSwaggerTypeToGo(propType)
											propDesc, _ := rpMap["description"].(string)

											reqList, _ := rsMap["required"].([]interface{})
											propRequired := false
											for _, reqName := range reqList {
												if fmt.Sprintf("%v", reqName) == propName {
													propRequired = true
													break
												}
											}

											bodyParam := ParamTemplateData{
												Name:        propName,
												Type:        propType,
												TypeTitle:   strings.Title(propType),
												TypeMethod:  mapToGoTypeMethod(propType),
												Description: propDesc,
												Required:    propRequired,
											}
											tool.BodyParams = append(tool.BodyParams, bodyParam)
											tool.Params = append(tool.Params, bodyParam)
										}
									}
								}
							}
						}
					}
				}
			}

			apiData.Tools = append(apiData.Tools, tool)
		}
	}

	return apiData, nil
}

func (g *Generator) resolveVal(doc map[string]interface{}, val interface{}) interface{} {
	m, ok := val.(map[string]interface{})
	if !ok {
		return val
	}
	ref, hasRef := m["$ref"].(string)
	if !hasRef {
		return val
	}

	if strings.HasPrefix(ref, "#/") {
		parts := strings.Split(ref[2:], "/")
		var current interface{} = doc
		for _, part := range parts {
			mPart, ok := current.(map[string]interface{})
			if !ok {
				return val
			}
			current = mPart[part]
		}
		return g.resolveVal(doc, current)
	}

	return val
}

func mapSwaggerTypeToGo(swaggerType string) string {
	switch swaggerType {
	case "integer":
		return "integer"
	case "number":
		return "number"
	case "boolean":
		return "boolean"
	case "array":
		return "array"
	case "object":
		return "object"
	default:
		return "string"
	}
}

func mapToGoTypeMethod(t string) string {
	switch t {
	case "integer":
		return "Integer"
	case "number":
		return "Number"
	case "boolean":
		return "Boolean"
	case "array":
		return "Array"
	case "object":
		return "Object"
	default:
		return "String"
	}
}

func cleanToolName(name string) string {
	name = strings.ReplaceAll(name, "-", "_")
	name = strings.ReplaceAll(name, ".", "_")
	name = strings.ReplaceAll(name, " ", "_")
	
	var sb strings.Builder
	for i, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			if i == 0 && r >= '0' && r <= '9' {
				sb.WriteByte('_')
			}
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

type GeneratorParams struct {
	ServerName    string
	ServerVersion string
	HasDatabase   bool
	DatabaseDSN   string
	Queries       []QueryTemplateData
	HasAPIs       bool
	APIs          []APITemplateData
}

type QueryTemplateData struct {
	Name        string
	Description string
	SQL         string
	Params      []ParamTemplateData
}

type ParamTemplateData struct {
	Name        string
	Type        string
	TypeTitle   string
	TypeMethod  string
	Description string
	Required    bool
}

type APITemplateData struct {
	Name  string
	Tools []APIToolTemplateData
}

type APIToolTemplateData struct {
	ToolName    string
	Description string
	BaseURL     string
	Path        string
	Method      string
	Params      []ParamTemplateData
	PathParams  []ParamTemplateData
	QueryParams []ParamTemplateData
	HasBody     bool
	BodyParams  []ParamTemplateData
}

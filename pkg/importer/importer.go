package importer

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"mcp_generator/pkg/config"

	"gopkg.in/yaml.v3"
)

type Endpoint struct {
	Path        string
	Method      string
	Description string
}

type Importer struct {
	In     io.Reader
	Out    io.Writer
	Logger *slog.Logger
}

func NewImporter(in io.Reader, out io.Writer) *Importer {
	return &Importer{
		In:     in,
		Out:    out,
		Logger: slog.Default(),
	}
}

func isURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

var defaultHTTPClient = &http.Client{
	Timeout: 10 * time.Second,
}

func fetchURL(urlStr string) ([]byte, error) {
	resp, err := defaultHTTPClient.Get(urlStr)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http error status: %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func fetchURLWithContext(ctx context.Context, urlStr string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", urlStr, nil)
	if err != nil {
		return nil, err
	}
	resp, err := defaultHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http error status: %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func probeSwaggerURL(baseURL string) ([]byte, string, error) {
	lower := strings.ToLower(baseURL)
	if strings.HasSuffix(lower, ".json") || strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml") {
		bytes, err := fetchURL(baseURL)
		if err == nil {
			return bytes, baseURL, nil
		}
	}

	base := strings.TrimSuffix(baseURL, "/")
	candidates := []string{
		base + "/swagger.json",
		base + "/swagger.yaml",
		base + "/swagger.yml",
		base + "/v2/swagger.json",
		base + "/openapi.json",
		base + "/openapi.yaml",
		base + "/openapi.yml",
		base + "/api-docs",
	}

	type result struct {
		bytes []byte
		url   string
		err   error
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	resChan := make(chan result, len(candidates))

	for _, urlStr := range candidates {
		go func(u string) {
			bytes, err := fetchURLWithContext(ctx, u)
			resChan <- result{bytes: bytes, url: u, err: err}
		}(urlStr)
	}

	var firstErr error
	failedCount := 0
	for i := 0; i < len(candidates); i++ {
		res := <-resChan
		if res.err == nil {
			cancel() // Cancel other ongoing fetches
			return res.bytes, res.url, nil
		}
		if firstErr == nil {
			firstErr = res.err
		}
		failedCount++
	}

	// Fallback to fetch base URL itself
	bytes, err := fetchURL(baseURL)
	if err == nil {
		var doc map[string]interface{}
		if yaml.Unmarshal(bytes, &doc) == nil {
			if _, ok := doc["paths"]; ok {
				return bytes, baseURL, nil
			}
		}
	}

	return nil, "", fmt.Errorf("could not find a valid Swagger/OpenAPI specification at %s (first candidate error: %v)", baseURL, firstErr)
}

func (imp *Importer) resolveSwaggerSpec(target string) ([]byte, string, error) {
	if isURL(target) {
		imp.Logger.Info("Resolving and downloading Swagger specification", "target", target)
		bytes, resolvedURL, err := probeSwaggerURL(target)
		if err != nil {
			return nil, "", err
		}
		return bytes, resolvedURL, nil
	}

	imp.Logger.Info("Reading local Swagger specification", "path", target)
	bytes, err := os.ReadFile(target)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read local file: %w", err)
	}
	return bytes, target, nil
}

func parseEndpoints(specBytes []byte) ([]Endpoint, error) {
	var doc map[string]interface{}
	if err := yaml.Unmarshal(specBytes, &doc); err != nil {
		return nil, fmt.Errorf("failed to parse spec: %w", err)
	}

	paths, ok := doc["paths"].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("invalid spec: 'paths' field is missing or not an object")
	}

	var endpoints []Endpoint
	for pathName, pathVal := range paths {
		pathMethods, ok := pathVal.(map[string]interface{})
		if !ok {
			continue
		}

		for method, methodVal := range pathMethods {
			method = strings.ToLower(method)
			if method == "parameters" {
				continue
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

			endpoints = append(endpoints, Endpoint{
				Path:        pathName,
				Method:      strings.ToUpper(method),
				Description: description,
			})
		}
	}

	sort.Slice(endpoints, func(i, j int) bool {
		if endpoints[i].Path == endpoints[j].Path {
			return endpoints[i].Method < endpoints[j].Method
		}
		return endpoints[i].Path < endpoints[j].Path
	})

	return endpoints, nil
}

func parseSelection(input string, max int) ([]int, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, fmt.Errorf("empty input")
	}
	if strings.ToLower(input) == "all" {
		var res []int
		for i := 1; i <= max; i++ {
			res = append(res, i)
		}
		return res, nil
	}
	if strings.ToLower(input) == "none" {
		return []int{}, nil
	}

	selectedMap := make(map[int]bool)
	parts := strings.Split(input, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "-") {
			rangeParts := strings.Split(part, "-")
			if len(rangeParts) != 2 {
				return nil, fmt.Errorf("invalid range format: %s", part)
			}
			start, err1 := strconv.Atoi(strings.TrimSpace(rangeParts[0]))
			end, err2 := strconv.Atoi(strings.TrimSpace(rangeParts[1]))
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("invalid numbers in range: %s", part)
			}
			if start > end {
				start, end = end, start
			}
			for i := start; i <= end; i++ {
				if i < 1 || i > max {
					return nil, fmt.Errorf("number %d out of bounds (1-%d)", i, max)
				}
				selectedMap[i] = true
			}
		} else {
			num, err := strconv.Atoi(part)
			if err != nil {
				return nil, fmt.Errorf("invalid number: %s", part)
			}
			if num < 1 || num > max {
				return nil, fmt.Errorf("number %d out of bounds (1-%d)", num, max)
			}
			selectedMap[num] = true
		}
	}

	var res []int
	for i := 1; i <= max; i++ {
		if selectedMap[i] {
			res = append(res, i)
		}
	}
	return res, nil
}

func (imp *Importer) updateYAMLConfig(configPath string, apiName string, swaggerURL string, selectedEndpoints []Endpoint) error {
	var cfg config.Config
	if _, err := os.Stat(configPath); err == nil {
		configBytes, err := os.ReadFile(configPath)
		if err != nil {
			return fmt.Errorf("failed to read config file: %w", err)
		}
		if err := yaml.Unmarshal(configBytes, &cfg); err != nil {
			return fmt.Errorf("failed to parse existing config: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("error checking config file: %w", err)
	}

	includePaths := make(map[string][]string)
	for _, ep := range selectedEndpoints {
		includePaths[ep.Path] = append(includePaths[ep.Path], strings.ToLower(ep.Method))
	}

	newAPI := config.APIConfig{
		Name:         apiName,
		SwaggerURL:   swaggerURL,
		IncludePaths: includePaths,
	}

	foundIndex := -1
	for i, api := range cfg.APIs {
		if api.Name == apiName || api.SwaggerURL == swaggerURL {
			foundIndex = i
			break
		}
	}

	if foundIndex >= 0 {
		cfg.APIs[foundIndex] = newAPI
		imp.Logger.Info("Updating existing API configuration", "apiName", apiName)
	} else {
		cfg.APIs = append(cfg.APIs, newAPI)
		imp.Logger.Info("Adding new API to configuration", "apiName", apiName)
	}

	updatedBytes, err := yaml.Marshal(&cfg)
	if err != nil {
		return fmt.Errorf("failed to marshal updated config: %w", err)
	}

	// Write atomically using a temp file
	dir := filepath.Dir(configPath)
	if dir == "" {
		dir = "."
	}
	tmpFile, err := os.CreateTemp(dir, "config-*.yaml")
	if err != nil {
		return fmt.Errorf("failed to create temp config file: %w", err)
	}
	tmpName := tmpFile.Name()
	defer func() {
		if tmpFile != nil {
			tmpFile.Close()
		}
		os.Remove(tmpName)
	}()

	if _, err := tmpFile.Write(updatedBytes); err != nil {
		return fmt.Errorf("failed to write to temp config file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("failed to close temp config file: %w", err)
	}
	tmpFile = nil

	if err := os.Rename(tmpName, configPath); err != nil {
		return fmt.Errorf("failed to rename temp config file to final path: %w", err)
	}

	return nil
}

func (imp *Importer) RunSwaggerImporter(configPath, target string) error {
	specBytes, resolvedURL, err := imp.resolveSwaggerSpec(target)
	if err != nil {
		return err
	}

	endpoints, err := parseEndpoints(specBytes)
	if err != nil {
		return err
	}

	if len(endpoints) == 0 {
		return fmt.Errorf("no endpoints found in the specification")
	}

	fmt.Fprintln(imp.Out, "\nAvailable endpoints:")
	for i, ep := range endpoints {
		desc := ""
		if ep.Description != "" {
			desc = " - " + ep.Description
		}
		fmt.Fprintf(imp.Out, "  [%d] %-6s %s%s\n", i+1, ep.Method, ep.Path, desc)
	}

	reader := bufio.NewReader(imp.In)

	var selectedIndices []int
	for {
		fmt.Fprintf(imp.Out, "\nSelect endpoints to import (e.g. 'all', 'none', '1,3-5,7'): ")
		input, err := reader.ReadString('\n')
		if err != nil {
			return fmt.Errorf("failed to read selection: %w", err)
		}
		input = strings.TrimSpace(input)

		indices, err := parseSelection(input, len(endpoints))
		if err != nil {
			fmt.Fprintf(imp.Out, "Invalid input: %v. Please try again.\n", err)
			continue
		}
		selectedIndices = indices
		break
	}

	if len(selectedIndices) == 0 {
		fmt.Fprintln(imp.Out, "No endpoints selected. Aborting import.")
		return nil
	}

	var selectedEndpoints []Endpoint
	for _, idx := range selectedIndices {
		selectedEndpoints = append(selectedEndpoints, endpoints[idx-1])
	}

	defaultName := "api"
	if isURL(resolvedURL) {
		parsedURL, err := url.Parse(resolvedURL)
		if err == nil {
			host := parsedURL.Host
			if idx := strings.Index(host, ":"); idx != -1 {
				host = host[:idx]
			}
			parts := strings.Split(host, ".")
			if len(parts) > 1 {
				defaultName = parts[len(parts)-2]
				if defaultName == "co" || defaultName == "com" || defaultName == "org" || defaultName == "net" {
					if len(parts) > 2 {
						defaultName = parts[len(parts)-3]
					}
				}
			} else if len(parts) == 1 {
				defaultName = parts[0]
			}
		}
	} else {
		base := filepath.Base(resolvedURL)
		ext := filepath.Ext(base)
		defaultName = strings.TrimSuffix(base, ext)
	}
	defaultName = config.CleanToolName(defaultName)

	var apiName string
	for {
		fmt.Fprintf(imp.Out, "Enter a name for this API [%s]: ", defaultName)
		input, err := reader.ReadString('\n')
		if err != nil {
			return fmt.Errorf("failed to read API name: %w", err)
		}
		input = strings.TrimSpace(input)
		if input == "" {
			apiName = defaultName
		} else {
			apiName = config.CleanToolName(input)
		}
		if apiName == "" {
			fmt.Fprintln(imp.Out, "Invalid name. Name cannot be empty and must contain only letters, numbers, and underscores. Please try again.")
			continue
		}
		break
	}

	err = imp.updateYAMLConfig(configPath, apiName, resolvedURL, selectedEndpoints)
	if err != nil {
		return err
	}

	fmt.Fprintf(imp.Out, "\nSuccessfully imported %d endpoints into '%s' in %s!\n", len(selectedEndpoints), apiName, configPath)
	return nil
}

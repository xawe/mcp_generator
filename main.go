package main

import (
	"bufio"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"mcp_generator/pkg/generator"
	"mcp_generator/pkg/importer"
)

func main() {
	// Configure global structured logging directed to Stderr
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	configPath := flag.String("config", "config.yaml", "Path to the configuration YAML file")
	outputDir := flag.String("output", "./generated-server", "Directory where the MCP server should be generated")
	importSwagger := flag.String("import-swagger", "", "URL or local filepath of the Swagger/OpenAPI spec to import")
	flag.Parse()

	if *configPath == "" {
		slog.Error("Error: --config flag is required")
		flag.Usage()
		os.Exit(1)
	}

	if *outputDir == "" {
		slog.Error("Error: --output flag is required")
		flag.Usage()
		os.Exit(1)
	}

	// Handle swagger import if flag is set
	if *importSwagger != "" {
		imp := importer.NewImporter(os.Stdin, os.Stdout)
		err := imp.RunSwaggerImporter(*configPath, *importSwagger)
		if err != nil {
			slog.Error("Import failed", "error", err)
			os.Exit(1)
		}

		// Prompt to run the generator
		fmt.Print("\nWould you like to run the server generator now? (y/N): ")
		reader := bufio.NewReader(os.Stdin)
		input, _ := reader.ReadString('\n')
		input = strings.TrimSpace(strings.ToLower(input))
		if input != "y" && input != "yes" {
			os.Exit(0)
		}
	} else {
		// Verify configuration file exists for standard generation
		if _, err := os.Stat(*configPath); os.IsNotExist(err) {
			slog.Error("Configuration file not found", "path", *configPath)
			os.Exit(1)
		}
	}

	slog.Info("Starting code generation", "config", *configPath, "output", *outputDir)

	gen := generator.NewGenerator(*configPath, *outputDir)
	if err := gen.Generate(); err != nil {
		slog.Error("Generation failed", "error", err)
		os.Exit(1)
	}

	slog.Info("MCP Server generated successfully!")
}

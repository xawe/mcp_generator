package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	configPath := flag.String("config", "config.yaml", "Path to the configuration YAML file")
	outputDir := flag.String("output", "./generated-server", "Directory where the MCP server should be generated")
	importSwagger := flag.String("import-swagger", "", "URL or local filepath of the Swagger/OpenAPI spec to import")
	flag.Parse()

	if *configPath == "" {
		fmt.Fprintln(os.Stderr, "Error: --config flag is required")
		flag.Usage()
		os.Exit(1)
	}

	if *outputDir == "" {
		fmt.Fprintln(os.Stderr, "Error: --output flag is required")
		flag.Usage()
		os.Exit(1)
	}

	// Handle swagger import if flag is set
	if *importSwagger != "" {
		err := RunSwaggerImporter(*configPath, *importSwagger)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Import failed: %v\n", err)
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
			fmt.Fprintf(os.Stderr, "Error: Configuration file not found at: %s\n", *configPath)
			os.Exit(1)
		}
	}

	fmt.Printf("Starting code generation...\nConfig: %s\nOutput Directory: %s\n\n", *configPath, *outputDir)

	gen := NewGenerator(*configPath, *outputDir)
	if err := gen.Generate(); err != nil {
		fmt.Fprintf(os.Stderr, "Generation failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("\nMCP Server generated successfully!")
}

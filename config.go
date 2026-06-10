package main

type Config struct {
	Server   ServerConfig   `yaml:"server"`
	Database DatabaseConfig `yaml:"database"`
	APIs     []APIConfig    `yaml:"apis"`
}

type ServerConfig struct {
	Name        string `yaml:"name"`
	Version     string `yaml:"version"`
	Description string `yaml:"description"`
}

type DatabaseConfig struct {
	DSN     string        `yaml:"dsn"`
	Queries []QueryConfig `yaml:"queries"`
}

type QueryConfig struct {
	Name        string        `yaml:"name"`
	Description string        `yaml:"description"`
	SQL         string        `yaml:"sql"`
	Params      []ParamConfig `yaml:"params"`
}

type ParamConfig struct {
	Name        string `yaml:"name"`
	Type        string `yaml:"type"` // "string", "integer", "number", "boolean"
	Description string `yaml:"description"`
	Required    bool   `yaml:"required"`
}

type APIConfig struct {
	Name         string              `yaml:"name"`
	SwaggerURL   string              `yaml:"swagger_url"`
	IncludePaths map[string][]string `yaml:"include_paths"` // Map path -> list of methods
}

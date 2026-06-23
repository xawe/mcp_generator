package config

import "strings"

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

// CleanToolName sanitizes a string to be a valid Go identifier.
func CleanToolName(name string) string {
	name = strings.ReplaceAll(name, "-", "_")
	name = strings.ReplaceAll(name, ".", "_")
	name = strings.ReplaceAll(name, " ", "_")

	var sb strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			if sb.Len() == 0 && r >= '0' && r <= '9' {
				sb.WriteByte('_')
			}
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

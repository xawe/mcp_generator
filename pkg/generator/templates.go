package generator

import "embed"

//go:embed templates/*
var templatesFS embed.FS

var (
	goModTemplate   string
	mainTemplate    string
	dbTemplate      string
	apiTemplate     string
	readmeTemplate  string
	dbTestTemplate  string
	apiTestTemplate string
)

func init() {
	goModTemplate = readTemplate("templates/go_mod.tmpl")
	mainTemplate = readTemplate("templates/main.tmpl")
	dbTemplate = readTemplate("templates/db.tmpl")
	apiTemplate = readTemplate("templates/api.tmpl")
	readmeTemplate = readTemplate("templates/readme.tmpl")
	dbTestTemplate = readTemplate("templates/db_test.tmpl")
	apiTestTemplate = readTemplate("templates/api_test.tmpl")
}

func readTemplate(path string) string {
	bytes, err := templatesFS.ReadFile(path)
	if err != nil {
		panic("failed to read embedded template " + path + ": " + err.Error())
	}
	return string(bytes)
}

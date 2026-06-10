# Plano de Melhoria: Servidor MCP Gerado

Este documento detalha o plano de ação técnico para elevar a qualidade do servidor de código gerado pelo **Go MCP Generator** de um **MVP/Bootstrap** para um estado **Production Ready** (Pronto para Produção). 

Os tópicos abordados focam em **Segurança (Configurações/Segredos)**, **Resiliência (Banco de Dados/HTTP Client)** e **Observabilidade (Logs Estruturados)**.

As instruções a seguir estão formatadas com trechos de código e buscas exatas para que a implementação possa ser executada facilmente por um modelo de LLM mais simples ou um agente autônomo.

---

## 🛠️ Resumo das Alterações por Arquivo de Template

| Fase | Objetivo | Arquivo de Origem | Tipo de Modificação |
| :--- | :--- | :--- | :--- |
| **Fase 1** | Suporte a Variáveis de Ambiente para Banco de Dados | `templates/main.tmpl` | Código Go |
| **Fase 2** | Ajuste do Pool de Conexões (Resiliência) | `templates/db.tmpl` | Imports e Código Go |
| **Fase 3** | Injeção Dinâmica de Token de Autenticação nas APIs | `templates/api.tmpl` | Variáveis de Loop e Código Go |
| **Fase 4** | Mecanismo de Retentativa (Retry/Backoff) no HTTP Client | `templates/api.tmpl` | Código Go |
| **Fase 5** | Logging Estruturado com `log/slog` | Vários arquivos (`main.tmpl`, `db.tmpl`, `api.tmpl`) | Logs estruturados via `Stderr` |

---

## 📋 Fase 1: Suporte a Variáveis de Ambiente para Banco de Dados

### Objetivo
Evitar credenciais estáticas (*hardcoded*) no código gerado. O servidor deve buscar a DSN do banco de dados na variável de ambiente `DATABASE_DSN`. Caso não esteja configurada, deve usar o valor padrão definido no arquivo de configuração do gerador.

### Alterações em `templates/main.tmpl`
**Onde alterar:** Na seção de inicialização do banco de dados.

**Código Original:**
```go
	// 2. Initialize Database if configured
	{{if .HasDatabase}}
	db, err := initDB("{{.DatabaseDSN}}")
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()
```

**Código Proposto (Substituição):**
```go
	// 2. Initialize Database if configured
	{{if .HasDatabase}}
	dsn := os.Getenv("DATABASE_DSN")
	if dsn == "" {
		dsn = "{{.DatabaseDSN}}"
	}
	db, err := initDB(dsn)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()
```

---

## 📋 Fase 2: Ajuste do Pool de Conexões do MySQL (Resiliência)

### Objetivo
Configurar limites seguros para o pool de conexões do MySQL a fim de evitar vazamento de memória ou esgotamento de conexões abertas no servidor de banco de dados.

### Alterações em `templates/db.tmpl`
**Onde alterar:** Adicionar a biblioteca `"time"` aos imports e ajustar a função `initDB`.

**Imports - Original:**
```go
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
```

**Imports - Proposto:**
```go
import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)
```

**Função `initDB` - Original:**
```go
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
```

**Função `initDB` - Proposta:**
```go
func initDB(dsn string) (*sql.DB, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	
	// Configurações recomendadas para ambiente de produção
	db.SetMaxOpenConns(25)                 // Limite máximo de conexões abertas simultâneas
	db.SetMaxIdleConns(25)                 // Limite máximo de conexões ociosas mantidas no pool
	db.SetConnMaxLifetime(5 * time.Minute) // Tempo de vida útil máximo de uma conexão
	db.SetConnMaxIdleTime(3 * time.Minute) // Tempo máximo que uma conexão pode ficar ociosa
	
	if err := db.Ping(); err != nil {
		return nil, err
	}
	return db, nil
}
```

---

## 📋 Fase 3: Injeção Dinâmica de Token de Autenticação nas APIs

### Objetivo
Permitir que chaves de API sejam injetadas dinamicamente a partir do ambiente seguindo a convenção `<API_NAME>_API_KEY` (em letras maiúsculas). Por padrão, o cabeçalho gerado será `Authorization: Bearer <TOKEN>`.

### Alterações em `templates/api.tmpl`

**1. Definindo a variável do Loop Principal:**
Precisamos capturar o nome do grupo da API dentro do loop interno. Mude a chamada inicial de `range`.

**Original:**
```go
{{range .APIs}}
{{range .Tools}}
func handleAPI_{{.ToolName}}() server.ToolHandlerFunc {
```

**Proposto:**
```go
{{range $api := .APIs}}
{{range .Tools}}
func handleAPI_{{.ToolName}}() server.ToolHandlerFunc {
```

*(Faça o mesmo ajuste na linha de registro das rotas mais acima, de `{{range .APIs}}` para `{{range $api := .APIs}}` caso necessário, embora a injeção do token ocorra na geração da função de controle).*

**2. Inserindo a lógica de Autenticação no cabeçalho:**
Encontre a criação da requisição HTTP e insira a verificação de token logo em seguida.

**Original:**
```go
		// Create request
		req, err := http.NewRequestWithContext(ctx, method, reqURL.String(), bodyReader)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to create HTTP request: %v", err)), nil
		}

		// Set content type if body is present
		if bodyReader != nil {
			req.Header.Set("Content-Type", "application/json")
		}
```

**Proposto:**
```go
		// Create request
		req, err := http.NewRequestWithContext(ctx, method, reqURL.String(), bodyReader)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("failed to create HTTP request: %v", err)), nil
		}

		// Set content type if body is present
		if bodyReader != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		// Injeção de autenticação (Bearer Token) a partir de variáveis de ambiente
		apiKeyEnvName := strings.ToUpper("{{$api.Name}}") + "_API_KEY"
		if apiKey := os.Getenv(apiKeyEnvName); apiKey != "" {
			req.Header.Set("Authorization", "Bearer " + apiKey)
		}
```

---

## 📋 Fase 4: Retentativas (Retries & Backoff) no HTTP Client

### Objetivo
APIs externas podem falhar momentaneamente devido a instabilidades de rede ou sobrecargas temporárias. O servidor gerado tentará refazer a requisição até 3 vezes caso ocorra um erro de conexão ou o status retornado seja `5xx` (Internal Server Error).

### Alterações em `templates/api.tmpl`
**Onde alterar:** Substituir a execução direta da requisição (`httpClient.Do`) por uma lógica estruturada de repetição e atraso linear.

**Original:**
```go
		// Execute request
		resp, err := httpClient.Do(req)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("API request failed: %v", err)), nil
		}
		defer resp.Body.Close()
```

**Proposto:**
```go
		// Execute request with up to 3 retries and basic linear backoff
		var resp *http.Response
		var reqErr error
		for attempt := 1; attempt <= 3; attempt++ {
			resp, reqErr = httpClient.Do(req)
			if reqErr == nil && resp.StatusCode < 500 {
				break
			}
			
			// Log de falha temporária no stderr
			fmt.Fprintf(os.Stderr, "Attempt %d failed for API tool: %v\n", attempt, reqErr)
			
			if attempt < 3 {
				time.Sleep(time.Duration(attempt) * time.Second)
			}
		}
		if reqErr != nil {
			return mcp.NewToolResultError(fmt.Sprintf("API request failed after 3 attempts: %v", reqErr)), nil
		}
		defer resp.Body.Close()
```

---

## 📋 Fase 5: Logs Estruturados com a biblioteca padrão `log/slog`

### Objetivo
A biblioteca `log/slog` (incluída no Go 1.21+) permite que logs de depuração e execução sejam emitidos como JSON estruturado no fluxo de saída de erros (`os.Stderr`). Isso garante a integridade do protocolo MCP (que roda estritamente sobre `Stdout` e `Stdin`) ao mesmo tempo que facilita a integração com agregadores de log de produção (como Datadog, ELK, Prometheus Grafana Loki).

### Passo 1: Ajustes em `templates/main.tmpl`

**Imports - Proposto:**
Substitua os imports adicionando `"log/slog"`:
```go
import (
	"fmt"
	"log"
	"log/slog"
	"os"

	"github.com/mark3labs/mcp-go/server"
)
```

**Configuração do Logger global no `main()`:**
Adicione a inicialização do slog handler JSON logo na primeira linha do `main()`:
```go
func main() {
	// Inicializar logger estruturado direcionado para Stderr
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	// 1. Initialize MCP Server
	s := server.NewMCPServer(
		"{{.ServerName}}",
		"{{.ServerVersion}}",
		server.WithLogging(),
	)
```

E altere o print final de inicialização:
```diff
-	fmt.Fprintln(os.Stderr, "Starting MCP server on stdio...")
+	slog.Info("Starting MCP server on stdio")
```

### Passo 2: Ajustes em `templates/db.tmpl`
1. Adicione `"log/slog"` na lista de imports do arquivo.
2. Altere o log da query SQL:

**Original:**
```go
		fmt.Fprintf(os.Stderr, "Executing SQL query for tool {{.Name}}: %s with args %v\n", sqlQuery, sqlArgs)
```

**Proposto:**
```go
		slog.Info("Executing SQL query for database tool", 
			"tool", "{{.Name}}", 
			"query", sqlQuery, 
			"args", fmt.Sprintf("%v", sqlArgs),
		)
```

### Passo 3: Ajustes em `templates/api.tmpl`
1. Adicione `"log/slog"` na lista de imports do arquivo.
2. Altere os logs de depuração HTTP:

**Original:**
```go
		fmt.Fprintf(os.Stderr, "Calling API: %s %s\n", method, reqURL.String())
```

**Proposto:**
```go
		slog.Info("Calling external API", 
			"tool", "{{.ToolName}}", 
			"method", method, 
			"url", reqURL.String(),
		)
```

E altere o log de erro temporário na fase 4:
```diff
-			fmt.Fprintf(os.Stderr, "Attempt %d failed for API tool: %v\n", attempt, reqErr)
+			slog.Warn("Temporary API request failure", "attempt", attempt, "tool", "{{.ToolName}}", "error", reqErr)
```

---

## 🧪 Como Validar a Implementação

Uma vez que as alterações nos templates em `templates/*.tmpl` tenham sido feitas, o gerador embutirá automaticamente o novo código no binário do gerador na próxima compilação.

Para garantir que o código gerado está perfeitamente funcional:
1. Recompile o gerador:
   ```bash
   go build -o mcp-generator .
   ```
2. Execute a geração de código com uma configuração de teste (ex: `test_config.yaml`):
   ```bash
   ./mcp-generator -config test_config.yaml -output ./test-output
   ```
3. Navegue até a pasta de saída e rode a validação do Go:
   ```bash
   cd ./test-output
   go mod tidy
   go test -v ./...
   ```
4. Se todos os testes passarem (`PASS`), as melhorias de resiliência e compilação do servidor de produção estão prontas!

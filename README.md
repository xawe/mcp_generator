# MCP Server Generator

Este é um gerador de servidores **Model Context Protocol (MCP)** em Go. Ele permite gerar automaticamente servidores MCP a partir de consultas SQL em banco de dados MySQL e especificações de APIs REST via Swagger/OpenAPI.

---

## 🚀 Como Executar

O gerador suporta dois fluxos principais de execução: a **importação interativa** de APIs e a **geração automática** do código do servidor.

### 1. Importação Interativa de API (Swagger/OpenAPI)
Você pode importar rotas de uma especificação Swagger de forma interativa. O comando busca a especificação, lista todas as rotas e métodos disponíveis e permite selecionar quais importar para seu arquivo de configuração.

```bash
go run . -config test_config.yaml -import-swagger <URL_OU_CAMINHO_LOCAL>
```

**Exemplo:**
```bash
go run . -config test_config.yaml -import-swagger https://petstore.swagger.io/
```

- **Como selecionar rotas:**
  - Digite os números desejados separados por vírgula (ex: `1,3,5`).
  - Digite intervalos de números (ex: `1-5,7-9`).
  - Digite `all` para importar todas as rotas ou `none` para cancelar.
- Ao finalizar, o gerador perguntará se você deseja rodar a geração do servidor imediatamente.

### 2. Geração do Servidor MCP
Para gerar o código-fonte do servidor MCP a partir de uma configuração existente (definida no arquivo YAML):

```bash
go run . -config <caminho_do_config.yaml> -output <diretorio_de_saida>
```

**Exemplo:**
```bash
go run . -config test_config.yaml -output ./generated-server
```

---

## 🛠️ Estrutura do Arquivo de Configuração (`config.yaml`)

O arquivo de configuração especifica o nome do servidor, configurações de banco de dados e as APIs integradas.

```yaml
server:
  name: "nome-do-servidor-mcp"
  version: "1.0.0"
  description: "Descrição opcional do servidor"

# Opcional: Integração com banco de dados MySQL
database:
  dsn: "usuario:senha@tcp(127.0.0.1:3306)/nome_do_banco"
  queries:
    - name: "get_users"
      description: "Retorna usuários ativos por status e idade mínima"
      sql: "SELECT id, name, email FROM users WHERE status = ? AND age >= ?"
      params:
        - name: "status"
          type: "string"
          description: "Status do filtro"
          required: true
        - name: "min_age"
          type: "integer"
          description: "Idade mínima"
          required: false

# Opcional: Integração com APIs externas
apis:
  - name: "petstore"
    swagger_url: "https://petstore.swagger.io/v2/swagger.json"
    include_paths:
      "/pet/{petId}":
        - get
      "/store/inventory":
        - get
```

---

## 📂 Executando o Servidor MCP Gerado

Uma vez que o servidor MCP tenha sido gerado com sucesso no diretório de saída:

1. Acesse a pasta gerada:
   ```bash
   cd ./generated-server
   ```
2. Inicialize o servidor:
   ```bash
   go run .
   ```

# codeway-mcp

> Gerenciador e gateway de servidores MCP em binário único (Go), leve e resiliente, com operação exclusiva em **One-Shot Pipeline** e interface desktop moderna.

## ✨ Destaques

- **One-Shot Pipeline Exclusivo:** Descoberta sob demanda via `search_tools` e orquestração multi-step em sandbox JS/TS isolada (`goja` + `esbuild`) — sem entupir o contexto da LLM com centenas de schemas
- **Múltiplas Instâncias:** Um servidor cadastrado uma vez pode derivar `N` instâncias independentes (ex.: `sqlserver/banco-a`, `sqlserver/banco-b`)
- **Lazy Start & Always-On:** Instâncias sobem sob demanda e hibernam após ociosidade configurável
- **CodewayMCP - Desktop:** SPA React embutida no binário com Dashboard, Playground One-Shot Pipeline, inspetor de Tools, matriz de Perfis e Logs em tempo real
- **System Tray (Windows):** Ícone na bandeja com menu de contexto para abrir/reiniciar/encerrar
- **CLI Completa:** Todos os comandos disponíveis via terminal para automação e scripting
- **Extração via IA:** Interpreta READMEs do GitHub ou páginas de documentação usando API compatível com OpenAI e gera a configuração do servidor automaticamente

## 📦 Build

```bash
# Pré-requisito: Go 1.22+ e Node 18+
cd web && npm install && npm run build && cd ..
# CLI (console)
CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/codeway-mcp.exe ./cmd/codeway-mcp
# Desktop (Windows, sem janela de console)
CGO_ENABLED=0 go build -ldflags="-s -w -H windowsgui" -o bin/codeway-mcp-desktop.exe ./cmd/codeway-mcp-desktop
```

O build do frontend (React + CodeMirror 6) gera os arquivos em `internal/webui/dist/`, que são embutidos no binário Go via `//go:embed`.

### Executáveis

| Arquivo | Tipo | Uso |
|---|---|---|
| `codeway-mcp-desktop.exe` | GUI (sem console) | Duplo clique: inicia o daemon, o ícone na bandeja e a janela |
| `codeway-mcp.exe` | CLI (console) | Todos os comandos no terminal (`serve`, `server`, `profile`, ...) |

### Ícone

O ícone fica em `assets/icon.png` (fonte) e `assets/icon.ico` (multi-tamanho, 16–256 px).
O ícone do Explorer vem dos arquivos `rsrc_windows_amd64.syso` em cada `cmd/*`, gerados com
[go-winres](https://github.com/tc-hib/go-winres) a partir de `cmd/*/winres/winres.json`:

```bash
go install github.com/tc-hib/go-winres@latest
cd cmd/codeway-mcp-desktop && go-winres make --arch amd64
```

O ícone da bandeja é embutido de `internal/desktop/icon.ico` (o `systray` exige `.ico` no Windows).

## 🚀 Uso Rápido

### Desktop (Windows)

Dê duplo clique em `codeway-mcp-desktop.exe` (ou rode `codeway-mcp.exe desktop` no terminal).

Abre a interface CodewayMCP - Desktop no Edge em modo app e cria um ícone na Bandeja do Sistema.
Como o executável não tem console, o diagnóstico fica em `%APPDATA%\codeway-mcp\logs\desktop.log`.

### Headless (Linux/Windows)

```bash
./bin/codeway-mcp.exe serve
# Gateway One-Shot Pipeline: http://127.0.0.1:3847/mcp/<perfil>
# Admin API / UI:    http://127.0.0.1:3848/
```

### Adicionar Servidor via URL (IA)

```bash
# Configura a API de IA (uma vez)
./bin/codeway-mcp.exe ai config --base-url https://api.openai.com/v1 --api-key sk-... --model gpt-4o-mini

# Extrai servidor de um README do GitHub
./bin/codeway-mcp.exe server add-url https://github.com/modelcontextprotocol/servers/tree/main/src/postgres

# Ou dry-run para apenas visualizar o JSON extraído
./bin/codeway-mcp.exe server add-url https://github.com/... --dry-run
```

### Conectar Cliente MCP

```bash
# Gera snippet JSON para clientes como Claude Desktop, Cursor, etc.
./bin/codeway-mcp.exe profile snippet default
```

Saída:
```json
{
  "mcpServers": {
    "manager-default": {
      "type": "streamable-http",
      "url": "http://127.0.0.1:3847/mcp/default"
    }
  }
}
```

## 🖥️ Interface Desktop

A interface CodewayMCP - Desktop inclui:

- **Dashboard:** KPIs, gráficos de chamadas por servidor e atividade recente
- **Servidores & Instâncias:** Lista mestre-detalhe, edição de config, múltiplas instâncias, Run Tool direto
- **Perfis & Vínculos:** Matriz de checkboxes servidor×perfil, snippet de conexão em 1 clique
- **One-Shot Pipeline Playground:** Busca de tools, editor JS/TS com CodeMirror 6, execução na sandbox com traces
- **Logs & Sessões:** Stream SSE em tempo real, filtros por perfil/servidor/tipo
- **Runtimes & Ajustes:** Diagnóstico de executáveis no PATH, configuração de IA, backup/restore

## 📋 Comandos CLI

```
codeway-mcp serve              # Daemon headless
codeway-mcp desktop            # Desktop + System Tray (Windows)
codeway-mcp status             # Status do daemon e instâncias

codeway-mcp server list        # Lista servidores
codeway-mcp server add <name>  # Cadastra servidor manualmente
codeway-mcp server add-url <url>  # Extrai config de URL via IA
codeway-mcp server import --file <json>  # Importa JSON flexível
codeway-mcp server start|stop|refresh <name> [instance]
codeway-mcp server inspect <name> [instance]  # Catálogo + assinatura TS
codeway-mcp server run-tool <server> <tool> --args '{...}'

codeway-mcp instance add <server> <instance>
codeway-mcp instance remove <server> <instance>

codeway-mcp profile list
codeway-mcp profile create <name> --server srv1 --server srv2/inst
codeway-mcp profile delete <name>
codeway-mcp profile snippet <name>

codeway-mcp ai show
codeway-mcp ai config --base-url ... --api-key ... --model ...

codeway-mcp search [query] --profile <name>
codeway-mcp exec --profile <name> --code "return servidor.tool({...})"
codeway-mcp logs --follow --profile <name>

codeway-mcp config export
codeway-mcp config import --file backup.json

codeway-mcp connect --profile <name>  # Ponte stdio <-> Gateway HTTP

codeway-mcp version            # Versão atual
codeway-mcp update check       # Verifica nova versão no GitHub Releases
codeway-mcp update apply       # Baixa e substitui o executável
```

## 🏷️ Release

O workflow `.github/workflows/release.yml` publica uma versão sempre que uma tag `vX.Y.Z` é enviada:

```bash
git tag v0.2.3
git push origin v0.2.3
```

Ele roda os testes, compila o frontend e os binários (CLI, Desktop e Linux) com a versão da tag,
gera o instalador Inno Setup e cria o GitHub Release com notas automáticas.
Para recompilar uma tag existente, use **Actions → Release → Run workflow** informando a tag.

## 🧪 Testes

```bash
CGO_ENABLED=0 go test -v ./...
```

## 📂 Estrutura do Projeto

```
cmd/codeway-mcp/         # Entrypoint CLI (console)
cmd/codeway-mcp-desktop/ # Entrypoint Desktop (GUI, -H windowsgui)
assets/                  # Ícone (png/ico)
internal/
  adminapi/          # REST API + SSE (localhost only)
  aiextract/         # Extração de config via OpenAI-compatible API
  cli/               # Comandos Cobra
  codemode/          # Sandbox JS/TS (goja + esbuild), search_tools, signatures
  config/            # Store JSON (servers, profiles, settings)
  desktop/           # System Tray Windows (getlantern/systray) + janela Edge --app
  domain/            # Tipos compartilhados
  gateway/           # Gateway MCP HTTP (Streamable-HTTP)
  logstore/          # SQLite de auditoria
  mcpproto/          # Cliente MCP stdio/SSE
  supervisor/        # Gerenciamento de processos, lazy start
  webui/             # Embed do SPA (//go:embed dist)
web/                 # Frontend React + Vite + CodeMirror 6
prototypes/          # Protótipos HTML de UI (referência)
test/                # Testes E2E
```

## 📄 Licença

MIT

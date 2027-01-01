# codeway-mcp

🌐 [English](README.md) | **Português (BR)**

> Gerenciador e gateway de servidores MCP em binário único (Go), leve e resiliente, com operação exclusiva em **Code Mode** e interface desktop moderna.

🌐 **Site Oficial:** [naskighi.github.io/codeway-mcp](https://naskighi.github.io/codeway-mcp/)

[![Preview da interface CodewayMCP Desktop](docs/assets/dashboard-preview.jpg)](https://naskighi.github.io/codeway-mcp/)

## ✨ Destaques

- **Code Mode Exclusivo:** Descoberta sob demanda via `search_tools` e orquestração multi-step em sandbox JS/TS isolada (`goja` + `esbuild`) — sem entupir o contexto da LLM com centenas de schemas
- **Múltiplas Instâncias:** Um servidor cadastrado uma vez pode derivar `N` instâncias independentes (ex.: `sqlserver/banco-a`, `sqlserver/banco-b`)
- **Lazy Start & Always-On:** Instâncias sobem sob demanda e hibernam após ociosidade configurável
- **CodewayMCP - Desktop:** SPA React embutida no binário com Dashboard, Playground Code Mode, inspetor de Tools, matriz de Perfis e Logs em tempo real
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
# Gateway Code Mode: http://127.0.0.1:3847/mcp/<perfil>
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
- **Code Mode Playground:** Busca de tools, editor JS/TS com CodeMirror 6, execução na sandbox com traces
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

### Reiniciar após atualizar
Após atualizar, reinicie o processo para aplicar a nova versão. Em **Configurações → Sistema → Atualizações**, o botão **Reiniciar agora** reinicia o CodewayMCP sem fechar a janela (a interface reconecta e recarrega automaticamente). Já **Reiniciar servidores** reinicia apenas as instâncias MCP. Endpoint equivalente: `POST /api/system/self-restart`.

- **Desktop / binário avulso (padrão):** uma cópia nova do executável é iniciada em segundo plano, espera as portas serem liberadas e assume no lugar do processo antigo.
- **Docker / systemd:** o processo só encerra e o gerenciador o inicia de novo (detectado por `/.dockerenv` ou `INVOCATION_ID`). Use uma política de reinício (`restart: unless-stopped`, `Restart=always`).
- Para forçar o modo, defina `CODEWAY_RESTART_MODE=respawn` ou `CODEWAY_RESTART_MODE=exit`.

## 🔐 Segredos em cofres (Infisical e outros)

Em vez de gravar tokens no `servers.json`, use **referências** nos valores de `env`, `args`, `headers` e `url`:

| Sintaxe | Origem |
| :--- | :--- |
| `${VAR}` | Variável de ambiente do processo (vazio se não existir) |
| `${infisical:/pasta/CHAVE}` | Cofre `infisical`, ambiente padrão do provedor |
| `${infisical:dev@/pasta/CHAVE}` | Cofre `infisical`, ambiente `dev` |

`${VAR}` resolve **somente** pelo ambiente do processo; apenas `${provedor:...}` consulta um cofre. Uma referência a cofre que não resolve (provedor ausente, segredo inexistente, cofre fora do ar) **impede a instância de iniciar** e aparece no status dela, em vez de subir com valor vazio.

### Configurar um provedor
Em **Configurações → Segurança & Cofres** (ou no `settings.json`, chave `secretProviders`):

```json
{
  "secretProviders": {
    "infisical": {
      "type": "infisical",
      "siteUrl": "https://secrets.exemplo.com",
      "projectId": "<id-do-projeto>",
      "environment": "prod",
      "clientId": "${INFISICAL_CLIENT_ID}",
      "clientSecret": "${INFISICAL_CLIENT_SECRET}"
    },
    "op": { "type": "exec", "command": "op", "args": ["read", "{ref}"] }
  }
}
```

- O **nome** do provedor é o prefixo da referência (`${infisical:...}`, `${op:...}`).
- `clientId`/`clientSecret` do Infisical aceitam valor literal (mascarado na API e na UI) ou `${VAR}`. **Não** aceitam referência a cofre (seria circular), e a validação rejeita isso.
- `type: "exec"` roda o comando configurado **sem shell**, troca `{ref}` nos argumentos pela referência e lê o valor da saída padrão. Serve para 1Password (`op`), Bitwarden (`bw`), Vault, Azure etc. Tem o mesmo nível de confiança de cadastrar um servidor `stdio`.
- Os valores resolvidos ficam só em memória (cache de 5 min por padrão, `cacheTtlSec`). Se o cofre cair, o último valor lido há menos de 1 hora continua valendo.
- A chave da IA de cadastro (`ai.apiKey`) também aceita `${VAR}` e `${provedor:...}`.
- Referências aparecem em texto claro na UI e na API; valores literais são mascarados.
- Para aplicar um segredo alterado no cofre, reinicie a instância depois do fim do cache.

API: `POST /api/secret-providers/{nome}/test` (testa a conexão) e `GET /api/secret-providers/{nome}/keys?path=/pasta&env=prod` (lista **apenas nomes** de chaves).

---

## 🧭 Explorar MCPs (Registries)

A tela **Explorar** pesquisa servidores em registries compatíveis com a API oficial do [MCP Registry](https://registry.modelcontextprotocol.io) (v0.1) e os adiciona ao CodewayMCP.

- **Registries:** em **Configurações → Registries**. O registry oficial já vem cadastrado e é possível adicionar registries próprios ou privados (com headers que aceitam valor, `${VAR}` ou cofre), além de ativar, desativar e testar conexões.
- **Busca:** lista só a versão mais recente de cada servidor, com filtro por tipo (remoto, npm, PyPI, Docker) e paginação.
- **Instalação:** cada servidor mostra as formas de execução publicadas, e o comando completo fica visível para revisão antes de adicionar.
  - Remoto (`streamable-http`/`sse`) → servidor HTTP, com os headers declarados.
  - npm → `npx -y pacote@latest` · PyPI → `uvx pacote@latest` (sempre a versão mais recente).
  - Docker → `docker run -i --rm ... imagem:tag` (usa a tag publicada no registry, porque muitas imagens não publicam `:latest`).
  - Placeholders `{nome}` de argumentos, headers e URL viram `${NOME}` no Env da instância, para preencher com valor, variável ou cofre.
  - Pacotes `mcpb` e transportes não suportados aparecem desabilitados, com o motivo.

### Catálogos em arquivo
Além de registries v0.1, também é possível cadastrar um **catálogo** (tipo "Catálogo" em Configurações → Registries). O formato é detectado automaticamente:

- **JSON ou YAML com `server.json`:** uma lista, `{ "servers": [...] }` ou a mesma forma da API v0.1. Gera as mesmas opções de instalação do registry.
- **JSON ou YAML com `mcpServers`** (formato dos clientes MCP, aceita comentários): cada entrada vira um servidor pronto para revisar.
- **Markdown** (listas "awesome", como `punkpeye/awesome-mcp-servers`): cada item `- [nome](link) - descrição` vira um servidor, com a seção como categoria. Comandos `npx`/`uvx`/`docker` em código inline viram opção de instalação. Sempre há a opção **Cadastro via IA**, que abre o cadastro por URL com o link do item.
- Links do GitHub são convertidos para o arquivo bruto. Um link de repositório (`github.com/dono/repo`) lê o `README.md`.
- O arquivo é baixado uma vez e fica em cache por 10 minutos. Busca e paginação são feitas localmente.

API: `GET /api/registries/{id}/servers?search=&cursor=`, `GET /api/registries/{id}/server?name=&version=latest` e `POST /api/registries/{id}/test`.

---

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
docs/                    # Site estático (GitHub Pages)
installer/               # Script Inno Setup (Windows)
internal/
  adminapi/          # REST API + SSE (localhost / LAN controlada)
  aiextract/         # Extração de config via OpenAI-compatible API
  cli/               # Comandos Cobra
  codemode/          # Sandbox JS/TS (goja + esbuild), search_tools, signatures
  config/            # Store JSON (servers, profiles, settings) e backup criptografado
  desktop/           # System Tray Windows (getlantern/systray) + janela Edge --app
  domain/            # Tipos compartilhados e mascaramento de segredos
  gateway/           # Gateway MCP HTTP (Streamable-HTTP)
  httpguard/         # Proteção de Host/Origin/IP para a API e UI
  i18n/              # Localização PT-BR / EN
  logstore/          # SQLite de auditoria
  mcpproto/          # Cliente MCP stdio/SSE/Streamable-HTTP
  netguard/          # Validação de rede/SSRF
  oauth/             # Autenticação OAuth para servidores remotos
  registry/          # Cliente de MCP Registries (v0.1) e catálogos
  secrets/           # Resolução de segredos em cofres (Infisical / exec)
  selfrestart/       # Reinício automático do próprio processo
  supervisor/        # Gerenciamento de processos, lazy start
  updater/           # Verificação e atualização via GitHub Releases
  webui/             # Embed do SPA (//go:embed dist)
web/                 # Frontend React + Vite + CodeMirror 6
prototypes/          # Protótipos HTML de UI (referência)
test/                # Testes E2E
```

## 📄 Licença

MIT

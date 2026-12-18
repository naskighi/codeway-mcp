# Roadmap de Evolução: Modo Cloud & Federação (Remote Peer)

> **Status:** Ideia registrada para evolução futura do **CodewayMCP**  
> **Objetivo:** Permitir rodar uma instância **CodewayMCP Cloud** compartilhada e segura, conectada de forma nativa a instâncias **CodewayMCP Local** (Edge) via **Federação (Remote Peer)**.

---

## 1. Visão Arquitetural (Cloud Hub + Local Edge)

```text
Agente Local (IDE / CLI)
   │
   ▼  MCP One-Shot Pipeline (127.0.0.1:3847)
┌────────────────────────────────────────┐
│ CodewayMCP Local (Edge)                │
│  ├─ chrome-devtools (local)            │
│  ├─ arquivos / bancos locais           │
│  └─ Remote Peer ──► HTTPS + Bearer ────┼──► ┌──────────────────────────────────────┐
└────────────────────────────────────────┘    │ CodewayMCP Cloud (VPS / Coolify)       │
                                              │  ├─ Login Web (Admin UI)               │
Agente Remoto (Mobile / CI / Cloud) ─────────►│  ├─ Bearer Token por Perfil            │
                                              │  └─ MCPs compartilhados (Jira, SaaS…)  │
                                              └──────────────────────────────────────┘
```

O agente local conversa apenas com **um** endpoint (`CodewayMCP Local`), mas enxerga e orquestra no mesmo script **One-Shot Pipeline** tanto ferramentas locais quanto ferramentas hospedadas na Cloud.

---

## 2. Por que "Remote Peer / Federação" em vez de MCP comum?

Se o CodewayMCP Local apenas cadastrasse o CodewayMCP Cloud como um servidor `streamable-http` comum, o Cloud exporia apenas `search_tools` e `execute`. Isso criaria uma **dupla sandbox** ("One-Shot dentro de One-Shot"), impedindo o agente local de chamar `cloud_jira.search_issues(...)` e `chrome_devtools.click(...)` no mesmo nível.

Com **Federação nativa**:
1. O Local configura um **Remote Peer** (`url`, `bearerToken`, `prefixo` opcional).
2. Durante `search_tools` (e no Playground), o Local consulta o catálogo autorizado do Peer remoto (tools, resources e prompts daquele token/perfil) e os expõe como **namespaces de primeira classe**.
3. Durante `execute`, chamadas para servidores do Peer remoto são encaminhadas diretamente para o Cloud (preservando tipagem, `outputSchema`, `resources` e `prompts`).

---

## 3. Requisitos Técnicos

### A. Modo Cloud Seguro (`codeway-mcp serve`)
- **Bind configurável:** flag/env `--host 0.0.0.0` (ou `--allow-remote`) liberando os guards `localhostOnly` / `localhostGuard` apenas quando configurado explicitamente.
- **Autenticação no Gateway MCP:** Bearer Token obrigatório por perfil (`Authorization: Bearer <token>`), permitindo múltiplos agentes com escopos isolados.
- **Login na Interface Web / Admin API:** usuário/senha (ou OIDC) com sessão por cookie `HttpOnly`, rate limit e mascaramento estrito de segredos na API.
- **Segredos em repouso:** suporte a referências `${ENV_VAR}` em `env`/`headers` no `servers.json` (integração natural com Docker/Coolify/Infisical) em vez de texto plano.
- **OAuth 2.1 público:** rota `/api/oauth/callback` usando a URL pública configurada no servidor (`--public-url`), substituindo `127.0.0.1:0` quando em modo Cloud.
- **Empacotamento:** `Dockerfile` multi-stage (Go + Node/uvx opcionais) com volume persistente em `/data`.

### B. Federação no CodewayMCP Local
- **Config de Peer:** lista `peers` no `config` com `name`, `url`, `token`, `prefix` (ex.: `cloud`), `enabled` e cache de catálogo.
- **Resolução de colisões:** se existir servidor com mesmo nome no Local e no Cloud, aplicar prefixo (`<peer>_<server>`) ou expor como instância federada (`<server>.with("cloud/<inst>")`).
- **Isolamento de privilégios:** o Local nunca herda `selfManagement: admin` do Cloud automaticamente; o alcance é estritamente limitado ao perfil associado ao Bearer Token configurado.
- **Resiliência & Latência:** timeout dedicado por chamada remota, circuit-breaker/status offline claro quando o Cloud estiver inacessível, sem travar as ferramentas locais.

---

## 4. Fases Sugeridas de Implementação

1. **Fase 1 — Cloud Ready:** `--host`, `--allow-remote`, Bearer Token por perfil no Gateway, login na Admin UI, `${ENV_VAR}` para segredos e `Dockerfile`.
2. **Fase 2 — OAuth Público:** `/api/oauth/callback` configurável com `--public-url`.
3. **Fase 3 — Federação (Remote Peer):** cadastro de Peers no Local, mesclagem de catálogos no `search_tools`, proxy de `CallTool`/`ReadResource`/`GetPrompt` no `execute` e indicador de origem (`local` vs `peer`) na UI.

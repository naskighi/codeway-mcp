const LANG_STORAGE_KEY = "codeway_lang";
const SUPPORTED_LANGS = ["pt-BR", "en"];

const I18N = {
  "pt-BR": {
    meta: {
      title: "CodewayMCP — Gateway MCP & Code Mode em Binário Único",
      description:
        "Gateway MCP e gerenciador de servidores em binário único Go (~24 MB). Local-first ou Cloud-Ready com Code Mode em sandbox, perfis delegáveis e backup AES-256-GCM."
    },
    nav: {
      aria: "Navegação principal",
      codemode: "Code Mode",
      profiles: "Instâncias & Perfis",
      lifecycle: "Lazy Start & IA",
      features: "Recursos",
      download: "Download",
      cta: "Baixar"
    },
    hero: {
      pill: "Binário Único Go (~24 MB) · Local-First & Cloud-Ready · Licença MIT",
      title:
        'Conecte dezenas de servidores MCP.<br /><span class="gradient-text">Gaste uma fração dos tokens.</span>',
      sub:
        "<strong>CodewayMCP</strong> é um gateway e gerenciador de servidores MCP. Em vez de entupir o contexto da LLM com dezenas de schemas JSON, ele executa em <strong>Code Mode</strong> com TypeScript dentro de uma sandbox local.",
      ctaSim: "Ver Simulador Interativo",
      ctaWin: "⬇ Windows (.exe)",
      ctaLinux: "⬇ Linux (amd64)",
      ctaCli: ">_ Linha de Comando / Docker",
      compat: "Compatível com:"
    },
    sim: {
      eyebrow: "Simulador Pedagógico",
      title: "Por que o Code Mode muda tudo?",
      subtitle:
        "Escolha um cenário real abaixo e compare o modelo tradicional (despejo de schemas) com a execução em sandbox do CodewayMCP — e acompanhe a economia de tokens em tempo real no Dashboard.",
      tablistAria: "Cenários de simulação",
      scenarioSql: "Comparar SQL Prod vs Staging",
      scenarioIssues: "Cruzar Issues GitHub + Logs",
      replay: "↻ Repetir Animação",
      tradTitle: "Gateway Tradicional (Schema-Dump)",
      tradTag: "Alto Custo",
      oneTag: "-96% Tokens",
      metricTokens: "Tokens gastos",
      metricTrips: "Idas à LLM",
      metricLatency: "Latência"
    },
    prof: {
      eyebrow: "Instâncias & Perfis",
      title: "Cadastre 1 vez. Derive N instâncias e perfis.",
      subtitle:
        "Alterne entre os perfis abaixo para ver como o CodewayMCP isola instâncias, define permissões (incluindo delegação anti-escalation e Bearer tokens) e gera o snippet do cliente.",
      tablistAria: "Perfis de acesso",
      allowed: "Conectado ao perfil",
      blocked: "Oculto neste perfil",
      selfMgmtTitle: "Auto-Gerenciamento & Delegação",
      snippetTitle: "Snippet gerado em 1 clique",
      copyJson: "Copiar JSON",
      snippetDesc:
        "Cole no Claude Desktop, Cursor ou qualquer cliente Streamable-HTTP (ou use <code>codeway-mcp connect</code> para ponte stdio):"
    },
    life: {
      eyebrow: "Operação Inteligente",
      title: "RAM próxima de zero + Cadastro via URL",
      subtitle:
        "Teste o ciclo de vida sob demanda dos processos filhos e a extração automática de servidores via IA.",
      lazyTitle: "Lazy Start & Hibernação Automática",
      lazyDesc:
        "Cadastre 30 servidores sem pesar na memória. Cada instância só sobe na primeira chamada e hiberna após ociosidade configurável.",
      step1: "<strong>1. Idle</strong>0 MB RAM",
      step2: "<strong>2. Lazy Start</strong>~180ms",
      step3: "<strong>3. Ativo</strong>Executando",
      step4: "<strong>4. Hibernate</strong>Libera RAM",
      wakeBtn: "Simular Chamada MCP",
      sleepBtn: "Simular Ociosidade",
      aiTitle: "Extrator de Servidor via URL (IA)",
      aiDesc:
        "Cole um README do GitHub ou página de documentação. Qualquer API compatível com OpenAI gera a configuração pronta.",
      aiSelectAria: "Selecionar URL de exemplo",
      aiBtn: "Extrair Config",
      aiLoading: "// Lendo README e extraindo configuração via LLM...",
      messages: [
        "Estado atual: Hibernando · 0 MB de RAM consumidos.",
        "Primeira chamada recebida → Lazy Start subindo processo em ~180ms...",
        "Estado atual: Ativo · Processando chamadas MCP do Code Mode.",
        "Ociosidade detectada → Auto-Hibernate liberou RAM com segurança."
      ]
    },
    pillars: {
      eyebrow: "Arquitetura & Novos Recursos",
      title: "Pronto para desktop local ou nuvem",
      subtitle:
        "Segurança local-first por padrão, com suporte completo a deploy remoto, criptografia de segredos e observabilidade.",
      p1Title: "Localhost ou Cloud",
      p1Desc:
        "Bind padrão em <code>127.0.0.1</code> ou modo remoto (<code>--allow-remote</code>) com login Admin e Bearer Token por perfil.",
      p2Title: "Sandbox + Watchdog",
      p2Desc:
        "Scripts TypeScript transpilados com <code>esbuild</code> na VM <code>goja</code> com timeout, limite de chamadas e watchdog <code>MaxMemoryMB</code>.",
      p3Title: "Economia de Tokens + SSE",
      p3Desc:
        "Dashboard calcula a economia estimada de tokens em tempo real, com auditoria SQLite e streaming SSE.",
      p4Title: "Tray + CLI + HTTP+SSE",
      p4Desc:
        "Executável Windows com bandeja nativa, daemon headless e suporte a <code>stdio</code>, Streamable-HTTP e legado HTTP+SSE.",
      p5Title: "Docker & Deploy Remoto",
      p5Desc:
        "<code>Dockerfile</code> oficial multi-stage pronto para VPS ou Coolify, com volume persistente e rotação de tokens.",
      p6Title: "Backup AES-256-GCM",
      p6Desc:
        "Exporte e restaure configs com segredos (<code>Env</code>, <code>Headers</code>, <code>OAuth</code>) criptografados por senha na UI, API e CLI.",
      p7Title: "Perfis Delegáveis",
      p7Desc:
        "Roteamento dinâmico baseado em allowlist opcional com proteção anti-escalation entre agentes.",
      p8Title: "Auto-Update",
      p8Desc: "Verificação e atualização automática direta pelas releases do GitHub."
    },
    qs: {
      eyebrow: "Comece em 30 segundos",
      title: "Binário único, zero dependências",
      desc:
        "Baixe o executável pronto para Windows (com Desktop UI e System Tray), rode o daemon headless via CLI ou suba em Docker no modo Cloud.",
      btnRelease: "Baixar Release (GitHub)",
      btnDocs: "Ler Documentação",
      tablistAria: "Modo de instalação",
      copy: "Copiar",
      copied: "Copiado!",
      downloadsTitle: "Downloads Diretos",
      allReleases: "Ver todas as releases & checksums →",
      dlSetupTitle: "Windows Installer",
      dlRecommended: "Recomendado",
      dlSetupSub: "Instalador completo · 10.4 MB",
      dlDesktopTitle: "Windows Desktop",
      dlDesktopSub: "Portátil GUI + Tray · 25.2 MB",
      dlWinCliTitle: "Windows CLI",
      dlWinCliSub: "Terminal / Automação · 25.2 MB",
      dlLinuxTitle: "Linux (amd64)",
      dlLinuxSub: "Binário estático · 24.0 MB",
      windowsCode: `# 1. Baixe codeway-mcp-desktop.exe e dê duplo clique
# 2. Ou inicie pelo terminal com System Tray:
codeway-mcp.exe desktop

# Gateway: http://127.0.0.1:3847/mcp/default
# Painel:  http://127.0.0.1:3848/`,
      cliCode: `# Inicia o daemon headless
./codeway-mcp serve

# Extrai um servidor direto de um README com IA
./codeway-mcp server add-url https://github.com/modelcontextprotocol/servers/tree/main/src/postgres

# Exporta backup criptografado (AES-256-GCM) com segredos
./codeway-mcp config export --include-secrets --password "sua-senha" > backup.json`,
      dockerCode: `# Build e execução em modo Cloud (--allow-remote ativo)
docker build -t codeway-mcp .
docker run -d -p 3847:3847 -p 3848:3848 \\
  -e CODEWAY_ADMIN_PASSWORD="troque-esta-senha" \\
  -v codeway_data:/data codeway-mcp

# Gere um Bearer token para o perfil remoto
docker exec <container> codeway-mcp profile token default`
    },
    footer: {
      text: "Open-source sob licença MIT · Repositório <code>naskighi/codeway-mcp</code>"
    },
    scenarios: {
      sql: {
        trad: {
          tokens: "~24.100",
          trips: "5 idas",
          time: "~11,4s",
          steps: [
            "Injeta 80 schemas JSON de 4 servidores no prompt (~18.400 tokens).",
            "Turno 1: LLM chama sql_prod.list_tables() → aguarda resposta.",
            "Turno 2: LLM chama sql_staging.list_tables() → aguarda resposta.",
            "Turno 3: LLM chama sql_prod.describe_table('users') → aguarda.",
            "Turno 4–5: LLM compara colunas e gera resumo final."
          ]
        },
        oneshot: {
          tokens: "~920",
          trips: "1 ida",
          time: "~1,8s",
          steps: [
            "Prompt recebe apenas 2 tools: search_tools e execute (~380 tokens).",
            "Turno 1: LLM escreve 1 script TS para a sandbox local (esbuild + goja).",
            "Sandbox consulta sqlserver/prod e sqlserver/staging em paralelo, calcula o diff e devolve só o resultado."
          ],
          code: `<span class="code-cm">// Executado localmente na sandbox goja em 1 turno</span>
<span class="code-kw">const</span> [prod, stg] = <span class="code-kw">await</span> Promise.<span class="code-fn">all</span>([
  sqlserver.prod.<span class="code-fn">describe_table</span>({ table: <span class="code-str">"users"</span> }),
  sqlserver.staging.<span class="code-fn">describe_table</span>({ table: <span class="code-str">"users"</span> })
]);
<span class="code-kw">return</span> prod.columns.<span class="code-fn">filter</span>(c => !stg.columns.<span class="code-fn">includes</span>(c));`
        }
      },
      issues: {
        trad: {
          tokens: "~19.800",
          trips: "4 idas",
          time: "~9,2s",
          steps: [
            "Injeta 64 schemas JSON completos no contexto inicial.",
            "Turno 1: LLM lista issues abertas do GitHub (retorna JSON gigante).",
            "Turno 2: LLM busca arquivos de log locais.",
            "Turno 3–4: LLM cruza IDs manualmente e redige resposta."
          ]
        },
        oneshot: {
          tokens: "~780",
          trips: "1 ida",
          time: "~1,4s",
          steps: [
            "Contexto enxuto: apenas search_tools + execute.",
            "Turno 1: LLM envia pipeline TS que busca issues e filtra logs localmente.",
            "Apenas as 3 issues com erro real nos logs chegam de volta ao modelo."
          ],
          code: `<span class="code-cm">// Filtra dados pesados antes de voltar para a LLM</span>
<span class="code-kw">const</span> issues = <span class="code-kw">await</span> github.<span class="code-fn">list_issues</span>({ state: <span class="code-str">"open"</span> });
<span class="code-kw">const</span> logs = <span class="code-kw">await</span> fs.<span class="code-fn">read_file</span>({ path: <span class="code-str">"app.error.log"</span> });
<span class="code-kw">return</span> issues.<span class="code-fn">filter</span>(i => logs.<span class="code-fn">includes</span>(<span class="code-str">\`#\${i.number}\`</span>));`
        }
      }
    },
    profileDescs: {
      "dev-local": "Agente consulta status e logs sem alterar configs.",
      "ops-prod": "Funções internas ocultas + Bearer Token obrigatório no modo Cloud.",
      "agente-autonomo": "Auto-gerenciamento ativo com roteamento delegável por allowlist (anti-escalation)."
    }
  },

  en: {
    meta: {
      title: "CodewayMCP — Single-Binary MCP Gateway & Code Mode",
      description:
        "Single-binary Go MCP gateway and server manager (~24 MB). Local-first or Cloud-Ready with sandboxed Code Mode, delegable profiles, and AES-256-GCM backups."
    },
    nav: {
      aria: "Main navigation",
      codemode: "Code Mode",
      profiles: "Instances & Profiles",
      lifecycle: "Lazy Start & AI",
      features: "Features",
      download: "Download",
      cta: "Download"
    },
    hero: {
      pill: "Single Go Binary (~24 MB) · Local-First & Cloud-Ready · MIT License",
      title:
        'Connect dozens of MCP servers.<br /><span class="gradient-text">Spend a fraction of the tokens.</span>',
      sub:
        "<strong>CodewayMCP</strong> is an MCP gateway and server manager. Instead of flooding your LLM context with dozens of JSON schemas, it runs in <strong>Code Mode</strong> with TypeScript inside a local sandbox.",
      ctaSim: "Try Interactive Simulator",
      ctaWin: "⬇ Windows (.exe)",
      ctaLinux: "⬇ Linux (amd64)",
      ctaCli: ">_ Command Line / Docker",
      compat: "Compatible with:"
    },
    sim: {
      eyebrow: "Interactive Simulator",
      title: "Why does Code Mode change everything?",
      subtitle:
        "Pick a real-world scenario below and compare the traditional model (schema dump) against CodewayMCP's sandboxed execution — and track estimated token savings live on the Dashboard.",
      tablistAria: "Simulation scenarios",
      scenarioSql: "Compare SQL Prod vs Staging",
      scenarioIssues: "Cross GitHub Issues + Logs",
      replay: "↻ Replay Animation",
      tradTitle: "Traditional Gateway (Schema-Dump)",
      tradTag: "High Cost",
      oneTag: "-96% Tokens",
      metricTokens: "Tokens spent",
      metricTrips: "LLM roundtrips",
      metricLatency: "Latency"
    },
    prof: {
      eyebrow: "Instances & Profiles",
      title: "Register once. Derive N instances and profiles.",
      subtitle:
        "Switch between profiles below to see how CodewayMCP isolates instances, enforces permissions (including anti-escalation delegation and Bearer tokens), and generates the client snippet.",
      tablistAria: "Access profiles",
      allowed: "Connected to profile",
      blocked: "Hidden in this profile",
      selfMgmtTitle: "Self-Management & Delegation",
      snippetTitle: "1-click generated snippet",
      copyJson: "Copy JSON",
      snippetDesc:
        "Paste into Claude Desktop, Cursor, or any Streamable-HTTP client (or use <code>codeway-mcp connect</code> for a stdio bridge):"
    },
    life: {
      eyebrow: "Smart Operations",
      title: "Near-zero RAM + Register via URL",
      subtitle:
        "Test on-demand child process lifecycle and automatic AI-powered server extraction.",
      lazyTitle: "Lazy Start & Auto-Hibernate",
      lazyDesc:
        "Register 30 servers with zero memory overhead. Each instance boots only on the first call and hibernates after configurable idle time.",
      step1: "<strong>1. Idle</strong>0 MB RAM",
      step2: "<strong>2. Lazy Start</strong>~180ms",
      step3: "<strong>3. Active</strong>Running",
      step4: "<strong>4. Hibernate</strong>Frees RAM",
      wakeBtn: "Simulate MCP Call",
      sleepBtn: "Simulate Idle",
      aiTitle: "URL Server Extractor (AI)",
      aiDesc:
        "Paste a GitHub README or docs page. Any OpenAI-compatible API generates the ready-to-use configuration.",
      aiSelectAria: "Select example URL",
      aiBtn: "Extract Config",
      aiLoading: "// Reading README and extracting config via LLM...",
      messages: [
        "Current state: Hibernating · 0 MB RAM consumed.",
        "First call received → Lazy Start booting process in ~180ms...",
        "Current state: Active · Processing Code Mode MCP calls.",
        "Idle timeout reached → Auto-Hibernate safely released RAM."
      ]
    },
    pillars: {
      eyebrow: "Architecture & New Features",
      title: "Built for local desktop or cloud",
      subtitle:
        "Local-first security by default, with full support for remote deployment, encrypted secrets, and observability.",
      p1Title: "Localhost or Cloud",
      p1Desc:
        "Default bind to <code>127.0.0.1</code> or remote mode (<code>--allow-remote</code>) with Admin login and per-profile Bearer Tokens.",
      p2Title: "Sandbox + Watchdog",
      p2Desc:
        "TypeScript scripts transpiled with <code>esbuild</code> in the <code>goja</code> VM with timeouts, call limits, and <code>MaxMemoryMB</code> watchdog.",
      p3Title: "Token Savings + SSE",
      p3Desc:
        "Dashboard calculates estimated token savings in real time, backed by SQLite auditing and SSE streaming.",
      p4Title: "Tray + CLI + HTTP+SSE",
      p4Desc:
        "Windows executable with native system tray, headless daemon, and <code>stdio</code>, Streamable-HTTP, and legacy HTTP+SSE support.",
      p5Title: "Docker & Remote Deploy",
      p5Desc:
        "Official multi-stage <code>Dockerfile</code> ready for VPS or Coolify, with persistent storage and token rotation.",
      p6Title: "AES-256-GCM Backups",
      p6Desc:
        "Export and restore configs with secrets (<code>Env</code>, <code>Headers</code>, <code>OAuth</code>) password-encrypted across UI, API, and CLI.",
      p7Title: "Delegable Profiles",
      p7Desc:
        "Optional allowlist-based dynamic profile routing with anti-escalation protection across agents.",
      p8Title: "Auto-Update",
      p8Desc: "Built-in automatic updates straight from GitHub Releases."
    },
    qs: {
      eyebrow: "Get started in 30 seconds",
      title: "Single binary, zero dependencies",
      desc:
        "Download the prebuilt Windows executable (with Desktop UI and System Tray), run the headless daemon via CLI, or deploy via Docker in Cloud mode.",
      btnRelease: "Download Release (GitHub)",
      btnDocs: "Read Documentation",
      tablistAria: "Installation mode",
      copy: "Copy",
      copied: "Copied!",
      downloadsTitle: "Direct Downloads",
      allReleases: "All releases & checksums →",
      dlSetupTitle: "Windows Installer",
      dlRecommended: "Recommended",
      dlSetupSub: "Full installer · 10.4 MB",
      dlDesktopTitle: "Windows Desktop",
      dlDesktopSub: "Portable GUI + Tray · 25.2 MB",
      dlWinCliTitle: "Windows CLI",
      dlWinCliSub: "Terminal / Automation · 25.2 MB",
      dlLinuxTitle: "Linux (amd64)",
      dlLinuxSub: "Static binary · 24.0 MB",
      windowsCode: `# 1. Download codeway-mcp-desktop.exe and double-click
# 2. Or launch from terminal with System Tray:
codeway-mcp.exe desktop

# Gateway: http://127.0.0.1:3847/mcp/default
# Panel:   http://127.0.0.1:3848/`,
      cliCode: `# Start the headless daemon
./codeway-mcp serve

# Extract a server directly from a README using AI
./codeway-mcp server add-url https://github.com/modelcontextprotocol/servers/tree/main/src/postgres

# Export encrypted backup (AES-256-GCM) including secrets
./codeway-mcp config export --include-secrets --password "your-password" > backup.json`,
      dockerCode: `# Build and run in Cloud mode (--allow-remote enabled)
docker build -t codeway-mcp .
docker run -d -p 3847:3847 -p 3848:3848 \\
  -e CODEWAY_ADMIN_PASSWORD="change-this-password" \\
  -v codeway_data:/data codeway-mcp

# Generate a Bearer token for the remote profile
docker exec <container> codeway-mcp profile token default`
    },
    footer: {
      text: "Open-source under MIT license · Repository <code>naskighi/codeway-mcp</code>"
    },
    scenarios: {
      sql: {
        trad: {
          tokens: "~24,100",
          trips: "5 trips",
          time: "~11.4s",
          steps: [
            "Injects 80 JSON schemas from 4 servers into the prompt (~18,400 tokens).",
            "Turn 1: LLM calls sql_prod.list_tables() → waits for response.",
            "Turn 2: LLM calls sql_staging.list_tables() → waits for response.",
            "Turn 3: LLM calls sql_prod.describe_table('users') → waits.",
            "Turns 4–5: LLM compares columns and writes the final summary."
          ]
        },
        oneshot: {
          tokens: "~920",
          trips: "1 trip",
          time: "~1.8s",
          steps: [
            "Prompt receives only 2 tools: search_tools and execute (~380 tokens).",
            "Turn 1: LLM writes 1 TS script for the local sandbox (esbuild + goja).",
            "Sandbox queries sqlserver/prod and sqlserver/staging in parallel, computes the diff, and returns only the result."
          ],
          code: `<span class="code-cm">// Executed locally in the goja sandbox in 1 turn</span>
<span class="code-kw">const</span> [prod, stg] = <span class="code-kw">await</span> Promise.<span class="code-fn">all</span>([
  sqlserver.prod.<span class="code-fn">describe_table</span>({ table: <span class="code-str">"users"</span> }),
  sqlserver.staging.<span class="code-fn">describe_table</span>({ table: <span class="code-str">"users"</span> })
]);
<span class="code-kw">return</span> prod.columns.<span class="code-fn">filter</span>(c => !stg.columns.<span class="code-fn">includes</span>(c));`
        }
      },
      issues: {
        trad: {
          tokens: "~19,800",
          trips: "4 trips",
          time: "~9.2s",
          steps: [
            "Injects 64 full JSON schemas into the initial context.",
            "Turn 1: LLM lists open GitHub issues (returns huge JSON).",
            "Turn 2: LLM reads local log files.",
            "Turns 3–4: LLM manually cross-references IDs and writes answer."
          ]
        },
        oneshot: {
          tokens: "~780",
          trips: "1 trip",
          time: "~1.4s",
          steps: [
            "Lean context: only search_tools + execute.",
            "Turn 1: LLM sends a TS pipeline that fetches issues and filters logs locally.",
            "Only the 3 issues with real errors in the logs are returned to the model."
          ],
          code: `<span class="code-cm">// Filter heavy payloads before returning to the LLM</span>
<span class="code-kw">const</span> issues = <span class="code-kw">await</span> github.<span class="code-fn">list_issues</span>({ state: <span class="code-str">"open"</span> });
<span class="code-kw">const</span> logs = <span class="code-kw">await</span> fs.<span class="code-fn">read_file</span>({ path: <span class="code-str">"app.error.log"</span> });
<span class="code-kw">return</span> issues.<span class="code-fn">filter</span>(i => logs.<span class="code-fn">includes</span>(<span class="code-str">\`#\${i.number}\`</span>));`
        }
      }
    },
    profileDescs: {
      "dev-local": "Agent can inspect status and logs without changing configs.",
      "ops-prod": "Internal tools hidden + Bearer Token required in Cloud mode.",
      "agente-autonomo": "Self-management enabled with allowlist-based delegation (anti-escalation)."
    }
  }
};

const PROFILES = {
  "dev-local": {
    allowed: ["sqlserver/staging", "github/work", "filesystem/repo"],
    selfMgmt: { level: "readonly", badge: "tag-amber" },
    bearerToken: false
  },
  "ops-prod": {
    allowed: ["sqlserver/prod", "sqlserver/staging"],
    selfMgmt: { level: "disabled", badge: "tag-rose" },
    bearerToken: true
  },
  "agente-autonomo": {
    allowed: ["sqlserver/staging", "github/work", "filesystem/repo", "manager_mcp/*"],
    selfMgmt: { level: "admin + allowlist", badge: "tag-emerald" },
    bearerToken: false
  }
};

const AI_URLS = {
  postgres: {
    url: "https://github.com/modelcontextprotocol/servers/tree/main/src/postgres",
    json: `{
  "name": "postgres",
  "type": "stdio",
  "command": "npx",
  "args": ["-y", "@modelcontextprotocol/server-postgres", "postgresql://localhost/mydb"],
  "lifecycle": "lazy"
}`
  },
  filesystem: {
    url: "https://github.com/modelcontextprotocol/servers/tree/main/src/filesystem",
    json: `{
  "name": "filesystem",
  "type": "stdio",
  "command": "npx",
  "args": ["-y", "@modelcontextprotocol/server-filesystem", "./workspace"],
  "lifecycle": "lazy"
}`
  }
};

let currentLang = "pt-BR";
let currentScenario = "sql";
let currentProfile = "dev-local";
let currentLifeStep = 0;
let simTimers = [];

function getNestedValue(obj, path) {
  return path.split(".").reduce((acc, part) => (acc && acc[part] !== undefined ? acc[part] : null), obj);
}

function detectBrowserLanguage() {
  try {
    const saved = localStorage.getItem(LANG_STORAGE_KEY);
    if (saved && SUPPORTED_LANGS.includes(saved)) {
      return saved;
    }
  } catch {
    // Ignore storage errors in restricted contexts
  }

  const browserLangs = Array.isArray(navigator.languages) && navigator.languages.length > 0
    ? navigator.languages
    : [navigator.language || navigator.userLanguage || "en"];

  for (const raw of browserLangs) {
    if (!raw) continue;
    const normalized = String(raw).toLowerCase();
    if (normalized.startsWith("pt")) return "pt-BR";
    if (normalized.startsWith("en")) return "en";
  }

  return "en";
}

function applyLanguage(lang, { persist = false, animateSim = false } = {}) {
  currentLang = SUPPORTED_LANGS.includes(lang) ? lang : "en";
  const dict = I18N[currentLang];

  document.documentElement.lang = currentLang;
  document.title = dict.meta.title;
  const metaDesc = document.querySelector('meta[name="description"]');
  if (metaDesc) metaDesc.setAttribute("content", dict.meta.description);

  document.querySelectorAll("[data-i18n]").forEach((el) => {
    const val = getNestedValue(dict, el.getAttribute("data-i18n"));
    if (typeof val === "string") el.textContent = val;
  });

  document.querySelectorAll("[data-i18n-html]").forEach((el) => {
    const val = getNestedValue(dict, el.getAttribute("data-i18n-html"));
    if (typeof val === "string") el.innerHTML = val;
  });

  document.querySelectorAll("[data-i18n-aria]").forEach((el) => {
    const val = getNestedValue(dict, el.getAttribute("data-i18n-aria"));
    if (typeof val === "string") el.setAttribute("aria-label", val);
  });

  document.querySelectorAll(".lang-btn").forEach((btn) => {
    const active = btn.getAttribute("data-lang") === currentLang;
    btn.classList.toggle("active", active);
    btn.setAttribute("aria-pressed", String(active));
  });

  const qsWin = document.getElementById("qs-windows-code");
  const qsCli = document.getElementById("qs-cli-code");
  const qsDocker = document.getElementById("qs-docker-code");
  if (qsWin) qsWin.textContent = dict.qs.windowsCode;
  if (qsCli) qsCli.textContent = dict.qs.cliCode;
  if (qsDocker) qsDocker.textContent = dict.qs.dockerCode;

  renderScenario(currentScenario, animateSim);
  renderProfile(currentProfile);
  setLifecycleStep(currentLifeStep);

  if (persist) {
    try {
      localStorage.setItem(LANG_STORAGE_KEY, currentLang);
    } catch {
      // Ignore storage errors
    }
  }
}

function clearSimTimers() {
  simTimers.forEach(clearTimeout);
  simTimers = [];
}

function renderScenario(key, animate = true) {
  currentScenario = key;
  clearSimTimers();
  const data = I18N[currentLang].scenarios[key];

  document.getElementById("trad-tokens").textContent = data.trad.tokens;
  document.getElementById("trad-trips").textContent = data.trad.trips;
  document.getElementById("trad-time").textContent = data.trad.time;

  document.getElementById("one-tokens").textContent = data.oneshot.tokens;
  document.getElementById("one-trips").textContent = data.oneshot.trips;
  document.getElementById("one-time").textContent = data.oneshot.time;
  document.getElementById("one-code").innerHTML = data.oneshot.code;

  const tradFeed = document.getElementById("trad-steps");
  const oneFeed = document.getElementById("one-steps");

  tradFeed.innerHTML = data.trad.steps
    .map((s, i) => `<div class="step-item"><span class="step-num">${i + 1}</span><span>${s}</span></div>`)
    .join("");

  oneFeed.innerHTML = data.oneshot.steps
    .map((s, i) => `<div class="step-item"><span class="step-num">${i + 1}</span><span>${s}</span></div>`)
    .join("");

  const tradItems = [...tradFeed.querySelectorAll(".step-item")];
  const oneItems = [...oneFeed.querySelectorAll(".step-item")];

  if (!animate) {
    tradItems.forEach((el) => el.classList.add("visible"));
    oneItems.forEach((el) => el.classList.add("visible"));
    return;
  }

  oneItems.forEach((el, idx) => {
    simTimers.push(
      setTimeout(() => {
        el.classList.add("visible", "active");
        if (idx > 0) oneItems[idx - 1].classList.remove("active");
      }, idx * 360)
    );
  });

  tradItems.forEach((el, idx) => {
    simTimers.push(
      setTimeout(() => {
        el.classList.add("visible", "active");
        if (idx > 0) tradItems[idx - 1].classList.remove("active");
      }, idx * 520)
    );
  });
}

function renderProfile(profileKey) {
  currentProfile = profileKey;
  const p = PROFILES[profileKey];
  const dict = I18N[currentLang];

  document.querySelectorAll("[data-instance]").forEach((node) => {
    const id = node.getAttribute("data-instance");
    const ok = p.allowed.includes(id);
    node.classList.toggle("allowed", ok);
    node.classList.toggle("blocked", !ok);
    const badge = node.querySelector(".inst-status");
    if (badge) badge.textContent = ok ? dict.prof.allowed : dict.prof.blocked;
  });

  const smTag = document.getElementById("self-mgmt-tag");
  smTag.className = `tag ${p.selfMgmt.badge}`;
  smTag.textContent = `selfManagement: ${p.selfMgmt.level}`;
  document.getElementById("self-mgmt-desc").textContent = dict.profileDescs[profileKey];

  const serverEntry = p.bearerToken
    ? {
        type: "streamable-http",
        url: `https://mcp.example.com/mcp/${profileKey}`,
        headers: {
          Authorization: "Bearer cw_live_example_token"
        }
      }
    : {
        type: "streamable-http",
        url: `http://127.0.0.1:3847/mcp/${profileKey}`
      };

  const snippet = JSON.stringify(
    {
      mcpServers: {
        [`codeway-${profileKey}`]: serverEntry
      }
    },
    null,
    2
  );
  document.getElementById("profile-snippet").textContent = snippet;
}

function setLifecycleStep(stepIndex) {
  currentLifeStep = stepIndex;
  const steps = document.querySelectorAll(".life-step");
  steps.forEach((el, idx) => {
    el.classList.toggle("active", idx === stepIndex);
  });
  const statusEl = document.getElementById("life-status");
  statusEl.textContent = I18N[currentLang].life.messages[stepIndex];
}

function runAiExtractPreview() {
  const key = document.getElementById("ai-url-select").value;
  const out = document.getElementById("ai-extract-output");
  out.textContent = I18N[currentLang].life.aiLoading;
  setTimeout(() => {
    out.textContent = AI_URLS[key].json;
  }, 420);
}

function copyText(text, btn) {
  navigator.clipboard?.writeText(text).then(() => {
    const prev = btn.textContent;
    btn.textContent = I18N[currentLang].qs.copied;
    setTimeout(() => {
      btn.textContent = prev;
    }, 1400);
  });
}

document.addEventListener("DOMContentLoaded", () => {
  const initialLang = detectBrowserLanguage();
  applyLanguage(initialLang, { persist: false, animateSim: true });
  document.getElementById("ai-extract-output").textContent = AI_URLS.postgres.json;

  document.querySelectorAll(".lang-btn").forEach((btn) => {
    btn.addEventListener("click", () => {
      applyLanguage(btn.getAttribute("data-lang"), { persist: true, animateSim: false });
    });
  });

  document.querySelectorAll("[data-scenario]").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll("[data-scenario]").forEach((b) => b.classList.remove("active"));
      btn.classList.add("active");
      renderScenario(btn.getAttribute("data-scenario"), true);
    });
  });

  document.getElementById("replay-sim").addEventListener("click", () => {
    renderScenario(currentScenario, true);
  });

  document.querySelectorAll("[data-profile]").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll("[data-profile]").forEach((b) => b.classList.remove("active"));
      btn.classList.add("active");
      renderProfile(btn.getAttribute("data-profile"));
    });
  });

  document.getElementById("copy-snippet").addEventListener("click", (e) => {
    copyText(document.getElementById("profile-snippet").textContent, e.currentTarget);
  });

  document.getElementById("wake-btn").addEventListener("click", () => {
    setLifecycleStep(1);
    setTimeout(() => setLifecycleStep(2), 550);
  });

  document.getElementById("sleep-btn").addEventListener("click", () => {
    setLifecycleStep(3);
    setTimeout(() => setLifecycleStep(0), 700);
  });

  document.getElementById("ai-extract-btn").addEventListener("click", runAiExtractPreview);
  document.getElementById("ai-url-select").addEventListener("change", runAiExtractPreview);

  document.querySelectorAll("[data-qs]").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll("[data-qs]").forEach((b) => b.classList.remove("active"));
      btn.classList.add("active");
      const mode = btn.getAttribute("data-qs");
      document.getElementById("qs-windows").style.display = mode === "windows" ? "block" : "none";
      document.getElementById("qs-cli").style.display = mode === "cli" ? "block" : "none";
      document.getElementById("qs-docker").style.display = mode === "docker" ? "block" : "none";
    });
  });

  document.getElementById("copy-qs").addEventListener("click", (e) => {
    const activeQs = document.querySelector("[data-qs].active")?.getAttribute("data-qs") || "windows";
    const text = document.getElementById(`qs-${activeQs}`).textContent;
    copyText(text.trim(), e.currentTarget);
  });

  document.getElementById("hero-cli-btn")?.addEventListener("click", () => {
    document.querySelector('[data-qs="cli"]')?.click();
  });

  syncLatestRelease();
});

async function syncLatestRelease() {
  try {
    const res = await fetch("https://api.github.com/repos/naskighi/codeway-mcp/releases/latest", {
      headers: { Accept: "application/vnd.github+json" }
    });
    if (!res.ok) return;
    const release = await res.json();
    if (!release || !release.tag_name || !Array.isArray(release.assets)) return;

    const badge = document.getElementById("release-version-badge");
    if (badge) badge.textContent = release.tag_name;

    const allLink = document.getElementById("release-all-link");
    if (allLink && release.html_url) allLink.href = release.html_url;

    const matchers = [
      { ids: ["dl-setup", "hero-dl-setup"], test: (n) => /setup\.exe$/i.test(n) },
      { ids: ["dl-desktop"], test: (n) => /desktop-windows-amd64\.exe$/i.test(n) },
      { ids: ["dl-win-cli"], test: (n) => /^codeway-mcp-windows-amd64\.exe$/i.test(n) },
      { ids: ["dl-linux", "hero-dl-linux"], test: (n) => /linux-amd64$/i.test(n) }
    ];

    for (const m of matchers) {
      const asset = release.assets.find((a) => m.test(a.name));
      if (!asset) continue;
      for (const id of m.ids) {
        const el = document.getElementById(id);
        const fileEl = document.getElementById(`${id}-file`);
        if (el) el.href = asset.browser_download_url;
        if (fileEl) fileEl.textContent = asset.name;
      }
    }
  } catch {
    // Fallback to static latest links already in HTML
  }
}

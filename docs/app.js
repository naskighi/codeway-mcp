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
      interface: "Interface",
      codemode: "Code Mode",
      profiles: "Instâncias & Perfis",
      lifecycle: "Lazy Start",
      aiRegister: "Cadastro IA",
      secrets: "Cofres",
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
      cloudflareNote:
        'Inspiração conceitual: <a href="https://blog.cloudflare.com/code-mode/" target="_blank" rel="noopener"><em>Code Mode: The better way to use MCP</em></a> (Kenton Varda &amp; Sunil Pai, Cloudflare, set/2025) — LLMs escrevem TypeScript melhor que tool calls nativos e o isolamento por bindings protege credenciais. O <strong>CodewayMCP</strong> implementa o conceito em binário único Go (~24 MB, local-first, <code>esbuild</code> + VM <code>goja</code>, sem depender de Workers/V8). Os valores abaixo são <strong>estimativas ilustrativas</strong> (não benchmark oficial da Cloudflare).',
      tablistAria: "Cenários de simulação",
      scenarioSql: "Comparar SQL Prod vs Staging",
      scenarioIssues: "Cruzar Issues GitHub + Logs",
      replay: "↻ Repetir Animação",
      premiseSql:
        "Simulação ilustrativa · ~35 ferramentas MCP ativas (SQL Server Prod/Staging, GitHub, Filesystem) · ~650 tokens/schema (est.).",
      tradTitle: "Gateway Tradicional (Schema-Dump)",
      tradTag: "Alto Custo",
      oneTag: "-96% Tokens",
      metricTokens: "Tokens gastos",
      metricTrips: "Idas à LLM",
      metricLatency: "Latência",
      tripsNote: "*1 com stubs em cache · 2 c/ search_tools",
      tripsTooltip: "1 ida quando as assinaturas TS já estão em cache; 2 idas se a LLM chamar search_tools antes de execute.",
      codeHeader: "Script TypeScript executado na sandbox",
      codeSecurity:
        "🔒 <strong>Sem segredos no script:</strong> sem acesso direto à rede ou chaves crus; chamadas passam pelo supervisor Go já autenticado (<code>Env</code>, <code>Headers</code>, <code>OAuth</code> fora do código).",
      codeFooter: "esbuild · VM goja · Timeout ativo · Watchdog MaxMemoryMB",
      codeToggleOpen: "Recolher ▴",
      codeToggleClosed: "Ver código ▾"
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
      eyebrow: "Eficiência de Memória",
      title: "RAM próxima de zero com Lazy Start",
      subtitle:
        "Cadastre dezenas de servidores sem pesar na máquina. Eles só sobem quando você precisa e hibernam sozinhos.",
      lazyTitle: "Lazy Start & Hibernação Automática",
      lazyDesc:
        "Cadastre 30+ servidores sem pesar na memória. Instâncias em modo lazy só sobem na primeira chamada e hibernam após ociosidade configurável (ou ficam fixas em modo always-on).",
      step1: "<strong>1. Idle</strong>0 MB RAM",
      step2: "<strong>2. Lazy Start</strong>~180ms",
      step3: "<strong>3. Ativo</strong>Executando",
      step4: "<strong>4. Hibernate</strong>Libera RAM",
      lazyNote:
        "<strong>Isolamento de falhas:</strong> se um servidor filho travar ou cair, o supervisor isola o erro sem derrubar o gateway e reinicia sob demanda.",
      aiTitle: "Teste o extrator via URL",
      aiDesc:
        "Escolha um exemplo abaixo para visualizar a configuração gerada automaticamente a partir do README.",
      aiSelectAria: "Selecionar URL de exemplo",
      aiBtn: "Extrair Config",
      aiLoading: "// Lendo README e extraindo configuração via LLM..."
    },
    aiReg: {
      eyebrow: "Cadastro Inteligente",
      title: "Cadastre servidores MCP sem editar JSON na mão",
      subtitle:
        "Cole o link do GitHub ou da documentação. A IA lê o README e monta a configuração pronta para rodar.",
      howTitle: "Da URL ao servidor ativo em segundos",
      howDesc:
        "Compatível com qualquer API no padrão OpenAI (OpenAI, OpenRouter, Ollama local), direto pela interface ou via CLI.",
      s1Title: "Cole a URL do repositório ou docs",
      s1Desc: "Ex.: página oficial no GitHub, npm ou documentação do servidor MCP.",
      s2Title: "Extração automática da estrutura",
      s2Desc: "Identifica comando, argumentos, variáveis Env necessárias e transporte (stdio, HTTP ou SSE).",
      s3Title: "Revise e ative em qualquer perfil",
      s3Desc:
        "Preencha apenas suas credenciais e pronto — ou rode <code>codeway-mcp server add-url &lt;url&gt;</code> no terminal."
    },
    secrets: {
      eyebrow: "Novo · Segredos & Cofres",
      title: "Tokens fora do arquivo de configuração",
      subtitle:
        "Use o Infisical (embutido) ou qualquer cofre com linha de comando. O CodewayMCP guarda só a referência, nunca o valor.",
      howTitle: "Do cofre ao servidor, sem copiar segredo",
      howDesc:
        "Configure em Configurações → Segurança & Cofres e escolha a origem de cada variável direto no editor de Env e Headers.",
      s1Title: "Cadastre um provedor",
      s1Desc:
        "Infisical já vem embutido. Para 1Password, Bitwarden, Vault e outros, use o provedor <code>exec</code>, que roda o seu comando sem shell.",
      s2Title: "Referencie nos campos do servidor",
      s2Desc:
        "Em <code>env</code>, <code>args</code>, <code>headers</code> e <code>url</code>, use <code>${infisical:/pasta/CHAVE}</code>. Variáveis <code>${VAR}</code> continuam funcionando como antes.",
      s3Title: "Valor só em memória",
      s3Desc:
        "O segredo é buscado ao iniciar a instância e fica em cache de memória. Se a referência não resolver, a instância não sobe com valor vazio: o erro aparece no status.",
      codeTitle: "Exemplo de configuração",
      codeDesc:
        "Credenciais do provedor aceitam valor ou <code>${VAR}</code>, nunca outra referência a cofre."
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
      p8Desc: "Verificação e atualização automática direta pelas releases do GitHub.",
      mobileBadge: "Novo · 100% Rede Local",
      mobileTitle: "Acesso Mobile via QR Code (Wi-Fi Local)",
      mobileDesc:
        "Configure seus servidores MCP direto do celular na mesma rede Wi-Fi, sem expor portas na internet e sem hospedagem externa. Ative em <strong>Acesso Mobile</strong>, escaneie o QR Code de uso único e gerencie tudo pelo navegador mobile.",
      mobileStep1: "Ative no menu Acesso Mobile",
      mobileStep2: "Escaneie o QR Code no Wi-Fi",
      mobileStep3: "Apenas IPs privados da LAN"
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
    showcase: {
      eyebrow: "Interface Real",
      title: "Painel Desktop nativo + Bandeja do Sistema",
      subtitle: "Acompanhe instâncias ativas, ferramentas indexadas, economia real de tokens e saúde dos runtimes em um único painel leve embutido no binário.",
      zoomAria: "Ampliar print do Dashboard",
      zoomMobileAria: "Ampliar print Mobile do Dashboard",
      zoomHint: "🔍 Clique para ampliar",
      mobileHint: "📱 Mobile",
      c1: "Instâncias em Lazy Start (RAM zero em repouso)",
      c2: "Indexadas sob demanda sem poluir o prompt",
      c3: "Economizados com Code Mode (-54% payload)",
      c4: "Idas e vindas à LLM evitadas na prática"
    },
    scenarios: {
      sql: {
        premise:
          "Simulação ilustrativa · ~35 ferramentas MCP ativas (SQL Server Prod/Staging, GitHub, Filesystem) · ~650 tokens/schema (est.).",
        tradNum: 24100,
        oneNum: 920,
        avoided:
          "<strong>Payload filtrado (est.):</strong> ~180 tokens (diff de colunas) vs. ~8.400 tokens (est. para ~420 linhas JSON brutas).",
        trad: {
          tokens: "~24.100",
          trips: "5 idas",
          time: "~11,4s",
          steps: [
            "Injeta 35 schemas JSON completos no prompt (~18.400 tokens).",
            "Turno 1: LLM chama sql_prod.list_tables() → aguarda resposta.",
            "Turno 2: LLM chama sql_staging.list_tables() → aguarda resposta.",
            "Turno 3: LLM chama sql_prod.describe_table('users') → aguarda.",
            "Turno 4–5: LLM compara colunas manualmente e gera resumo final."
          ]
        },
        oneshot: {
          tokens: "~920",
          trips: "1–2 idas*",
          time: "~1,8s",
          steps: [
            "Prompt recebe apenas 2 meta-tools (search_tools + execute, ~380 tokens); assinaturas TS vêm de stubs compactos ou busca sob demanda.",
            "LLM gera 1 script TS para a sandbox local (esbuild + VM goja).",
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
        premise:
          "Simulação ilustrativa · ~32 ferramentas MCP ativas (GitHub, Filesystem, Logs) · ~620 tokens/schema (est.).",
        tradNum: 19800,
        oneNum: 780,
        avoided:
          "<strong>Payload filtrado (est.):</strong> ~140 tokens (3 issues com erro) vs. ~14.200 tokens (est. para ~850 linhas de issues e logs).",
        trad: {
          tokens: "~19.800",
          trips: "4 idas",
          time: "~9,2s",
          steps: [
            "Injeta 32 schemas JSON completos no contexto inicial.",
            "Turno 1: LLM lista issues abertas do GitHub (retorna JSON gigante).",
            "Turno 2: LLM busca arquivos de log locais.",
            "Turno 3–4: LLM cruza IDs manualmente e redige resposta."
          ]
        },
        oneshot: {
          tokens: "~780",
          trips: "1–2 idas*",
          time: "~1,4s",
          steps: [
            "Contexto enxuto (search_tools + execute); LLM descobre assinaturas de GitHub e Filesystem sob demanda via search_tools.",
            "LLM envia pipeline TS que busca issues e lê logs locais na sandbox.",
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
      interface: "Interface",
      codemode: "Code Mode",
      profiles: "Instances & Profiles",
      lifecycle: "Lazy Start",
      aiRegister: "AI Setup",
      secrets: "Vaults",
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
      cloudflareNote:
        'Conceptual inspiration: <a href="https://blog.cloudflare.com/code-mode/" target="_blank" rel="noopener"><em>Code Mode: The better way to use MCP</em></a> (Kenton Varda &amp; Sunil Pai, Cloudflare, Sep 2025) — LLMs write TypeScript better than native tool calls, and binding-based isolation protects credentials. <strong>CodewayMCP</strong> implements the concept in a single Go binary (~24 MB, local-first, <code>esbuild</code> + <code>goja</code> VM, without Cloudflare Workers/V8). Numbers below are <strong>illustrative estimates</strong> (not an official Cloudflare benchmark).',
      tablistAria: "Simulation scenarios",
      scenarioSql: "Compare SQL Prod vs Staging",
      scenarioIssues: "Cross GitHub Issues + Logs",
      replay: "↻ Replay Animation",
      premiseSql:
        "Illustrative simulation · ~35 active MCP tools (SQL Server Prod/Staging, GitHub, Filesystem) · ~650 tokens/schema (est.).",
      tradTitle: "Traditional Gateway (Schema-Dump)",
      tradTag: "High Cost",
      oneTag: "-96% Tokens",
      metricTokens: "Tokens spent",
      metricTrips: "LLM roundtrips",
      metricLatency: "Latency",
      tripsNote: "*1 with cached stubs · 2 w/ search_tools",
      tripsTooltip: "1 trip when TS signatures are already cached; 2 trips if the LLM calls search_tools before execute.",
      codeHeader: "TypeScript script executed in sandbox",
      codeSecurity:
        "🔒 <strong>No secrets in script:</strong> no direct network access or raw keys; calls route through the authenticated Go supervisor (<code>Env</code>, <code>Headers</code>, <code>OAuth</code> stay out of code).",
      codeFooter: "esbuild · goja VM · Active timeout · MaxMemoryMB watchdog",
      codeToggleOpen: "Collapse ▴",
      codeToggleClosed: "Show code ▾"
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
      eyebrow: "Memory Efficiency",
      title: "Near-zero RAM with Lazy Start",
      subtitle:
        "Register dozens of servers without slowing down your machine. They only boot when needed and hibernate automatically.",
      lazyTitle: "Lazy Start & Auto-Hibernate",
      lazyDesc:
        "Register 30+ servers with zero memory overhead. Lazy instances boot only on the first call and hibernate after configurable idle time (or stay pinned in always-on mode).",
      step1: "<strong>1. Idle</strong>0 MB RAM",
      step2: "<strong>2. Lazy Start</strong>~180ms",
      step3: "<strong>3. Active</strong>Running",
      step4: "<strong>4. Hibernate</strong>Frees RAM",
      lazyNote:
        "<strong>Fault isolation:</strong> if a child server crashes, the supervisor isolates the failure without bringing down the gateway and restarts on demand.",
      aiTitle: "Try the URL extractor",
      aiDesc:
        "Pick an example below to preview the configuration automatically generated from its README.",
      aiSelectAria: "Select example URL",
      aiBtn: "Extract Config",
      aiLoading: "// Reading README and extracting config via LLM..."
    },
    aiReg: {
      eyebrow: "Smart Registration",
      title: "Add MCP servers without hand-editing JSON",
      subtitle:
        "Paste a GitHub or docs link. AI reads the README and builds a ready-to-run configuration.",
      howTitle: "From URL to running server in seconds",
      howDesc:
        "Works with any OpenAI-compatible API (OpenAI, OpenRouter, local Ollama), straight from the UI or CLI.",
      s1Title: "Paste the repository or docs URL",
      s1Desc: "E.g. official GitHub page, npm package, or MCP server documentation.",
      s2Title: "Automatic structure extraction",
      s2Desc: "Detects command, arguments, required Env variables, and transport (stdio, HTTP, or SSE).",
      s3Title: "Review and enable in any profile",
      s3Desc:
        "Fill in only your credentials and go — or run <code>codeway-mcp server add-url &lt;url&gt;</code> in your terminal."
    },
    secrets: {
      eyebrow: "New · Secrets & Vaults",
      title: "Keep tokens out of the config file",
      subtitle:
        "Use Infisical (built in) or any vault with a command-line tool. CodewayMCP stores only the reference, never the value.",
      howTitle: "From the vault to the server, without copying secrets",
      howDesc:
        "Set it up in Settings → Security & Vaults and pick the source of each variable right in the Env and Headers editor.",
      s1Title: "Add a provider",
      s1Desc:
        "Infisical is built in. For 1Password, Bitwarden, Vault and others, use the <code>exec</code> provider, which runs your command without a shell.",
      s2Title: "Reference it in server fields",
      s2Desc:
        "In <code>env</code>, <code>args</code>, <code>headers</code> and <code>url</code>, use <code>${infisical:/folder/KEY}</code>. <code>${VAR}</code> variables keep working as before.",
      s3Title: "Value kept in memory only",
      s3Desc:
        "The secret is fetched when the instance starts and cached in memory. If a reference cannot be resolved, the instance does not start with an empty value: the error shows in its status.",
      codeTitle: "Configuration example",
      codeDesc:
        "Provider credentials accept a value or <code>${VAR}</code>, never another vault reference."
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
      p8Desc: "Built-in automatic updates straight from GitHub Releases.",
      mobileBadge: "New · 100% Local Network",
      mobileTitle: "Mobile Access via QR Code (Local Wi-Fi)",
      mobileDesc:
        "Configure your MCP servers right from your phone on the same Wi-Fi network, without exposing ports to the internet or using external hosting. Enable it under <strong>Mobile Access</strong>, scan the single-use QR Code, and manage everything from your mobile browser.",
      mobileStep1: "Enable in Mobile Access menu",
      mobileStep2: "Scan the QR Code on Wi-Fi",
      mobileStep3: "Private LAN IPs only"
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
    showcase: {
      eyebrow: "Real Interface",
      title: "Native Desktop Dashboard + System Tray",
      subtitle: "Monitor active instances, indexed tools, real token savings, and runtime health in a single lightweight panel embedded in the binary.",
      zoomAria: "Zoom Dashboard screenshot",
      zoomMobileAria: "Zoom Mobile Dashboard screenshot",
      zoomHint: "🔍 Click to zoom",
      mobileHint: "📱 Mobile",
      c1: "Instances in Lazy Start (zero idle RAM)",
      c2: "Indexed on demand without bloating prompts",
      c3: "Saved with Code Mode (-54% payload)",
      c4: "LLM round-trips avoided in real usage"
    },
    scenarios: {
      sql: {
        premise:
          "Illustrative simulation · ~35 active MCP tools (SQL Server Prod/Staging, GitHub, Filesystem) · ~650 tokens/schema (est.).",
        tradNum: 24100,
        oneNum: 920,
        avoided:
          "<strong>Filtered payload (est.):</strong> ~180 tokens (column diff) vs. ~8,400 tokens (est. for ~420 raw JSON lines).",
        trad: {
          tokens: "~24,100",
          trips: "5 trips",
          time: "~11.4s",
          steps: [
            "Injects 35 full JSON schemas into the prompt (~18,400 tokens).",
            "Turn 1: LLM calls sql_prod.list_tables() → waits for response.",
            "Turn 2: LLM calls sql_staging.list_tables() → waits for response.",
            "Turn 3: LLM calls sql_prod.describe_table('users') → waits.",
            "Turns 4–5: LLM manually compares columns and writes the final summary."
          ]
        },
        oneshot: {
          tokens: "~920",
          trips: "1–2 trips*",
          time: "~1.8s",
          steps: [
            "Prompt receives only 2 meta-tools (search_tools + execute, ~380 tokens); TS signatures come from compact stubs or on-demand lookup.",
            "LLM writes 1 TS script for the local sandbox (esbuild + goja VM).",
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
        premise:
          "Illustrative simulation · ~32 active MCP tools (GitHub, Filesystem, Logs) · ~620 tokens/schema (est.).",
        tradNum: 19800,
        oneNum: 780,
        avoided:
          "<strong>Filtered payload (est.):</strong> ~140 tokens (3 matching error issues) vs. ~14,200 tokens (est. for ~850 issue & log lines).",
        trad: {
          tokens: "~19,800",
          trips: "4 trips",
          time: "~9.2s",
          steps: [
            "Injects 32 full JSON schemas into the initial context.",
            "Turn 1: LLM lists open GitHub issues (returns huge JSON).",
            "Turn 2: LLM reads local log files.",
            "Turns 3–4: LLM manually cross-references IDs and writes answer."
          ]
        },
        oneshot: {
          tokens: "~780",
          trips: "1–2 trips*",
          time: "~1.4s",
          steps: [
            "Lean context (search_tools + execute); LLM discovers GitHub and Filesystem signatures on demand via search_tools.",
            "LLM sends a TS pipeline that fetches issues and reads local logs inside the sandbox.",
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

  const previewSrc = currentLang === "en" ? "assets/dashboard-preview-en.jpg" : "assets/dashboard-preview.jpg";
  const showcaseImg = document.getElementById("showcase-img");
  const lightboxImg = document.getElementById("showcase-lightbox-img");
  if (showcaseImg) showcaseImg.src = previewSrc;
  if (lightboxImg) lightboxImg.src = previewSrc;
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
  syncSandboxToggleLabel();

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

function syncSandboxToggleLabel() {
  const details = document.getElementById("sandbox-code-details");
  const toggleEl = document.getElementById("sandbox-code-toggle");
  if (!details || !toggleEl) return;
  const simDict = I18N[currentLang].sim;
  toggleEl.textContent = details.open ? simDict.codeToggleOpen : simDict.codeToggleClosed;
}

function renderScenario(key, animate = true) {
  currentScenario = key;
  clearSimTimers();
  const dict = I18N[currentLang];
  const data = dict.scenarios[key];

  const premiseEl = document.getElementById("sim-premise");
  if (premiseEl) premiseEl.textContent = data.premise;

  document.getElementById("trad-tokens").textContent = data.trad.tokens;
  document.getElementById("trad-trips").textContent = data.trad.trips;
  document.getElementById("trad-time").textContent = data.trad.time;

  document.getElementById("one-tokens").textContent = data.oneshot.tokens;
  const oneTripsEl = document.getElementById("one-trips");
  oneTripsEl.textContent = data.oneshot.trips;
  oneTripsEl.setAttribute("title", dict.sim.tripsTooltip);
  document.getElementById("one-time").textContent = data.oneshot.time;
  document.getElementById("one-code").innerHTML = data.oneshot.code;

  const pctWidth = Math.max(2, Math.round((data.oneNum / data.tradNum) * 1000) / 10);
  const savedPct = Math.round((1 - data.oneNum / data.tradNum) * 100);
  const barEl = document.getElementById("one-token-bar");
  if (barEl) barEl.style.width = `${pctWidth}%`;
  const savingsTag = document.getElementById("one-savings-tag");
  if (savingsTag) savingsTag.textContent = `-${savedPct}% Tokens`;

  const avoidedEl = document.getElementById("one-avoided");
  if (avoidedEl) avoidedEl.innerHTML = data.avoided;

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

  const sandboxDetails = document.getElementById("sandbox-code-details");
  if (sandboxDetails) {
    if (window.matchMedia("(max-width: 768px)").matches) {
      sandboxDetails.open = false;
    }
    syncSandboxToggleLabel();
    sandboxDetails.addEventListener("toggle", syncSandboxToggleLabel);
  }

  document.querySelectorAll("[data-scenario]").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll("[data-scenario]").forEach((b) => {
        b.classList.remove("active");
        b.setAttribute("aria-selected", "false");
      });
      btn.classList.add("active");
      btn.setAttribute("aria-selected", "true");
      renderScenario(btn.getAttribute("data-scenario"), true);
    });
  });

  document.getElementById("replay-sim").addEventListener("click", () => {
    renderScenario(currentScenario, true);
  });

  document.querySelectorAll("[data-profile]").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll("[data-profile]").forEach((b) => {
        b.classList.remove("active");
        b.setAttribute("aria-selected", "false");
      });
      btn.classList.add("active");
      btn.setAttribute("aria-selected", "true");
      renderProfile(btn.getAttribute("data-profile"));
    });
  });

  document.getElementById("copy-snippet").addEventListener("click", (e) => {
    copyText(document.getElementById("profile-snippet").textContent, e.currentTarget);
  });

  document.getElementById("ai-extract-btn").addEventListener("click", runAiExtractPreview);
  document.getElementById("ai-url-select").addEventListener("change", runAiExtractPreview);

  document.querySelectorAll("[data-qs]").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll("[data-qs]").forEach((b) => {
        b.classList.remove("active");
        b.setAttribute("aria-selected", "false");
      });
      btn.classList.add("active");
      btn.setAttribute("aria-selected", "true");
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

  const openBox = document.getElementById("showcase-open");
  const openMobileBox = document.getElementById("showcase-open-mobile");
  const lightbox = document.getElementById("showcase-lightbox");
  const lightboxImg = document.getElementById("showcase-lightbox-img");
  if (lightbox && lightboxImg) {
    const showWith = (src) => {
      if (src) lightboxImg.src = src;
      lightbox.classList.add("open");
    };
    const hide = () => lightbox.classList.remove("open");

    if (openBox) {
      const openDesktop = () => showWith(document.getElementById("showcase-img")?.src);
      openBox.addEventListener("click", openDesktop);
      openBox.addEventListener("keydown", (e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          openDesktop();
        }
      });
    }

    if (openMobileBox) {
      const openMobile = () => showWith(document.getElementById("showcase-mobile-img")?.src);
      openMobileBox.addEventListener("click", openMobile);
      openMobileBox.addEventListener("keydown", (e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          openMobile();
        }
      });
    }

    lightbox.addEventListener("click", hide);
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape") hide();
    });
  }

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

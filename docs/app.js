const SCENARIOS = {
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
};

const PROFILES = {
  "dev-local": {
    allowed: ["sqlserver/staging", "github/work", "filesystem/repo"],
    selfMgmt: { level: "readonly", badge: "tag-amber", desc: "Agente pode consultar status e logs, mas não altera configs." },
    transport: "http"
  },
  "ops-prod": {
    allowed: ["sqlserver/prod", "sqlserver/staging"],
    selfMgmt: { level: "disabled", badge: "tag-rose", desc: "Funções internas do gateway ocultas por segurança." },
    transport: "http"
  },
  "agente-autonomo": {
    allowed: ["sqlserver/staging", "github/work", "filesystem/repo", "manager_mcp/*"],
    selfMgmt: { level: "admin", badge: "tag-emerald", desc: "Agente autorizado a instalar MCPs, reiniciar instâncias e criar perfis." },
    transport: "http"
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

let currentScenario = "sql";
let simTimers = [];

function clearSimTimers() {
  simTimers.forEach(clearTimeout);
  simTimers = [];
}

function renderScenario(key, animate = true) {
  currentScenario = key;
  clearSimTimers();
  const data = SCENARIOS[key];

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
  const p = PROFILES[profileKey];
  document.querySelectorAll("[data-instance]").forEach((node) => {
    const id = node.getAttribute("data-instance");
    const ok = p.allowed.includes(id);
    node.classList.toggle("allowed", ok);
    node.classList.toggle("blocked", !ok);
    const badge = node.querySelector(".inst-status");
    if (badge) badge.textContent = ok ? "Conectado ao perfil" : "Oculto neste perfil";
  });

  const smTag = document.getElementById("self-mgmt-tag");
  smTag.className = `tag ${p.selfMgmt.badge}`;
  smTag.textContent = `selfManagement: ${p.selfMgmt.level}`;
  document.getElementById("self-mgmt-desc").textContent = p.selfMgmt.desc;

  const snippet = `{
  "mcpServers": {
    "codeway-${profileKey}": {
      "type": "streamable-http",
      "url": "http://127.0.0.1:3847/mcp/${profileKey}"
    }
  }
}`;
  document.getElementById("profile-snippet").textContent = snippet;
}

function setLifecycleStep(stepIndex) {
  const steps = document.querySelectorAll(".life-step");
  steps.forEach((el, idx) => {
    el.classList.toggle("active", idx === stepIndex);
  });
  const statusEl = document.getElementById("life-status");
  const messages = [
    "Estado atual: Hibernando · 0 MB de RAM consumidos.",
    "Primeira chamada recebida → Lazy Start subindo processo em ~180ms...",
    "Estado atual: Ativo · Processando chamadas MCP do One-Shot Pipeline.",
    "Ociosidade detectada → Auto-Hibernate liberou RAM com segurança."
  ];
  statusEl.textContent = messages[stepIndex];
}

function runAiExtractPreview() {
  const key = document.getElementById("ai-url-select").value;
  const out = document.getElementById("ai-extract-output");
  out.textContent = "// Lendo README e extraindo configuração via LLM...";
  setTimeout(() => {
    out.textContent = AI_URLS[key].json;
  }, 420);
}

function copyText(text, btn) {
  navigator.clipboard?.writeText(text).then(() => {
    const prev = btn.textContent;
    btn.textContent = "Copiado!";
    setTimeout(() => {
      btn.textContent = prev;
    }, 1400);
  });
}

document.addEventListener("DOMContentLoaded", () => {
  renderScenario("sql", true);
  renderProfile("dev-local");
  setLifecycleStep(0);
  document.getElementById("ai-extract-output").textContent = AI_URLS.postgres.json;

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
    });
  });

  document.getElementById("copy-qs").addEventListener("click", (e) => {
    const isWin = document.getElementById("qs-windows").style.display !== "none";
    const text = isWin
      ? document.getElementById("qs-windows").textContent
      : document.getElementById("qs-cli").textContent;
    copyText(text.trim(), e.currentTarget);
  });
});

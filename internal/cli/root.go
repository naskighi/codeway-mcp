package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/naskighi/codeway-mcp/internal/adminapi"
	"github.com/naskighi/codeway-mcp/internal/aiextract"
	"github.com/naskighi/codeway-mcp/internal/config"
	"github.com/naskighi/codeway-mcp/internal/desktop"
	"github.com/naskighi/codeway-mcp/internal/domain"
	"github.com/naskighi/codeway-mcp/internal/gateway"
	"github.com/naskighi/codeway-mcp/internal/i18n"
	"github.com/naskighi/codeway-mcp/internal/logstore"
	"github.com/naskighi/codeway-mcp/internal/secrets"
	"github.com/naskighi/codeway-mcp/internal/selfrestart"
	"github.com/naskighi/codeway-mcp/internal/supervisor"
	"github.com/naskighi/codeway-mcp/internal/updater"
	"github.com/spf13/cobra"
)

func defaultDataDir() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return ".codeway-mcp"
	}
	return filepath.Join(cfgDir, "codeway-mcp")
}

// NewRootCmd builds the Cobra CLI root command for codeway-mcp.
func NewRootCmd() *cobra.Command {
	var dataDir string
	var adminPort int
	var gatewayPort int
	var langFlag string

	if envLang := os.Getenv("CODEWAY_LANG"); envLang != "" {
		i18n.SetActive("", envLang)
	}

	root := &cobra.Command{
		Use:   "codeway-mcp",
		Short: i18n.T("cli.short"),
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			cfgDir := filepath.Join(dataDir, "config")
			if langFlag != "" {
				i18n.SetActive(cfgDir, langFlag)
				return
			}
			if envLang := os.Getenv("CODEWAY_LANG"); envLang != "" {
				i18n.SetActive(cfgDir, envLang)
				return
			}
			if raw, err := os.ReadFile(filepath.Join(cfgDir, "settings.json")); err == nil {
				var s domain.AppSettings
				if json.Unmarshal(raw, &s) == nil && s.Language != "" {
					i18n.SetActive(cfgDir, s.Language)
				}
			}
		},
	}
	root.PersistentFlags().StringVar(&dataDir, "data-dir", defaultDataDir(), "Config and logs directory")
	root.PersistentFlags().IntVar(&adminPort, "admin-port", 3848, "Admin API port")
	root.PersistentFlags().IntVar(&gatewayPort, "port", 3847, "MCP Gateway port")
	root.PersistentFlags().StringVar(&langFlag, "lang", "", "UI/CLI language (en, pt-BR, or custom <lang>.json in locales/)")

	root.AddCommand(
		newServeCmd(&dataDir, &gatewayPort, &adminPort),
		newDesktopCmd(&dataDir, &gatewayPort, &adminPort),
		newConnectCmd(&gatewayPort),
		newStatusCmd(&adminPort),
		newServerCmd(&dataDir, &adminPort),
		newInstanceCmd(&adminPort),
		newProfileCmd(&adminPort, &gatewayPort),
		newAICmd(&dataDir, &adminPort),
		newSearchCmd(&adminPort),
		newExecCmd(&adminPort),
		newLogsCmd(&adminPort),
		newConfigCmd(&adminPort),
		newUpdateCmd(&adminPort),
		newVersionCmd(),
	)
	return root
}

func newServeCmd(dataDir *string, gwPort, admPort *int) *cobra.Command {
	var host string
	var allowRemote bool
	var publicURL string
	var adminPassword string

	cmd := &cobra.Command{
		Use:   "serve",
		Short: i18n.T("cli.serve_short"),
		RunE: func(cmd *cobra.Command, args []string) error {
			// After "restart now" the previous process may still hold the ports for a moment.
			selfrestart.WaitIfRestarted()
			if !cmd.Flags().Changed("host") {
				if v := strings.TrimSpace(os.Getenv("CODEWAY_HOST")); v != "" {
					host = v
				}
			}
			if !cmd.Flags().Changed("allow-remote") {
				if v := strings.TrimSpace(os.Getenv("CODEWAY_ALLOW_REMOTE")); strings.EqualFold(v, "true") || v == "1" {
					allowRemote = true
				}
			}
			if !cmd.Flags().Changed("public-url") {
				publicURL = strings.TrimSpace(os.Getenv("CODEWAY_PUBLIC_URL"))
			}
			if !cmd.Flags().Changed("admin-password") {
				adminPassword = os.Getenv("CODEWAY_ADMIN_PASSWORD")
			}

			isNonLoopback := host != "" && host != "127.0.0.1" && host != "::1" && !strings.EqualFold(host, "localhost")
			if isNonLoopback && !allowRemote {
				return fmt.Errorf("bind em %q requer --allow-remote explícito para segurança", host)
			}

			// Single-instance probe (only on loopback)
			if !allowRemote {
				probeClient := &http.Client{Timeout: 800 * time.Millisecond}
				if resp, err := probeClient.Get(fmt.Sprintf("http://127.0.0.1:%d/api/system/status", *admPort)); err == nil {
					_ = resp.Body.Close()
					return fmt.Errorf("outra instância do codeway-mcp já está rodando na porta %d", *admPort)
				}
			}

			cfgDir := filepath.Join(*dataDir, "config")
			logDir := filepath.Join(*dataDir, "logs")

			store := config.NewStore(cfgDir)
			if err := store.Load(); err != nil {
				return err
			}
			defer store.Close()

			logs, err := logstore.Open(logDir)
			if err != nil {
				return err
			}
			defer logs.Close()

			settings := store.GetSettings()
			if cmd.Flags().Changed("port") {
				settings.GatewayPort = *gwPort
			}
			if cmd.Flags().Changed("admin-port") {
				settings.AdminPort = *admPort
			}
			if strings.TrimSpace(adminPassword) != "" {
				hash, err := config.HashPassword(adminPassword)
				if err != nil {
					return err
				}
				settings.AdminPasswordHash = hash
				if err := store.SaveSettings(settings); err != nil {
					return err
				}
			}
			if allowRemote && settings.AdminPasswordHash == "" {
				return fmt.Errorf("modo remoto (--allow-remote) exige senha admin: defina --admin-password ou CODEWAY_ADMIN_PASSWORD")
			}

			var publicOrigin string
			if publicURL != "" {
				if u, err := url.Parse(publicURL); err == nil && u.Scheme != "" && u.Host != "" {
					publicOrigin = u.Scheme + "://" + u.Host
				}
			}

			_, _ = logs.Prune(settings.LogRetentionDays)

			sup := supervisor.New(store, logs)
			gw := gateway.New(store, sup, logs)

			ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer cancel()

			go startLogPruneLoop(ctx, store, logs)

			adm := adminapi.New(store, sup, logs, gw, cancel)
			if allowRemote {
				gw.SetRemoteConfig(true, publicOrigin)
				adm.SetRemoteConfig(true, publicOrigin)
			}

			store.OnExternalChange(func(file string) {
				if file == "servers" {
					sup.SyncFromConfig()
				}
			})

			bindHost := host
			if bindHost == "" {
				bindHost = "127.0.0.1"
			}
			if err := gw.StartAt(bindHost, settings.GatewayPort); err != nil {
				return fmt.Errorf("falha ao iniciar Gateway na porta %d: %w", settings.GatewayPort, err)
			}
			if err := adm.StartAt(bindHost, settings.AdminPort); err != nil {
				_ = gw.Stop(context.Background())
				return fmt.Errorf("falha ao iniciar Admin API na porta %d: %w", settings.AdminPort, err)
			}
			adm.SetPorts(settings.GatewayPort, settings.AdminPort)

			sup.StartAlwaysOn(ctx)
			displayHost := bindHost
			if displayHost == "0.0.0.0" {
				displayHost = "0.0.0.0"
			}
			fmt.Fprintf(os.Stderr, "[codeway-mcp] Gateway Code Mode ativo em http://%s/mcp/<perfil> (allowRemote=%v)\n", net.JoinHostPort(displayHost, fmt.Sprintf("%d", settings.GatewayPort)), allowRemote)
			fmt.Fprintf(os.Stderr, "[codeway-mcp] Admin API ativa em http://%s/api\n", net.JoinHostPort(displayHost, fmt.Sprintf("%d", settings.AdminPort)))

			<-ctx.Done()
			fmt.Fprintln(os.Stderr, "[codeway-mcp] Encerrando graciosamente...")

			shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer shutCancel()
			_ = gw.Stop(shutCtx)
			_ = adm.Stop(shutCtx)
			sup.Shutdown()
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "host", "127.0.0.1", "Endereço de bind (ex: 127.0.0.1 ou 0.0.0.0)")
	cmd.Flags().BoolVar(&allowRemote, "allow-remote", false, "Habilita modo Cloud (autenticação obrigatória na Admin API e Bearer Token por perfil no Gateway)")
	cmd.Flags().StringVar(&publicURL, "public-url", "", "URL pública do proxy reverso (ex: https://mcp.seudominio.com)")
	cmd.Flags().StringVar(&adminPassword, "admin-password", "", "Define/atualiza a senha do painel Admin para modo remoto")
	return cmd
}

func newDesktopCmd(dataDir *string, gwPort, admPort *int) *cobra.Command {
	var noOpen bool
	cmd := &cobra.Command{
		Use:   "desktop",
		Short: i18n.T("cli.desktop_short"),
		RunE: func(cmd *cobra.Command, args []string) error {
			// After "restart now" the previous process may still hold the ports for a moment.
			selfrestart.WaitIfRestarted()
			// The GUI build has no console: keep a small log file for diagnostics.
			dlog := func(string, ...any) {}
			if err := os.MkdirAll(filepath.Join(*dataDir, "logs"), 0o755); err == nil {
				if f, err := os.OpenFile(filepath.Join(*dataDir, "logs", "desktop.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
					defer f.Close()
					dlog = func(format string, a ...any) {
						fmt.Fprintf(f, time.Now().Format("15:04:05.000")+" "+format+"\n", a...)
					}
				}
			}
			dlog("desktop start version=%s", updater.Version)

			uiURL := fmt.Sprintf("http://127.0.0.1:%d", *admPort)
			probeClient := &http.Client{Timeout: 800 * time.Millisecond}
			if resp, err := probeClient.Get(uiURL + "/api/system/status"); err == nil {
				_ = resp.Body.Close()
				dlog("instancia existente detectada em %s; abrindo janela e saindo", uiURL)
				if !noOpen {
					_ = desktop.OpenAppWindow(uiURL)
				}
				return nil
			}

			cfgDir := filepath.Join(*dataDir, "config")
			logDir := filepath.Join(*dataDir, "logs")
			store := config.NewStore(cfgDir)
			if err := store.Load(); err != nil {
				return err
			}
			defer store.Close()

			logs, err := logstore.Open(logDir)
			if err != nil {
				return err
			}
			defer logs.Close()

			settings := store.GetSettings()
			if cmd.Flags().Changed("port") {
				settings.GatewayPort = *gwPort
			}
			if cmd.Flags().Changed("admin-port") {
				settings.AdminPort = *admPort
			}
			uiURL = fmt.Sprintf("http://127.0.0.1:%d", settings.AdminPort)

			_, _ = logs.Prune(settings.LogRetentionDays)
			sup := supervisor.New(store, logs)
			gw := gateway.New(store, sup, logs)

			ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer cancel()

			go startLogPruneLoop(ctx, store, logs)

			adm := adminapi.New(store, sup, logs, gw, cancel)
			store.OnExternalChange(func(file string) {
				if file == "servers" {
					sup.SyncFromConfig()
				}
			})

			if err := gw.Start(settings.GatewayPort); err != nil {
				return fmt.Errorf("falha ao iniciar Gateway na porta %d: %w", settings.GatewayPort, err)
			}
			if err := adm.Start(settings.AdminPort); err != nil {
				_ = gw.Stop(context.Background())
				return fmt.Errorf("falha ao iniciar Admin API na porta %d: %w", settings.AdminPort, err)
			}
			adm.SetPorts(settings.GatewayPort, settings.AdminPort)

			sup.StartAlwaysOn(ctx)
			dlog("servidores ativos gateway=%d admin=%d", settings.GatewayPort, settings.AdminPort)
			if !noOpen {
				_ = desktop.OpenAppWindow(uiURL)
			}

			dlog("iniciando system tray")
			defer func() { dlog("desktop encerrado (ctx err=%v)", ctx.Err()) }()
			_ = desktop.RunTray(
				ctx,
				func() { _ = desktop.OpenAppWindow(uiURL) },
				func() { _ = desktop.OpenBrowser(uiURL) },
				func() {
					sup.Shutdown()
					sup.StartAlwaysOn(context.Background())
				},
				func() { cancel() },
			)

			shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer shutCancel()
			_ = gw.Stop(shutCtx)
			_ = adm.Stop(shutCtx)
			sup.Shutdown()
			return nil
		},
	}
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "Inicia minimizado na bandeja sem abrir a janela imediatamente")
	return cmd
}

func newConnectCmd(gwPort *int) *cobra.Command {
	var profile string
	var token string
	cmd := &cobra.Command{
		Use:   "connect",
		Short: "Ponte stdio <-> Gateway HTTP MCP para um perfil",
		RunE: func(cmd *cobra.Command, args []string) error {
			if profile == "" {
				return fmt.Errorf("--profile é obrigatório")
			}
			if token == "" {
				token = strings.TrimSpace(os.Getenv("CODEWAY_MCP_TOKEN"))
			}
			endpoint := fmt.Sprintf("http://127.0.0.1:%d/mcp/%s", *gwPort, profile)
			httpClient := &http.Client{}

			scanner := bufio.NewScanner(os.Stdin)
			scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)

			var sessMu sync.Mutex
			var outMu sync.Mutex
			var reinitMu sync.Mutex
			var sessionID string
			var initLine string

			doPost := func(payload string, sid string) (*http.Response, []byte, error) {
				req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(payload))
				if err != nil {
					return nil, nil, err
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Accept", "application/json, text/event-stream")
				if token != "" {
					req.Header.Set("Authorization", "Bearer "+token)
				}
				if sid != "" {
					req.Header.Set("Mcp-Session-Id", sid)
				}
				resp, err := httpClient.Do(req)
				if err != nil {
					return nil, nil, err
				}
				body, _ := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				return resp, body, nil
			}

			reinitSession := func(failedSid string) (string, error) {
				reinitMu.Lock()
				defer reinitMu.Unlock()
				sessMu.Lock()
				curSid := sessionID
				savedInit := initLine
				sessMu.Unlock()
				if curSid != "" && curSid != failedSid {
					return curSid, nil
				}
				if savedInit == "" {
					return "", fmt.Errorf("sessão expirada e initialize original ausente")
				}
				var lastErr error
				for attempt := 0; attempt < 5; attempt++ {
					resp, _, err := doPost(savedInit, "")
					if err == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
						newSid := resp.Header.Get("Mcp-Session-Id")
						sessMu.Lock()
						sessionID = newSid
						sessMu.Unlock()
						_, _, _ = doPost(`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`, newSid)
						return newSid, nil
					}
					if err != nil {
						lastErr = err
					} else {
						lastErr = fmt.Errorf("http %d", resp.StatusCode)
					}
					time.Sleep(time.Duration(attempt+1) * 400 * time.Millisecond)
				}
				return "", lastErr
			}

			defer func() {
				sessMu.Lock()
				sid := sessionID
				sessMu.Unlock()
				if sid != "" {
					req, err := http.NewRequest(http.MethodDelete, endpoint, nil)
					if err == nil {
						req.Header.Set("Mcp-Session-Id", sid)
						if token != "" {
							req.Header.Set("Authorization", "Bearer "+token)
						}
						if resp, err := httpClient.Do(req); err == nil {
							_ = resp.Body.Close()
						}
					}
				}
			}()

			var wg sync.WaitGroup
			for scanner.Scan() {
				line := strings.TrimSpace(scanner.Text())
				if line == "" {
					continue
				}
				var probe struct {
					Method string `json:"method"`
				}
				isInit := json.Unmarshal([]byte(line), &probe) == nil && probe.Method == "initialize"
				if isInit {
					sessMu.Lock()
					initLine = line
					sessMu.Unlock()
				}

				wg.Add(1)
				go func(rawLine string, initCall bool) {
					defer wg.Done()
					sessMu.Lock()
					sid := sessionID
					sessMu.Unlock()
					if initCall {
						sid = ""
					}

					resp, body, err := doPost(rawLine, sid)
					if !initCall && (err != nil || (resp != nil && resp.StatusCode == http.StatusNotFound && sid != "")) {
						if newSid, rErr := reinitSession(sid); rErr == nil {
							resp, body, err = doPost(rawLine, newSid)
						}
					}
					if err != nil {
						fmt.Fprintf(os.Stderr, "[codeway-mcp connect] Erro de conexão com Gateway (%s): %v\n", endpoint, err)
						return
					}
					if newSid := resp.Header.Get("Mcp-Session-Id"); newSid != "" {
						sessMu.Lock()
						sessionID = newSid
						sessMu.Unlock()
					}
					if resp.StatusCode == http.StatusNotFound {
						fmt.Fprintf(os.Stderr, "[codeway-mcp connect] perfil %q não encontrado no Gateway\n", profile)
						return
					}
					if resp.StatusCode == http.StatusAccepted {
						return // notification accepted, no response body
					}
					trimmed := strings.TrimSpace(string(body))
					if trimmed != "" {
						outMu.Lock()
						fmt.Println(trimmed)
						outMu.Unlock()
					}
				}(line, isInit)
			}
			wg.Wait()
			return scanner.Err()
		},
	}
	cmd.Flags().StringVar(&profile, "profile", "", "Nome do perfil MCP")
	cmd.Flags().StringVar(&token, "token", "", "Bearer token do perfil (ou env CODEWAY_MCP_TOKEN)")
	return cmd
}

func newStatusCmd(admPort *int) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: i18n.T("cli.status_short"),
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := apiCall(*admPort, http.MethodGet, "/api/system/status", nil)
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	}
}

func parseKeyValueSlice(pairs []string) map[string]string {
	if len(pairs) == 0 {
		return nil
	}
	m := make(map[string]string, len(pairs))
	for _, p := range pairs {
		if k, v, ok := strings.Cut(p, "="); ok && strings.TrimSpace(k) != "" {
			m[strings.TrimSpace(k)] = v
		}
	}
	return m
}

func newServerCmd(dataDir *string, admPort *int) *cobra.Command {
	srvCmd := &cobra.Command{Use: "server", Short: "Gerencia servidores MCP"}

	srvCmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "Lista servidores e status das instâncias",
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := apiCall(*admPort, http.MethodGet, "/api/servers", nil)
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	})

	var command, url, srvType, desc, lifecycle string
	var srvArgs, envPairs, headerPairs []string
	addCmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Cadastra um novo servidor MCP",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			payload := domain.ServerConfig{
				Name:        args[0],
				Command:     command,
				Args:        srvArgs,
				Env:         parseKeyValueSlice(envPairs),
				URL:         url,
				Headers:     parseKeyValueSlice(headerPairs),
				Type:        domain.TransportType(srvType),
				Description: desc,
				Lifecycle:   domain.LifecycleMode(lifecycle),
			}
			data, err := apiCall(*admPort, http.MethodPost, "/api/servers", payload)
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	}
	addCmd.Flags().StringVar(&command, "command", "", "Comando stdio")
	addCmd.Flags().StringSliceVar(&srvArgs, "args", nil, "Argumentos")
	addCmd.Flags().StringSliceVar(&envPairs, "env", nil, "Variáveis de ambiente KEY=VALUE")
	addCmd.Flags().StringVar(&url, "url", "", "URL remota (sse/streamable-http)")
	addCmd.Flags().StringSliceVar(&headerPairs, "header", nil, "Headers HTTP KEY=VALUE")
	addCmd.Flags().StringVar(&srvType, "type", "stdio", "Transporte (stdio|sse|streamable-http)")
	addCmd.Flags().StringVar(&desc, "description", "", "Descrição")
	addCmd.Flags().StringVar(&lifecycle, "lifecycle", "lazy", "Ciclo de vida (lazy|always-on)")
	srvCmd.AddCommand(addCmd)

	var urlOverrideName string
	var urlDryRun bool
	addURLCmd := &cobra.Command{
		Use:   "add-url <url>",
		Short: i18n.T("cli.add_url_short"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			targetURL := args[0]
			data, err := apiCall(*admPort, http.MethodPost, "/api/servers/extract-url", map[string]any{
				"url":     targetURL,
				"name":    urlOverrideName,
				"install": !urlDryRun,
			})
			if err == nil {
				printPrettyJSON(data)
				return nil
			}
			if !strings.Contains(err.Error(), "não foi possível conectar ao daemon") {
				return err
			}
			// Fallback offline: opera direto no diretório de configuração local
			store := config.NewStore(filepath.Join(*dataDir, "config"))
			if err := store.Load(); err != nil {
				return err
			}
			defer store.Close()

			aiCfg := store.GetSettings().AI
			secretMgr := secrets.NewManager(func() map[string]domain.SecretProviderConfig { return store.GetSettings().SecretProviders })
			resolvedKey, keyErr := secretMgr.Resolve(cmd.Context(), aiCfg.APIKey)
			if keyErr != nil {
				return keyErr
			}
			aiCfg.APIKey = resolvedKey
			cfg, exErr := aiextract.ExtractServerFromURL(cmd.Context(), aiCfg, targetURL)
			if exErr != nil {
				return exErr
			}
			if strings.TrimSpace(urlOverrideName) != "" {
				cfg.Name = strings.TrimSpace(urlOverrideName)
			}
			if err := domain.ValidateSlug(cfg.Name); err != nil {
				return err
			}
			if !urlDryRun {
				servers := store.GetServers()
				for _, existing := range servers {
					if existing.Name == cfg.Name {
						return fmt.Errorf("servidor %q já existe", cfg.Name)
					}
				}
				servers = append(servers, cfg)
				if err := store.SaveServers(servers); err != nil {
					return err
				}
			}
			b, _ := json.Marshal(map[string]any{"server": cfg, "installed": !urlDryRun})
			printPrettyJSON(b)
			return nil
		},
	}
	addURLCmd.Flags().StringVar(&urlOverrideName, "name", "", "Sobrescrever o nome (slug) sugerido pela IA")
	addURLCmd.Flags().BoolVar(&urlDryRun, "dry-run", false, "Apenas exibe o JSON extraído pela IA sem salvar")
	srvCmd.AddCommand(addURLCmd)

	var runInst, runArgsJSON string
	runToolCmd := &cobra.Command{
		Use:   "run-tool <server> <tool>",
		Short: "Executa manualmente uma tool específica de um servidor/instância",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var parsedArgs map[string]any
			if strings.TrimSpace(runArgsJSON) != "" {
				if err := json.Unmarshal([]byte(runArgsJSON), &parsedArgs); err != nil {
					return fmt.Errorf("--args deve ser um objeto JSON válido: %w", err)
				}
			}
			data, err := apiCall(*admPort, http.MethodPost, fmt.Sprintf("/api/servers/%s/tools/%s/run?instance=%s", args[0], args[1], runInst), map[string]any{
				"arguments": parsedArgs,
			})
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	}
	runToolCmd.Flags().StringVar(&runInst, "instance", "default", "Instância alvo")
	runToolCmd.Flags().StringVar(&runArgsJSON, "args", "{}", "Argumentos em JSON")
	srvCmd.AddCommand(runToolCmd)

	srvCmd.AddCommand(&cobra.Command{
		Use:   "remove <name>",
		Short: "Remove um servidor MCP",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := apiCall(*admPort, http.MethodDelete, "/api/servers/"+args[0], nil)
			if err != nil {
				return err
			}
			fmt.Printf("Servidor %q removido.\n", args[0])
			return nil
		},
	})

	for _, act := range []string{"start", "stop", "refresh"} {
		action := act
		srvCmd.AddCommand(&cobra.Command{
			Use:   action + " <name> [instance]",
			Short: fmt.Sprintf("Executa %s em um servidor/instância", action),
			Args:  cobra.RangeArgs(1, 2),
			RunE: func(cmd *cobra.Command, args []string) error {
				inst := "default"
				if len(args) == 2 {
					inst = args[1]
				}
				data, err := apiCall(*admPort, http.MethodPost, fmt.Sprintf("/api/servers/%s/%s?instance=%s", args[0], action, inst), nil)
				if err != nil {
					return err
				}
				printPrettyJSON(data)
				return nil
			},
		})
	}

	srvCmd.AddCommand(&cobra.Command{
		Use:   "inspect <name> [instance]",
		Short: "Mostra catálogo e assinatura TypeScript do servidor",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			inst := "default"
			if len(args) == 2 {
				inst = args[1]
			}
			data, err := apiCall(*admPort, http.MethodGet, fmt.Sprintf("/api/servers/%s/catalog?instance=%s", args[0], inst), nil)
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	})

	var importFile, singleName string
	impCmd := &cobra.Command{
		Use:   "import",
		Short: i18n.T("cli.import_short"),
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, err := os.ReadFile(importFile)
			if err != nil {
				return err
			}
			data, err := apiCall(*admPort, http.MethodPost, "/api/servers/import", map[string]string{
				"rawJson": string(raw),
				"name":    singleName,
			})
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	}
	impCmd.Flags().StringVar(&importFile, "file", "", "Arquivo JSON")
	impCmd.Flags().StringVar(&singleName, "name", "", "Nome caso seja servidor único sem nome")
	_ = impCmd.MarkFlagRequired("file")
	srvCmd.AddCommand(impCmd)

	return srvCmd
}

func newInstanceCmd(admPort *int) *cobra.Command {
	instCmd := &cobra.Command{Use: "instance", Short: "Gerencia múltiplas instâncias de um servidor"}

	var desc, url, lifecycle string
	var envPairs []string
	addCmd := &cobra.Command{
		Use:   "add <server> <instance>",
		Short: "Adiciona uma nova instância nomeada a um servidor existente",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			envMap := make(map[string]string)
			for _, p := range envPairs {
				if k, v, ok := strings.Cut(p, "="); ok {
					envMap[k] = v
				}
			}
			inst := domain.InstanceConfig{
				Name:        args[1],
				Description: desc,
				URL:         url,
				Lifecycle:   domain.LifecycleMode(lifecycle),
				Env:         envMap,
			}
			data, err := apiCall(*admPort, http.MethodPost, fmt.Sprintf("/api/servers/%s/instances", args[0]), inst)
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	}
	addCmd.Flags().StringVar(&desc, "description", "", "Descrição da instância")
	addCmd.Flags().StringVar(&url, "url", "", "Override de URL")
	addCmd.Flags().StringVar(&lifecycle, "lifecycle", "", "lazy|always-on")
	addCmd.Flags().StringSliceVar(&envPairs, "env", nil, "Variáveis KEY=VALUE")
	instCmd.AddCommand(addCmd)

	instCmd.AddCommand(&cobra.Command{
		Use:   "remove <server> <instance>",
		Short: "Remove uma instância de um servidor",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := apiCall(*admPort, http.MethodDelete, fmt.Sprintf("/api/servers/%s/instances/%s", args[0], args[1]), nil)
			if err != nil {
				return err
			}
			fmt.Printf("Instância %s/%s removida.\n", args[0], args[1])
			return nil
		},
	})
	return instCmd
}

func newProfileCmd(admPort, gwPort *int) *cobra.Command {
	profCmd := &cobra.Command{Use: "profile", Short: "Gerencia perfis de acesso"}

	profCmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "Lista todos os perfis",
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := apiCall(*admPort, http.MethodGet, "/api/profiles", nil)
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	})

	var desc, selfMgmt string
	var servers []string
	createCmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Cria um novo perfil",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			acc := make(map[string]domain.ProfileServerAccess)
			for _, s := range servers {
				if srv, inst, ok := strings.Cut(s, "/"); ok {
					cur := acc[srv]
					cur.Enabled = true
					cur.Instances = append(cur.Instances, inst)
					acc[srv] = cur
				} else {
					acc[s] = domain.ProfileServerAccess{Enabled: true}
				}
			}
			prof := domain.Profile{
				Name:           args[0],
				Description:    desc,
				Access:         acc,
				SelfManagement: domain.SelfManagementLevel(selfMgmt),
			}
			data, err := apiCall(*admPort, http.MethodPost, "/api/profiles", prof)
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	}
	createCmd.Flags().StringVar(&desc, "description", "", "Descrição")
	createCmd.Flags().StringVar(&selfMgmt, "self-management", "disabled", "disabled|readonly|admin")
	createCmd.Flags().StringSliceVar(&servers, "server", nil, "Servidores ou servidor/instancia habilitados")
	profCmd.AddCommand(createCmd)

	profCmd.AddCommand(&cobra.Command{
		Use:   "delete <name>",
		Short: "Exclui um perfil",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := apiCall(*admPort, http.MethodDelete, "/api/profiles/"+args[0], nil)
			if err != nil {
				return err
			}
			fmt.Printf("Perfil %q removido.\n", args[0])
			return nil
		},
	})

	profCmd.AddCommand(&cobra.Command{
		Use:   "snippet <name>",
		Short: "Gera snippet JSON de configuração para clientes MCP",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			snip := map[string]any{
				"mcpServers": map[string]any{
					"manager-" + args[0]: map[string]any{
						"type": "streamable-http",
						"url":  fmt.Sprintf("http://127.0.0.1:%d/mcp/%s", *gwPort, args[0]),
					},
				},
			}
			b, _ := json.MarshalIndent(snip, "", "  ")
			fmt.Println(string(b))
			return nil
		},
	})

	profCmd.AddCommand(&cobra.Command{
		Use:   "token <name>",
		Short: "Gera/rotaciona Bearer token de autenticação para um perfil (modo Cloud)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := apiCall(*admPort, http.MethodPost, "/api/profiles/"+args[0]+"/token", nil)
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	})

	profCmd.AddCommand(&cobra.Command{
		Use:   "token-revoke <name>",
		Short: "Revoga o Bearer token de um perfil",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := apiCall(*admPort, http.MethodDelete, "/api/profiles/"+args[0]+"/token", nil)
			if err != nil {
				return err
			}
			fmt.Printf("Token do perfil %q revogado.\n", args[0])
			return nil
		},
	})

	return profCmd
}

func newAICmd(dataDir *string, admPort *int) *cobra.Command {
	aiCmd := &cobra.Command{
		Use:   "ai",
		Short: i18n.T("cli.ai_short"),
	}

	aiCmd.AddCommand(&cobra.Command{
		Use:   "show",
		Short: "Exibe a configuração atual da API de IA",
		RunE: func(cmd *cobra.Command, args []string) error {
			if data, err := apiCall(*admPort, http.MethodGet, "/api/settings", nil); err == nil {
				var st domain.AppSettings
				if json.Unmarshal(data, &st) == nil {
					b, _ := json.Marshal(st.AI)
					printPrettyJSON(b)
					return nil
				}
			}
			store := config.NewStore(filepath.Join(*dataDir, "config"))
			if err := store.Load(); err != nil {
				return err
			}
			defer store.Close()
			ai := store.GetSettings().AI
			if ai.APIKey != "" {
				ai.HasAPIKey = true
				ai.APIKey = domain.MaskSecretValue(ai.APIKey)
			}
			b, _ := json.Marshal(ai)
			printPrettyJSON(b)
			return nil
		},
	})

	var baseURL, apiKey, model string
	var clearKey bool
	cfgCmd := &cobra.Command{
		Use:   "config",
		Short: "Define base-url, api-key e model da API compatível com OpenAI",
		RunE: func(cmd *cobra.Command, args []string) error {
			// Tenta via daemon online primeiro
			if data, err := apiCall(*admPort, http.MethodGet, "/api/settings", nil); err == nil {
				var st domain.AppSettings
				if err := json.Unmarshal(data, &st); err != nil {
					return err
				}
				if cmd.Flags().Changed("base-url") {
					st.AI.BaseURL = strings.TrimSpace(baseURL)
				}
				if cmd.Flags().Changed("model") {
					st.AI.Model = strings.TrimSpace(model)
				}
				if clearKey {
					st.AI.APIKey = "__CLEAR__"
				} else if cmd.Flags().Changed("api-key") {
					st.AI.APIKey = strings.TrimSpace(apiKey)
				}
				res, err := apiCall(*admPort, http.MethodPut, "/api/settings", st)
				if err != nil {
					return err
				}
				var updated domain.AppSettings
				_ = json.Unmarshal(res, &updated)
				b, _ := json.Marshal(updated.AI)
				printPrettyJSON(b)
				return nil
			}

			// Fallback offline direto no arquivo settings.json
			store := config.NewStore(filepath.Join(*dataDir, "config"))
			if err := store.Load(); err != nil {
				return err
			}
			defer store.Close()
			st := store.GetSettings()
			if cmd.Flags().Changed("base-url") {
				st.AI.BaseURL = strings.TrimSpace(baseURL)
			}
			if cmd.Flags().Changed("model") {
				st.AI.Model = strings.TrimSpace(model)
			}
			if clearKey {
				st.AI.APIKey = ""
			} else if cmd.Flags().Changed("api-key") {
				st.AI.APIKey = strings.TrimSpace(apiKey)
			}
			if err := store.SaveSettings(st); err != nil {
				return err
			}
			out := st.AI
			if out.APIKey != "" {
				out.HasAPIKey = true
				out.APIKey = adminapi.MaskedSecret
			}
			b, _ := json.Marshal(out)
			printPrettyJSON(b)
			return nil
		},
	}
	cfgCmd.Flags().StringVar(&baseURL, "base-url", "", "Endpoint compatível com OpenAI (ex: https://api.openai.com/v1)")
	cfgCmd.Flags().StringVar(&apiKey, "api-key", "", "Chave de API (Bearer token)")
	cfgCmd.Flags().StringVar(&model, "model", "", "Nome do modelo (ex: gpt-4o-mini)")
	cfgCmd.Flags().BoolVar(&clearKey, "clear-key", false, "Remove a API Key salva")
	aiCmd.AddCommand(cfgCmd)

	return aiCmd
}

func newSearchCmd(admPort *int) *cobra.Command {
	var profile, srvFilter string
	cmd := &cobra.Command{
		Use:   "search [query]",
		Short: "Executa search_tools do Code Mode e imprime assinaturas TypeScript",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q := "*"
			if len(args) == 1 {
				q = args[0]
			}
			data, err := apiCall(*admPort, http.MethodPost, "/api/codemode/search", map[string]any{
				"profile": profile,
				"query":   q,
				"server":  srvFilter,
			})
			if err != nil {
				return err
			}
			var res struct {
				Signatures string `json:"signatures"`
			}
			_ = json.Unmarshal(data, &res)
			fmt.Println(res.Signatures)
			return nil
		},
	}
	cmd.Flags().StringVar(&profile, "profile", "", "Perfil alvo")
	cmd.Flags().StringVar(&srvFilter, "server", "", "Filtrar por servidor")
	_ = cmd.MarkFlagRequired("profile")
	return cmd
}

func newExecCmd(admPort *int) *cobra.Command {
	var profile, code, filePath string
	cmd := &cobra.Command{
		Use:   "exec",
		Short: "Executa um script JS/TS na sandbox Code Mode pelo terminal",
		RunE: func(cmd *cobra.Command, args []string) error {
			if filePath != "" {
				b, err := os.ReadFile(filePath)
				if err != nil {
					return err
				}
				code = string(b)
			}
			if strings.TrimSpace(code) == "" {
				return fmt.Errorf("informe --code ou --file")
			}
			data, err := apiCall(*admPort, http.MethodPost, "/api/codemode/execute", map[string]any{
				"profile": profile,
				"code":    code,
			})
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	}
	cmd.Flags().StringVar(&profile, "profile", "", "Perfil alvo")
	cmd.Flags().StringVar(&code, "code", "", "Script TypeScript/JavaScript")
	cmd.Flags().StringVar(&filePath, "file", "", "Arquivo .ts/.js")
	_ = cmd.MarkFlagRequired("profile")
	return cmd
}

func newLogsCmd(admPort *int) *cobra.Command {
	var profile, srv string
	var follow bool
	var limit int
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Consulta logs de auditoria ou acompanha em tempo real (--follow)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if follow {
				url := fmt.Sprintf("http://127.0.0.1:%d/api/logs/stream", *admPort)
				resp, err := http.Get(url)
				if err != nil {
					return err
				}
				defer resp.Body.Close()
				sc := bufio.NewScanner(resp.Body)
				for sc.Scan() {
					line := sc.Text()
					if strings.HasPrefix(line, "data:") {
						fmt.Println(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
					}
				}
				return sc.Err()
			}
			path := fmt.Sprintf("/api/logs?limit=%d&profile=%s&server=%s", limit, profile, srv)
			data, err := apiCall(*admPort, http.MethodGet, path, nil)
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	}
	cmd.Flags().StringVar(&profile, "profile", "", "Filtrar por perfil")
	cmd.Flags().StringVar(&srv, "server", "", "Filtrar por servidor")
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Streaming em tempo real")
	cmd.Flags().IntVar(&limit, "limit", 50, "Limite de registros")
	return cmd
}

func newConfigCmd(admPort *int) *cobra.Command {
	cfgCmd := &cobra.Command{Use: "config", Short: "Exportação e importação de backup completo"}

	var expSecrets bool
	var expPassword string
	expCmd := &cobra.Command{
		Use:   "export",
		Short: "Exporta servidores, perfis e configurações",
		RunE: func(cmd *cobra.Command, args []string) error {
			var data []byte
			var err error
			if expSecrets {
				if strings.TrimSpace(expPassword) == "" {
					return fmt.Errorf("--password é obrigatório quando --include-secrets está ativo")
				}
				data, err = apiCall(*admPort, http.MethodPost, "/api/config/export", map[string]any{
					"includeSecrets": true,
					"password":       expPassword,
				})
			} else {
				data, err = apiCall(*admPort, http.MethodGet, "/api/config/export", nil)
			}
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	}
	expCmd.Flags().BoolVar(&expSecrets, "include-secrets", false, "Inclui segredos (Env, Headers, OAuth, API Key) em backup criptografado")
	expCmd.Flags().StringVar(&expPassword, "password", "", "Senha para criptografar o backup quando --include-secrets for usado")
	cfgCmd.AddCommand(expCmd)

	var file, impPassword string
	imp := &cobra.Command{
		Use:   "import",
		Short: "Importa backup completo",
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			var body any
			if err := json.Unmarshal(raw, &body); err != nil {
				return err
			}
			if impPassword != "" {
				body = map[string]any{"backup": body, "password": impPassword}
			}
			data, err := apiCall(*admPort, http.MethodPost, "/api/config/import", body)
			if err != nil {
				return err
			}
			printPrettyJSON(data)
			return nil
		},
	}
	imp.Flags().StringVar(&file, "file", "", "Arquivo de backup JSON")
	imp.Flags().StringVar(&impPassword, "password", "", "Senha para descriptografar backup criptografado")
	_ = imp.MarkFlagRequired("file")
	cfgCmd.AddCommand(imp)
	return cfgCmd
}

func apiCall(port int, method, path string, body any) ([]byte, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), rdr)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if admTok := strings.TrimSpace(os.Getenv("CODEWAY_ADMIN_TOKEN")); admTok != "" {
		req.Header.Set("Authorization", "Bearer "+admTok)
	}
	client := &http.Client{Timeout: 65 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("não foi possível conectar ao daemon em 127.0.0.1:%d (%v)", port, err)
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("API error (%d): %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	return respBytes, nil
}

func printPrettyJSON(raw []byte) {
	var v any
	if err := json.Unmarshal(raw, &v); err == nil {
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(b))
		return
	}
	fmt.Println(string(raw))
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Exibe a versão atual do codeway-mcp",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Printf("codeway-mcp version %s\n", updater.Version)
		},
	}
}

func newUpdateCmd(admPort *int) *cobra.Command {
	updateCmd := &cobra.Command{Use: "update", Short: i18n.T("cli.update_short")}

	// update check
	updateCmd.AddCommand(&cobra.Command{
		Use:   "check",
		Short: "Verifica se há uma nova versão disponível",
		RunE: func(cmd *cobra.Command, args []string) error {
			// Try via daemon API first
			if data, err := apiCall(*admPort, http.MethodGet, "/api/system/update/check", nil); err == nil {
				printPrettyJSON(data)
				return nil
			}

			// Fallback: check directly
			fmt.Println("Verificando atualizações...")
			info, err := updater.CheckForUpdate(cmd.Context())
			if err != nil {
				return err
			}

			if info.UpdateAvailable {
				fmt.Printf("\n✨ Nova versão disponível: %s (atual: %s)\n", info.LatestVersion, info.CurrentVersion)
				fmt.Printf("   Publicada em: %s\n", info.PublishedAt.Format("02/01/2006 15:04"))
				if info.DownloadURL != "" {
					fmt.Printf("   Download: %s (%.2f MB)\n", info.AssetName, float64(info.AssetSize)/1024/1024)
				}
				fmt.Printf("   Release: %s\n", info.ReleaseURL)
				fmt.Println("\nPara atualizar, execute: codeway-mcp update apply")
			} else {
				fmt.Printf("✓ Você já está na versão mais recente (%s)\n", info.CurrentVersion)
			}
			return nil
		},
	})

	// update apply
	var forceUpdate bool
	applyCmd := &cobra.Command{
		Use:   "apply",
		Short: "Baixa e aplica a atualização mais recente",
		RunE: func(cmd *cobra.Command, args []string) error {
			// Try via daemon API first
			if data, err := apiCall(*admPort, http.MethodPost, "/api/system/update/apply", map[string]bool{"force": forceUpdate}); err == nil {
				printPrettyJSON(data)
				fmt.Println("\n⚠️  Reinicie o codeway-mcp para usar a nova versão.")
				return nil
			}

			// Fallback: update directly
			fmt.Println("Verificando atualizações...")
			info, err := updater.CheckForUpdate(cmd.Context())
			if err != nil {
				return err
			}

			if !info.UpdateAvailable && !forceUpdate {
				fmt.Printf("✓ Você já está na versão mais recente (%s)\n", info.CurrentVersion)
				return nil
			}

			if info.DownloadURL == "" {
				return fmt.Errorf("nenhum binário disponível para esta plataforma")
			}

			fmt.Printf("Baixando %s (%.2f MB)...\n", info.AssetName, float64(info.AssetSize)/1024/1024)

			downloadPath, err := updater.DownloadUpdate(cmd.Context(), info, func(downloaded, total int64) {
				if total > 0 {
					pct := float64(downloaded) / float64(total) * 100
					fmt.Printf("\r  Progresso: %.1f%%", pct)
				}
			})
			if err != nil {
				return fmt.Errorf("falha no download: %w", err)
			}
			fmt.Println()

			fmt.Println("Aplicando atualização...")
			if err := updater.ApplyUpdate(downloadPath); err != nil {
				return fmt.Errorf("falha ao aplicar atualização: %w", err)
			}

			fmt.Printf("\n✓ Atualizado para %s com sucesso!\n", info.LatestVersion)
			fmt.Println("  Reinicie o codeway-mcp para usar a nova versão.")
			return nil
		},
	}
	applyCmd.Flags().BoolVar(&forceUpdate, "force", false, "Força reinstalação mesmo se já estiver na versão mais recente")
	updateCmd.AddCommand(applyCmd)

	return updateCmd
}

func startLogPruneLoop(ctx context.Context, store *config.Store, logs *logstore.Store) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = logs.Prune(store.GetSettings().LogRetentionDays)
		}
	}
}

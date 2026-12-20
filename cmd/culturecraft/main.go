package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/cmd/launcher"
	"google.golang.org/adk/cmd/launcher/full"
	"google.golang.org/adk/memory"
	"google.golang.org/adk/model/gemini"
	"google.golang.org/adk/plugin"
	"google.golang.org/adk/runner"
	"google.golang.org/adk/session"
	"google.golang.org/genai"

	"github.com/ianmckee66/L200-ianmckee/internal/agents"
	"github.com/ianmckee66/L200-ianmckee/internal/auth"
	"github.com/ianmckee66/L200-ianmckee/internal/config"
	ccmemory "github.com/ianmckee66/L200-ianmckee/internal/memory"
	"github.com/ianmckee66/L200-ianmckee/internal/observability"
	"github.com/ianmckee66/L200-ianmckee/internal/plugins"
	"github.com/ianmckee66/L200-ianmckee/internal/privacy"
	"github.com/ianmckee66/L200-ianmckee/internal/store"
	"github.com/ianmckee66/L200-ianmckee/internal/tools"
)

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "culturecraft fatal error: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg := config.Load()

	// 1. Secret Management (Google Cloud Secret Manager in GCP mode, env in local mode).
	var secretProvider config.SecretProvider = config.EnvSecretProvider{}
	if cfg.StorageMode == "gcp" {
		sp, err := config.NewGCPSecretManagerProvider(ctx, cfg.ProjectID)
		if err != nil {
			return fmt.Errorf("init secret manager: %w", err)
		}
		defer sp.Close()
		secretProvider = sp
	}

	// 2. Active PII Redaction (Cloud DLP in GCP mode, deterministic regex in local mode).
	var redactor privacy.Redactor = privacy.NewRegexRedactor()
	if cfg.PrivacyMode == "gcp" {
		dlpRedactor, err := privacy.NewCloudDLPRedactor(ctx, cfg.ProjectID)
		if err != nil {
			return fmt.Errorf("init cloud dlp redactor: %w", err)
		}
		defer dlpRedactor.Close()
		redactor = dlpRedactor
	}

	logger := observability.NewLogger(os.Stdout, redactor)

	// 3. Verify IAP audience configuration when AUTH_MODE=iap.
	iapAudience := cfg.IAPJWTAudience
	if iapAudience == "" && cfg.IAPAudienceSecretRef != "" {
		val, err := secretProvider.GetSecret(ctx, cfg.IAPAudienceSecretRef, "IAP_JWT_AUDIENCE")
		if err != nil {
			return fmt.Errorf("load iap audience secret: %w", err)
		}
		iapAudience = val
	}
	_ = auth.NewIAPMiddleware(cfg.AuthMode, iapAudience)

	// 4. Shared GCS Budget Sheet ($500 default/office) + Persistent Store (Firestore or local).
	var budgetReader store.BudgetSheetReader
	if cfg.StorageMode == "gcp" && cfg.BudgetGCSBucket != "" {
		gcsReader, err := store.NewGCSBudgetSheetReader(
			ctx, cfg.BudgetGCSBucket, cfg.BudgetGCSObject,
			cfg.LocalBudgetCSV, cfg.DefaultOfficeBudget, cfg.PerPersonCapUSD,
		)
		if err != nil {
			return fmt.Errorf("init gcs budget reader: %w", err)
		}
		budgetReader = gcsReader
	} else {
		budgetReader = store.NewLocalBudgetSheetReader(
			cfg.LocalBudgetCSV, cfg.DefaultOfficeBudget, cfg.PerPersonCapUSD,
		)
	}

	var st store.Store
	if cfg.StorageMode == "gcp" {
		fs, err := store.NewFirestoreStore(ctx, cfg.ProjectID, budgetReader)
		if err != nil {
			return fmt.Errorf("init firestore store: %w", err)
		}
		defer fs.Close()
		st = fs
	} else {
		st = store.NewMemoryStore(budgetReader)
	}

	// 5. Gemini Models (Vertex AI Workload Identity/ADC by default; Secret Manager API key fallback).
	clientCfg := &genai.ClientConfig{}
	if cfg.UseVertexAI {
		clientCfg.Backend = genai.BackendVertexAI
		clientCfg.Project = cfg.ProjectID
		clientCfg.Location = cfg.Location
	} else {
		apiKey, err := secretProvider.GetSecret(ctx, cfg.GeminiAPIKeySecret, "GEMINI_API_KEY")
		if err != nil {
			return fmt.Errorf("load gemini api key from secret manager: %w", err)
		}
		clientCfg.APIKey = apiKey
	}

	flashModel, err := gemini.NewModel(ctx, cfg.FlashModel, clientCfg)
	if err != nil {
		return fmt.Errorf("create flash model (%s): %w", cfg.FlashModel, err)
	}
	proModel, err := gemini.NewModel(ctx, cfg.ProModel, clientCfg)
	if err != nil {
		return fmt.Errorf("create pro model (%s): %w", cfg.ProModel, err)
	}

	// 6. Tools, Memory Consolidation, Compaction, and Guardrail/Audit Plugins.
	ts, err := tools.NewToolset(st, cfg.HITLSpendThreshold)
	if err != nil {
		return fmt.Errorf("create toolset: %w", err)
	}

	rootAgent, err := agents.NewCultureCraftRootAgent(agents.ModelBundle{
		Flash: flashModel,
		Pro:   proModel,
	}, ts)
	if err != nil {
		return fmt.Errorf("create root agent: %w", err)
	}

	compactor := ccmemory.NewHistoryCompactor(12, 6)
	consolidator := ccmemory.NewAsyncConsolidator(st, redactor, logger, 64)
	defer consolidator.Shutdown()

	auditPlugin, err := plugins.NewAuditLoggerPlugin(logger)
	if err != nil {
		return fmt.Errorf("create audit plugin: %w", err)
	}
	policyPlugin, err := plugins.NewPolicyGuardrailPlugin(st, compactor, consolidator, logger)
	if err != nil {
		return fmt.Errorf("create policy plugin: %w", err)
	}

	// 7. OpenTelemetry Distributed Tracing (Cloud Trace when ENABLE_CLOUD_TRACE=true).
	telemetryOpts, err := observability.BuildTelemetryOptions(ctx, "culture-craft", "1.0.0", cfg.EnableCloudTrace)
	if err != nil {
		return fmt.Errorf("build telemetry options: %w", err)
	}

	logger.Info(ctx, "starting culturecraft adk launcher",
		slog.String("storage_mode", cfg.StorageMode),
		slog.String("privacy_mode", cfg.PrivacyMode),
		slog.String("auth_mode", cfg.AuthMode),
		slog.String("flash_model", cfg.FlashModel),
		slog.String("pro_model", cfg.ProModel),
		slog.Float64("hitl_threshold_usd", cfg.HITLSpendThreshold),
	)

	launchCfg := &launcher.Config{
		AgentLoader:    agent.NewSingleLoader(rootAgent),
		SessionService: session.InMemoryService(),
		MemoryService:  memory.InMemoryService(),
		PluginConfig: runner.PluginConfig{
			Plugins: []*plugin.Plugin{
				policyPlugin,
				auditPlugin,
			},
		},
		TelemetryOptions: telemetryOpts,
	}

	l := full.NewLauncher()
	if err := l.Execute(ctx, launchCfg, os.Args[1:]); err != nil {
		return fmt.Errorf("launcher failed: %w\n\n%s", err, l.CommandLineSyntax())
	}
	return nil
}

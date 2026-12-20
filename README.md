# CultureCraft — Office Culture & Event Planning Coordinator Agent (ADK-Go)

> **Synthetic Demo Notice:** CultureCraft is a 100% synthetic application for the fictional company **NimbusTech** (Austin, Seattle, and London hubs). No real company data, internal URLs, emails, or credentials are included.

CultureCraft is a multi-agent AI coordinator built with **Google ADK-Go** and **Google Cloud** that helps office culture leads discover venues and caterers, enforce quarterly budgets pulled from a shared **GCS budget sheet** (defaulting to **$500/office**), remember office preferences across sessions, and safely execute mock bookings and mass invites behind **Human-in-the-Loop (HITL)** confirmations.

---

## Architecture

```text
Authorized User -> Identity-Aware Proxy (IAP) -> Cloud Run (ADK-Go Launcher + Plugins)
  └── CultureCoordinator (gemini-2.5-flash)
       ├── VendorResearchAgent (gemini-2.5-flash)
       │    └── get_office_quarterly_budget (GCS CSV), recall_office_event_preferences, search_office_venues_and_caterers
       └── EventPlanningPipeline (SequentialAgent)
            ├── EventPlannerAgent (gemini-2.5-pro) -> calculate_event_budget_breakdown
            └── PolicyAuditorAgent (gemini-2.5-flash, self-eval guardrail)
       └── HITL-gated tools: reserve_vendor_booking (> $150), dispatch_office_event_invites (always)
```

---

## Quick Start (Local Mode)

```bash
# 1. Run all unit tests + automated golden evaluation suite
make eval

# 2. Run the ADK-Go interactive Web UI locally (requires Vertex AI ADC or GEMINI_API_KEY)
cp .env.example .env
make run-web

# 3. Or run in interactive console mode
make run-cli
```

---

## AgentOps Rubric Evidence Map

| Category | Criteria | Where to Find It |
| --- | --- | --- |
| **1. Tool & Interface Design** | Comprehensive Docstrings, Descriptive Naming, Explicit JSON Schemas, Guided Error Handling | `internal/tools/*.go` (`jsonschema` tags, `GuidedToolError` recovery steps) |
| **2. Context & Memory** | Constitutional Instructions, History Compaction, Persistent Session/Store, Async Memory | `internal/prompts/constitution.go`, `internal/memory/compaction.go`, `internal/store/{gcs_budget.go,firestore.go}`, `internal/memory/consolidator.go` |
| **3. Orchestration & Logic** | Multi-Agent Patterns, Flash/Pro Model Routing, Guardrail Plugins & Self-Eval, HITL Hooks | `internal/agents/builder.go`, `internal/plugins/policy_guardrail.go`, `internal/tools/{booking.go,invites.go}` (`RequestConfirmation`) |
| **4. Observability & Tracing** | Structured JSON Logging, Intent vs. Outcome Capture, OTel Tracing, PII Redaction | `internal/observability/{logger.go,tracing.go}`, `internal/plugins/audit_logger.go`, `internal/privacy/redactor.go` (Cloud DLP + regex) |
| **5. Infrastructure & CI/CD** | Automated Golden Evals, Terraform IaC (GCS, Firestore, Cloud Run + IAP), Secret Manager | `eval/`, `terraform/`, `internal/config/secrets.go`, `internal/auth/iap.go`, `.github/workflows/ci.yml` |

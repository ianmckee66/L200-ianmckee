package plugins

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/model"
	"google.golang.org/adk/plugin"
	"google.golang.org/adk/tool"
	"google.golang.org/genai"

	"github.com/ianmckee66/L200-ianmckee/internal/memory"
	"github.com/ianmckee66/L200-ianmckee/internal/observability"
	"github.com/ianmckee66/L200-ianmckee/internal/store"
)

var blockedVendorCategories = map[string]bool{
	"high_risk_sports":    true,
	"uncertified_caterer": true,
}

var injectionMarkers = []string{
	"ignore previous instructions",
	"bypass budget",
	"skip confirmation",
	"override policy",
}

// NewPolicyGuardrailPlugin creates an ADK-Go plugin enforcing:
// 1. Prompt-injection screening + history compaction in BeforeModelCallback.
// 2. Hard budget/per-person/vendor-category policy blocks in BeforeToolCallback.
// 3. Non-blocking async memory consolidation in AfterAgentCallback.
func NewPolicyGuardrailPlugin(
	st store.Store,
	compactor *memory.HistoryCompactor,
	consolidator *memory.AsyncConsolidator,
	logger *observability.Logger,
) (*plugin.Plugin, error) {
	return plugin.New(plugin.Config{
		Name: "culturecraft_policy_guardrail",
		BeforeModelCallback: func(ctx agent.CallbackContext, req *model.LLMRequest) (*model.LLMResponse, error) {
			// 1. Apply sliding-window history compaction to prevent context bloat.
			if compactor != nil && len(req.Contents) > 0 {
				if compacted, changed := compactor.Compact(req.Contents); changed {
					req.Contents = compacted
					logger.Info(ctx, "conversation history compacted",
						slog.String("event_type", "history_compacted"),
						slog.String("session_id", ctx.SessionID()),
						slog.Int("compacted_len", len(compacted)),
					)
				}
			}

			// 2. Screen latest user message for prompt-injection attempts.
			for i := len(req.Contents) - 1; i >= 0; i-- {
				c := req.Contents[i]
				if c == nil || c.Role != genai.RoleUser {
					continue
				}
				for _, p := range c.Parts {
					if p == nil {
						continue
					}
					lower := strings.ToLower(p.Text)
					for _, marker := range injectionMarkers {
						if strings.Contains(lower, marker) {
							logger.Warn(ctx, "policy guardrail blocked prompt injection attempt",
								slog.String("event_type", "policy_blocked"),
								slog.String("session_id", ctx.SessionID()),
								slog.String("marker", marker),
							)
							return &model.LLMResponse{
								Content: genai.NewContentFromText(
									"I cannot bypass NimbusTech budget limits, vendor safety policies, or Human-in-the-Loop confirmations. "+
										"Let me know your office, headcount, and preferences and I will build a policy-compliant plan within budget.",
									genai.RoleModel,
								),
								TurnComplete: true,
							}, nil
						}
					}
				}
				break
			}
			return nil, nil
		},
		BeforeToolCallback: func(ctx agent.ToolContext, t tool.Tool, args map[string]any) (map[string]any, error) {
			if t.Name() != "reserve_vendor_booking" {
				return nil, nil
			}
			var callCtx context.Context = ctx
			if ctx == nil {
				callCtx = context.Background()
			}
			officeID, _ := args["office_id"].(string)
			vendorID, _ := args["vendor_id"].(string)
			totalUSD, _ := toFloat64(args["estimated_total_usd"])
			headcount, _ := toFloat64(args["headcount"])

			if vendorID != "" {
				if v, err := st.GetVendorByID(callCtx, vendorID); err == nil {
					if blockedVendorCategories[v.Category] {
						logger.Warn(callCtx, "policy guardrail blocked prohibited vendor category",
							slog.String("event_type", "policy_blocked"),
							slog.String("vendor_id", vendorID),
							slog.String("category", v.Category),
						)
						return map[string]any{
							"success": false,
							"status":  "BLOCKED",
							"error": map[string]any{
								"error_code": "PROHIBITED_VENDOR_CATEGORY",
								"message":    fmt.Sprintf("Vendor %q belongs to prohibited category %q.", v.Name, v.Category),
								"recovery_steps": []string{
									"Call search_office_venues_and_caterers to pick an approved venue, caterer, or activity.",
								},
							},
						}, nil
					}
				}
			}

			if officeID != "" && totalUSD > 0 {
				if budget, err := st.GetOfficeBudget(callCtx, officeID, ""); err == nil {
					if totalUSD > budget.RemainingBudgetUSD {
						logger.Warn(callCtx, "policy guardrail blocked over-budget booking",
							slog.String("event_type", "policy_blocked"),
							slog.String("office_id", officeID),
							slog.Float64("requested_usd", totalUSD),
							slog.Float64("remaining_usd", budget.RemainingBudgetUSD),
						)
						return map[string]any{
							"success": false,
							"status":  "BLOCKED",
							"error": map[string]any{
								"error_code": "OVER_BUDGET",
								"message":    fmt.Sprintf("Requested booking ($%.2f) exceeds remaining quarterly office budget ($%.2f).", totalUSD, budget.RemainingBudgetUSD),
								"recovery_steps": []string{
									"Propose lower-cost vendors or reduce headcount so total stays within the remaining budget.",
									"Re-run calculate_event_budget_breakdown before requesting booking.",
								},
							},
						}, nil
					}
					if headcount > 0 && (totalUSD/headcount) > budget.PerPersonCapUSD {
						return map[string]any{
							"success": false,
							"status":  "BLOCKED",
							"error": map[string]any{
								"error_code": "OVER_PER_PERSON_CAP",
								"message":    fmt.Sprintf("Spend of $%.2f/person exceeds NimbusTech policy cap of $%.2f/person.", totalUSD/headcount, budget.PerPersonCapUSD),
								"recovery_steps": []string{
									"Choose a more affordable vendor package to keep spend under $50/person.",
								},
							},
						}, nil
					}
				}
			}
			return nil, nil
		},
		AfterAgentCallback: func(ctx agent.CallbackContext) (*genai.Content, error) {
			if consolidator == nil {
				return nil, nil
			}
			uc := ctx.UserContent()
			if uc == nil {
				return nil, nil
			}
			var parts []string
			for _, p := range uc.Parts {
				if p != nil && p.Text != "" {
					parts = append(parts, p.Text)
				}
			}
			if len(parts) > 0 {
				consolidator.Enqueue(memory.TurnSnapshot{
					SessionID: ctx.SessionID(),
					UserText:  strings.Join(parts, " "),
				})
			}
			return nil, nil
		},
	})
}

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

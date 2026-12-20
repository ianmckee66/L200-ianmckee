package plugins

import (
	"log/slog"
	"sync"
	"time"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/plugin"
	"google.golang.org/adk/tool"

	"github.com/ianmckee66/L200-ianmckee/internal/observability"
)

// NewAuditLoggerPlugin creates an ADK-Go plugin that explicitly captures both
// the agent's intended action (BeforeToolCallback -> event_type="tool_intent")
// and the actual execution outcome (AfterToolCallback -> event_type="tool_outcome")
// as PII-redacted structured JSON logs with latency and trace correlation.
func NewAuditLoggerPlugin(logger *observability.Logger) (*plugin.Plugin, error) {
	var mu sync.Mutex
	startTimes := make(map[string]time.Time)

	return plugin.New(plugin.Config{
		Name: "culturecraft_intent_outcome_audit",
		BeforeToolCallback: func(ctx agent.ToolContext, t tool.Tool, args map[string]any) (map[string]any, error) {
			callKey := ctx.InvocationID() + ":" + ctx.FunctionCallID()
			mu.Lock()
			startTimes[callKey] = time.Now()
			mu.Unlock()

			logger.Info(ctx, "agent tool intent captured",
				slog.String("event_type", "tool_intent"),
				slog.String("agent_name", ctx.AgentName()),
				slog.String("session_id", ctx.SessionID()),
				slog.String("invocation_id", ctx.InvocationID()),
				slog.String("tool_name", t.Name()),
				slog.Any("intended_args", args),
			)
			return nil, nil
		},
		AfterToolCallback: func(ctx agent.ToolContext, t tool.Tool, args, result map[string]any, err error) (map[string]any, error) {
			callKey := ctx.InvocationID() + ":" + ctx.FunctionCallID()
			var latencyMs int64
			mu.Lock()
			if started, ok := startTimes[callKey]; ok {
				latencyMs = time.Since(started).Milliseconds()
				delete(startTimes, callKey)
			}
			mu.Unlock()

			status := "success"
			if err != nil {
				status = "error"
			} else if s, ok := result["status"].(string); ok && s != "" {
				status = s
			} else if okFlag, exists := result["success"].(bool); exists && !okFlag {
				status = "guided_error"
			}

			logger.Info(ctx, "agent tool outcome captured",
				slog.String("event_type", "tool_outcome"),
				slog.String("agent_name", ctx.AgentName()),
				slog.String("session_id", ctx.SessionID()),
				slog.String("invocation_id", ctx.InvocationID()),
				slog.String("tool_name", t.Name()),
				slog.String("outcome_status", status),
				slog.Int64("latency_ms", latencyMs),
				slog.Any("outcome_payload", result),
			)
			return nil, nil
		},
	})
}

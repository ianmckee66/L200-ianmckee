package tools

import (
	"strings"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/tool"
	"google.golang.org/adk/tool/functiontool"

	"github.com/ianmckee66/L200-ianmckee/internal/store"
)

// RecallPreferencesArgs defines the strict JSON input schema for recall_office_event_preferences.
type RecallPreferencesArgs struct {
	OfficeID string `json:"office_id" jsonschema:"Required. Lowercase NimbusTech office identifier: austin, seattle, or london."`
	Topic    string `json:"topic,omitempty" jsonschema:"Optional topic filter such as 'dietary', 'venue', or 'catering'."`
}

// RecallPreferencesResult defines the strict JSON output schema for recall_office_event_preferences.
type RecallPreferencesResult struct {
	Success  bool                     `json:"success"`
	OfficeID string                   `json:"office_id,omitempty"`
	Memories []store.OfficeMemoryNote `json:"memories,omitempty"`
	Error    *GuidedToolError         `json:"error,omitempty"`
}

// NewRecallPreferencesTool constructs the recall_office_event_preferences ADK function tool.
func NewRecallPreferencesTool(st store.Store) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name: "recall_office_event_preferences",
		Description: "Retrieves PII-redacted long-term office preferences, recurring dietary/accessibility needs, " +
			"and past vendor feedback from persistent Firestore/vector memory for the given office.",
	}, func(ctx agent.ToolContext, args RecallPreferencesArgs) (RecallPreferencesResult, error) {
		office := strings.ToLower(strings.TrimSpace(args.OfficeID))
		if office == "" {
			return RecallPreferencesResult{
				Success: false,
				Error: &GuidedToolError{
					ErrorCode:     "MISSING_OFFICE_ID",
					Message:       "office_id is required to recall office preferences.",
					RecoverySteps: []string{"Provide a valid office_id from valid_options and retry."},
					ValidOptions:  st.ListOfficeIDs(ctx),
				},
			}, nil
		}

		notes, err := st.RecallOfficeMemories(ctx, office, args.Topic, 5)
		if err != nil {
			return RecallPreferencesResult{
				Success: false,
				Error: &GuidedToolError{
					ErrorCode:     "MEMORY_LOOKUP_FAILED",
					Message:       err.Error(),
					RecoverySteps: []string{"Proceed with explicit user constraints and retry memory lookup later."},
				},
			}, nil
		}

		return RecallPreferencesResult{
			Success:  true,
			OfficeID: office,
			Memories: notes,
		}, nil
	})
}

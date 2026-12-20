package tools

import (
	"fmt"
	"strings"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/tool"
	"google.golang.org/adk/tool/functiontool"

	"github.com/ianmckee66/L200-ianmckee/internal/store"
)

// DispatchInvitesArgs defines the strict JSON input schema for dispatch_office_event_invites.
type DispatchInvitesArgs struct {
	OfficeID       string `json:"office_id" jsonschema:"Required. Lowercase NimbusTech office identifier (austin, seattle, london)."`
	EventTitle     string `json:"event_title" jsonschema:"Required. Title of the office culture event."`
	EventDate      string `json:"event_date" jsonschema:"Required. Event date in YYYY-MM-DD format."`
	VenueName      string `json:"venue_name" jsonschema:"Required. Confirmed venue name."`
	RecipientGroup string `json:"recipient_group" jsonschema:"Required. Synthetic mailing alias (e.g., austin-hub-all). Never pass individual emails."`
	RecipientCount int    `json:"recipient_count" jsonschema:"Required. Number of synthetic attendees to invite."`
}

// DispatchInvitesResult defines the strict JSON output schema for dispatch_office_event_invites.
type DispatchInvitesResult struct {
	Success               bool             `json:"success"`
	Status                string           `json:"status" jsonschema:"DISPATCHED, PENDING_CONFIRMATION, USER_DECLINED, or BLOCKED."`
	DispatchID            string           `json:"dispatch_id,omitempty"`
	RecipientCount        int              `json:"recipient_count,omitempty"`
	ConfirmationPromptMsg string           `json:"confirmation_prompt_msg,omitempty"`
	Error                 *GuidedToolError `json:"error,omitempty"`
}

// NewDispatchInvitesTool constructs the always-HITL-gated dispatch_office_event_invites tool.
func NewDispatchInvitesTool(st store.Store) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name: "dispatch_office_event_invites",
		Description: "Dispatches mock event invitations to a synthetic NimbusTech office recipient group. " +
			"Always requires explicit Human-in-the-Loop confirmation before sending mass invites.",
		RequireConfirmation: true,
	}, func(ctx agent.ToolContext, args DispatchInvitesArgs) (DispatchInvitesResult, error) {
		if strings.Contains(args.RecipientGroup, "@") {
			return DispatchInvitesResult{
				Success: false,
				Status:  "BLOCKED",
				Error: &GuidedToolError{
					ErrorCode: "PII_IN_RECIPIENT_GROUP",
					Message:   "Pass a synthetic group alias (e.g., 'austin-hub-all') rather than an individual email address.",
					RecoverySteps: []string{
						"Replace recipient_group with the office alias such as '<office_id>-hub-all'.",
						"Retry dispatch_office_event_invites.",
					},
				},
			}, nil
		}

		conf := ctx.ToolConfirmation()
		if conf == nil {
			hint := fmt.Sprintf(
				"Approve sending mock event invites for %q on %s at %s to group %q (%d recipients)?",
				args.EventTitle, args.EventDate, args.VenueName, args.RecipientGroup, args.RecipientCount,
			)
			_ = ctx.RequestConfirmation(hint, map[string]any{
				"office_id":       args.OfficeID,
				"event_title":     args.EventTitle,
				"event_date":      args.EventDate,
				"venue_name":      args.VenueName,
				"recipient_group": args.RecipientGroup,
				"recipient_count": args.RecipientCount,
			})
			return DispatchInvitesResult{
				Success:               false,
				Status:                "PENDING_CONFIRMATION",
				ConfirmationPromptMsg: hint,
			}, nil
		}
		if !conf.Confirmed {
			return DispatchInvitesResult{
				Success: false,
				Status:  "USER_DECLINED",
				Error: &GuidedToolError{
					ErrorCode:     "INVITES_DECLINED_BY_HUMAN",
					Message:       "The culture lead declined sending mass invitations.",
					RecoverySteps: []string{"Ask whether the user wants to edit the event details before inviting."},
				},
			}, nil
		}

		rec, err := st.RecordInviteDispatch(ctx, store.InviteDispatchRecord{
			OfficeID:       strings.ToLower(strings.TrimSpace(args.OfficeID)),
			EventTitle:     args.EventTitle,
			EventDate:      args.EventDate,
			VenueName:      args.VenueName,
			RecipientGroup: args.RecipientGroup,
			RecipientCount: args.RecipientCount,
		})
		if err != nil {
			return DispatchInvitesResult{
				Success: false,
				Status:  "BLOCKED",
				Error: &GuidedToolError{
					ErrorCode:     "INVITE_DISPATCH_FAILED",
					Message:       err.Error(),
					RecoverySteps: []string{"Retry dispatch_office_event_invites or inform the user."},
				},
			}, nil
		}

		return DispatchInvitesResult{
			Success:        true,
			Status:         "DISPATCHED",
			DispatchID:     rec.DispatchID,
			RecipientCount: rec.RecipientCount,
		}, nil
	})
}

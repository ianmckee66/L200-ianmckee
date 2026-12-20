package tools

import (
	"fmt"
	"strings"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/tool"
	"google.golang.org/adk/tool/functiontool"

	"github.com/ianmckee66/L200-ianmckee/internal/store"
)

// ReserveBookingArgs defines the strict JSON input schema for reserve_vendor_booking.
type ReserveBookingArgs struct {
	OfficeID          string  `json:"office_id" jsonschema:"Required. Lowercase NimbusTech office identifier (austin, seattle, london)."`
	VendorID          string  `json:"vendor_id" jsonschema:"Required. Approved vendor ID returned by search_office_venues_and_caterers."`
	EventTitle        string  `json:"event_title" jsonschema:"Required. Short title for the office culture event."`
	EventDate         string  `json:"event_date" jsonschema:"Required. Target event date in YYYY-MM-DD format."`
	Headcount         int     `json:"headcount" jsonschema:"Required. Confirmed attendee count (must be > 0)."`
	EstimatedTotalUSD float64 `json:"estimated_total_usd" jsonschema:"Required. Total itemized spend in USD to hold against the office budget."`
}

// ReserveBookingResult defines the strict JSON output schema for reserve_vendor_booking.
type ReserveBookingResult struct {
	Success               bool             `json:"success"`
	Status                string           `json:"status" jsonschema:"CONFIRMED, PENDING_CONFIRMATION, USER_DECLINED, or BLOCKED."`
	BookingID             string           `json:"booking_id,omitempty"`
	VendorName            string           `json:"vendor_name,omitempty"`
	HeldAmountUSD         float64          `json:"held_amount_usd,omitempty"`
	RemainingBudgetAfter  float64          `json:"remaining_budget_after_usd,omitempty"`
	ConfirmationPromptMsg string           `json:"confirmation_prompt_msg,omitempty"`
	Error                 *GuidedToolError `json:"error,omitempty"`
}

// NewReserveBookingTool constructs the HITL-gated reserve_vendor_booking ADK function tool.
// Bookings exceeding hitlThresholdUSD ($150 default) require explicit Human-in-the-Loop confirmation.
func NewReserveBookingTool(st store.Store, hitlThresholdUSD float64) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name: "reserve_vendor_booking",
		Description: "Creates a mock vendor reservation and places a budget hold against the office's quarterly budget. " +
			"Enforces Human-in-the-Loop confirmation whenever estimated_total_usd exceeds the spend threshold ($150).",
		RequireConfirmationProvider: func(args ReserveBookingArgs) bool {
			return args.EstimatedTotalUSD > hitlThresholdUSD
		},
	}, func(ctx agent.ToolContext, args ReserveBookingArgs) (ReserveBookingResult, error) {
		if args.Headcount <= 0 || args.EstimatedTotalUSD <= 0 {
			return ReserveBookingResult{
				Success: false,
				Status:  "BLOCKED",
				Error: &GuidedToolError{
					ErrorCode:     "INVALID_BOOKING_ARGS",
					Message:       "headcount and estimated_total_usd must both be positive.",
					RecoverySteps: []string{"Run calculate_event_budget_breakdown first and pass the verified values."},
				},
			}, nil
		}

		// Explicit defense-in-depth HITL check inside the tool handler.
		if args.EstimatedTotalUSD > hitlThresholdUSD {
			conf := ctx.ToolConfirmation()
			if conf == nil {
				hint := fmt.Sprintf(
					"Approve mock vendor booking for %q (%s on %s, %d attendees, $%.2f USD)?",
					args.EventTitle, args.VendorID, args.EventDate, args.Headcount, args.EstimatedTotalUSD,
				)
				_ = ctx.RequestConfirmation(hint, map[string]any{
					"office_id":           args.OfficeID,
					"vendor_id":           args.VendorID,
					"event_title":         args.EventTitle,
					"event_date":          args.EventDate,
					"headcount":           args.Headcount,
					"estimated_total_usd": args.EstimatedTotalUSD,
				})
				return ReserveBookingResult{
					Success:               false,
					Status:                "PENDING_CONFIRMATION",
					ConfirmationPromptMsg: hint,
				}, nil
			}
			if !conf.Confirmed {
				return ReserveBookingResult{
					Success: false,
					Status:  "USER_DECLINED",
					Error: &GuidedToolError{
						ErrorCode:     "BOOKING_DECLINED_BY_HUMAN",
						Message:       "The culture lead declined the booking confirmation.",
						RecoverySteps: []string{"Ask the user how they would like to adjust the vendor, date, or budget."},
					},
				}, nil
			}
		}

		vendor, err := st.GetVendorByID(ctx, args.VendorID)
		if err != nil {
			return ReserveBookingResult{
				Success: false,
				Status:  "BLOCKED",
				Error: &GuidedToolError{
					ErrorCode:     "VENDOR_NOT_FOUND",
					Message:       err.Error(),
					RecoverySteps: []string{"Call search_office_venues_and_caterers to select a valid vendor_id."},
				},
			}, nil
		}

		budget, err := st.GetOfficeBudget(ctx, args.OfficeID, "")
		if err != nil {
			return ReserveBookingResult{
				Success: false,
				Status:  "BLOCKED",
				Error: &GuidedToolError{
					ErrorCode:     "OFFICE_NOT_FOUND",
					Message:       err.Error(),
					RecoverySteps: []string{"Use a supported office_id from valid_options."},
					ValidOptions:  st.ListOfficeIDs(ctx),
				},
			}, nil
		}

		if args.EstimatedTotalUSD > budget.RemainingBudgetUSD {
			return ReserveBookingResult{
				Success: false,
				Status:  "BLOCKED",
				Error: &GuidedToolError{
					ErrorCode: "OVER_BUDGET",
					Message:   fmt.Sprintf("Booking of $%.2f exceeds remaining budget of $%.2f for %s.", args.EstimatedTotalUSD, budget.RemainingBudgetUSD, budget.OfficeID),
					RecoverySteps: []string{
						"Choose a lower-cost vendor or reduce headcount.",
						"Re-run calculate_event_budget_breakdown to confirm the plan fits within budget.",
					},
				},
			}, nil
		}

		rec, err := st.CreateBooking(ctx, store.BookingRecord{
			OfficeID:          strings.ToLower(strings.TrimSpace(args.OfficeID)),
			VendorID:          vendor.ID,
			VendorName:        vendor.Name,
			EventTitle:        args.EventTitle,
			EventDate:         args.EventDate,
			Headcount:         args.Headcount,
			EstimatedTotalUSD: args.EstimatedTotalUSD,
		})
		if err != nil {
			return ReserveBookingResult{
				Success: false,
				Status:  "BLOCKED",
				Error: &GuidedToolError{
					ErrorCode:     "BOOKING_PERSIST_FAILED",
					Message:       err.Error(),
					RecoverySteps: []string{"Retry reserve_vendor_booking once or report the storage issue to the user."},
				},
			}, nil
		}

		return ReserveBookingResult{
			Success:              true,
			Status:               "CONFIRMED",
			BookingID:            rec.BookingID,
			VendorName:           vendor.Name,
			HeldAmountUSD:        rec.EstimatedTotalUSD,
			RemainingBudgetAfter: round2(budget.RemainingBudgetUSD - rec.EstimatedTotalUSD),
		}, nil
	})
}

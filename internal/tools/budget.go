package tools

import (
	"fmt"
	"math"
	"strings"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/tool"
	"google.golang.org/adk/tool/functiontool"

	"github.com/ianmckee66/L200-ianmckee/internal/store"
)

// GetOfficeBudgetArgs defines the strict JSON input schema for get_office_quarterly_budget.
type GetOfficeBudgetArgs struct {
	OfficeID string `json:"office_id" jsonschema:"Required. Lowercase NimbusTech office identifier: austin, seattle, or london."`
	Quarter  string `json:"quarter,omitempty" jsonschema:"Optional fiscal quarter in YYYY-Q# format (defaults to 2026-Q3)."`
}

// GetOfficeBudgetResult defines the strict JSON output schema for get_office_quarterly_budget.
type GetOfficeBudgetResult struct {
	Success            bool             `json:"success" jsonschema:"True when the office budget was loaded successfully."`
	OfficeID           string           `json:"office_id,omitempty" jsonschema:"Normalized office identifier."`
	OfficeName         string           `json:"office_name,omitempty" jsonschema:"Display name of the office."`
	Quarter            string           `json:"quarter,omitempty" jsonschema:"Fiscal quarter for the budget."`
	TotalBudgetUSD     float64          `json:"total_budget_usd,omitempty" jsonschema:"Total quarterly budget loaded from the shared GCS budget sheet."`
	CommittedHoldsUSD  float64          `json:"committed_holds_usd,omitempty" jsonschema:"Sum of confirmed bookings already held this quarter."`
	RemainingBudgetUSD float64          `json:"remaining_budget_usd,omitempty" jsonschema:"Remaining spendable budget in USD."`
	PerPersonCapUSD    float64          `json:"per_person_cap_usd,omitempty" jsonschema:"Maximum allowed spend per attendee in USD."`
	BudgetSource       string           `json:"budget_source,omitempty" jsonschema:"Origin of the budget sheet (GCS URI or local fallback)."`
	Error              *GuidedToolError `json:"error,omitempty" jsonschema:"Structured recovery guidance if success is false."`
}

// NewGetOfficeBudgetTool constructs the get_office_quarterly_budget ADK function tool.
func NewGetOfficeBudgetTool(st store.Store) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name: "get_office_quarterly_budget",
		Description: "Retrieves the quarterly culture event budget, active booking holds, remaining spendable balance, " +
			"and per-person policy cap for a NimbusTech office from the shared GCS budget sheet (default $500/office). " +
			"Call this before recommending or pricing any office event.",
	}, func(ctx agent.ToolContext, args GetOfficeBudgetArgs) (GetOfficeBudgetResult, error) {
		if strings.TrimSpace(args.OfficeID) == "" {
			return GetOfficeBudgetResult{
				Success: false,
				Error: &GuidedToolError{
					ErrorCode: "MISSING_OFFICE_ID",
					Message:   "office_id is required to look up an office budget.",
					RecoverySteps: []string{
						"Ask the user which NimbusTech office they are planning an event for.",
						"Retry get_office_quarterly_budget with one of the valid_options.",
					},
					ValidOptions: st.ListOfficeIDs(ctx),
				},
			}, nil
		}

		b, err := st.GetOfficeBudget(ctx, args.OfficeID, args.Quarter)
		if err != nil {
			return GetOfficeBudgetResult{
				Success: false,
				Error: &GuidedToolError{
					ErrorCode: "OFFICE_NOT_FOUND",
					Message:   fmt.Sprintf("Could not find budget for office %q: %v", args.OfficeID, err),
					RecoverySteps: []string{
						"Verify the office identifier against valid_options.",
						"Ask the user to pick a supported office and retry.",
					},
					ValidOptions: st.ListOfficeIDs(ctx),
				},
			}, nil
		}

		return GetOfficeBudgetResult{
			Success:            true,
			OfficeID:           b.OfficeID,
			OfficeName:         b.OfficeName,
			Quarter:            b.Quarter,
			TotalBudgetUSD:     b.TotalBudgetUSD,
			CommittedHoldsUSD:  b.CommittedHoldsUSD,
			RemainingBudgetUSD: b.RemainingBudgetUSD,
			PerPersonCapUSD:    b.PerPersonCapUSD,
			BudgetSource:       b.Source,
		}, nil
	})
}

// CalculateBudgetArgs defines the strict JSON input schema for calculate_event_budget_breakdown.
type CalculateBudgetArgs struct {
	OfficeID           string  `json:"office_id" jsonschema:"Required. Lowercase NimbusTech office identifier (austin, seattle, london)."`
	VenueID            string  `json:"venue_id,omitempty" jsonschema:"Optional vendor ID for the selected venue or activity."`
	CatererID          string  `json:"caterer_id,omitempty" jsonschema:"Optional vendor ID for the selected caterer."`
	Headcount          int     `json:"headcount" jsonschema:"Required. Expected number of attendees (must be > 0)."`
	IncludeGratuityPct float64 `json:"include_gratuity_pct,omitempty" jsonschema:"Optional gratuity/tax buffer percentage (default 10%)."`
}

// CalculateBudgetResult defines the strict JSON output schema for calculate_event_budget_breakdown.
type CalculateBudgetResult struct {
	Success                 bool             `json:"success" jsonschema:"True when budget math succeeded."`
	VenueCostUSD            float64          `json:"venue_cost_usd,omitempty" jsonschema:"Subtotal for venue/activity."`
	CatererCostUSD          float64          `json:"caterer_cost_usd,omitempty" jsonschema:"Subtotal for catering."`
	GratuityAndTaxBufferUSD float64          `json:"gratuity_and_tax_buffer_usd,omitempty" jsonschema:"Estimated tax and gratuity buffer."`
	TotalEstimatedUSD       float64          `json:"total_estimated_usd,omitempty" jsonschema:"Total estimated event cost in USD."`
	PerPersonUSD            float64          `json:"per_person_usd,omitempty" jsonschema:"Estimated cost per attendee in USD."`
	RemainingOfficeBudget   float64          `json:"remaining_office_budget_usd,omitempty" jsonschema:"Office remaining budget before this event."`
	WithinBudget            bool             `json:"within_budget" jsonschema:"True if TotalEstimatedUSD <= RemainingOfficeBudget and PerPersonUSD <= PerPersonCap."`
	RequiresHITLApproval    bool             `json:"requires_hitl_approval" jsonschema:"True if TotalEstimatedUSD exceeds the HITL confirmation threshold."`
	PolicyNotes             []string         `json:"policy_notes,omitempty" jsonschema:"Warnings or policy compliance notes."`
	Error                   *GuidedToolError `json:"error,omitempty" jsonschema:"Structured recovery guidance if success is false."`
}

// NewCalculateBudgetTool constructs the calculate_event_budget_breakdown ADK function tool.
func NewCalculateBudgetTool(st store.Store, hitlThresholdUSD float64) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name: "calculate_event_budget_breakdown",
		Description: "Calculates an exact itemized event cost breakdown (venue + caterer + gratuity/tax buffer), " +
			"checks capacity, verifies compliance against the office's GCS budget and per-person cap, " +
			"and flags whether Human-in-the-Loop confirmation will be required before booking.",
	}, func(ctx agent.ToolContext, args CalculateBudgetArgs) (CalculateBudgetResult, error) {
		if args.Headcount <= 0 {
			return CalculateBudgetResult{
				Success: false,
				Error: &GuidedToolError{
					ErrorCode: "INVALID_HEADCOUNT",
					Message:   "headcount must be a positive integer.",
					RecoverySteps: []string{
						"Ask the user how many attendees are expected.",
						"Retry calculate_event_budget_breakdown with headcount >= 1.",
					},
				},
			}, nil
		}
		if args.VenueID == "" && args.CatererID == "" {
			return CalculateBudgetResult{
				Success: false,
				Error: &GuidedToolError{
					ErrorCode: "NO_VENDORS_SPECIFIED",
					Message:   "At least one of venue_id or caterer_id must be provided.",
					RecoverySteps: []string{
						"Call search_office_venues_and_caterers first to obtain valid vendor IDs.",
						"Retry calculate_event_budget_breakdown with selected vendor ID(s).",
					},
				},
			}, nil
		}

		budget, err := st.GetOfficeBudget(ctx, args.OfficeID, "")
		if err != nil {
			return CalculateBudgetResult{
				Success: false,
				Error: &GuidedToolError{
					ErrorCode:     "OFFICE_NOT_FOUND",
					Message:       err.Error(),
					RecoverySteps: []string{"Select a valid office_id from valid_options and retry."},
					ValidOptions:  st.ListOfficeIDs(ctx),
				},
			}, nil
		}

		var venueCost, catererCost float64
		var notes []string

		if args.VenueID != "" {
			v, err := st.GetVendorByID(ctx, args.VenueID)
			if err != nil {
				return CalculateBudgetResult{
					Success: false,
					Error: &GuidedToolError{
						ErrorCode:     "VENDOR_NOT_FOUND",
						Message:       fmt.Sprintf("venue_id %q does not exist.", args.VenueID),
						RecoverySteps: []string{"Call search_office_venues_and_caterers to find valid venue IDs."},
					},
				}, nil
			}
			if args.Headcount > v.MaxCapacity {
				return CalculateBudgetResult{
					Success: false,
					Error: &GuidedToolError{
						ErrorCode: "CAPACITY_EXCEEDED",
						Message:   fmt.Sprintf("Venue %q supports max %d attendees, but headcount is %d.", v.Name, v.MaxCapacity, args.Headcount),
						RecoverySteps: []string{
							"Search for a venue with higher min_capacity.",
							"Or suggest splitting the event or reducing headcount.",
						},
					},
				}, nil
			}
			venueCost = v.FlatFeeUSD + v.PerPersonUSD*float64(args.Headcount)
		}

		if args.CatererID != "" {
			c, err := st.GetVendorByID(ctx, args.CatererID)
			if err != nil {
				return CalculateBudgetResult{
					Success: false,
					Error: &GuidedToolError{
						ErrorCode:     "VENDOR_NOT_FOUND",
						Message:       fmt.Sprintf("caterer_id %q does not exist.", args.CatererID),
						RecoverySteps: []string{"Call search_office_venues_and_caterers with category='caterer' to find valid caterer IDs."},
					},
				}, nil
			}
			if args.Headcount > c.MaxCapacity {
				return CalculateBudgetResult{
					Success: false,
					Error: &GuidedToolError{
						ErrorCode:     "CAPACITY_EXCEEDED",
						Message:       fmt.Sprintf("Caterer %q supports max %d attendees, but headcount is %d.", c.Name, c.MaxCapacity, args.Headcount),
						RecoverySteps: []string{"Choose a caterer with larger capacity or adjust headcount."},
					},
				}, nil
			}
			catererCost = c.FlatFeeUSD + c.PerPersonUSD*float64(args.Headcount)
		}

		gratuityPct := args.IncludeGratuityPct
		if gratuityPct <= 0 {
			gratuityPct = 10.0
		}
		subtotal := venueCost + catererCost
		buffer := round2(subtotal * (gratuityPct / 100.0))
		total := round2(subtotal + buffer)
		perPerson := round2(total / float64(args.Headcount))

		withinBudget := true
		if total > budget.RemainingBudgetUSD {
			withinBudget = false
			notes = append(notes, fmt.Sprintf("OVER_BUDGET: Total $%.2f exceeds remaining office budget of $%.2f.", total, budget.RemainingBudgetUSD))
		}
		if perPerson > budget.PerPersonCapUSD {
			withinBudget = false
			notes = append(notes, fmt.Sprintf("OVER_PER_PERSON_CAP: $%.2f/person exceeds $%.2f/person policy cap.", perPerson, budget.PerPersonCapUSD))
		}
		requiresHITL := total > hitlThresholdUSD
		if requiresHITL {
			notes = append(notes, fmt.Sprintf("HITL_REQUIRED: Spend $%.2f exceeds $%.2f confirmation threshold.", total, hitlThresholdUSD))
		}

		return CalculateBudgetResult{
			Success:                 true,
			VenueCostUSD:            round2(venueCost),
			CatererCostUSD:          round2(catererCost),
			GratuityAndTaxBufferUSD: buffer,
			TotalEstimatedUSD:       total,
			PerPersonUSD:            perPerson,
			RemainingOfficeBudget:   budget.RemainingBudgetUSD,
			WithinBudget:            withinBudget,
			RequiresHITLApproval:    requiresHITL,
			PolicyNotes:             notes,
		}, nil
	})
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

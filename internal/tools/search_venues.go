package tools

import (
	"fmt"
	"strings"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/tool"
	"google.golang.org/adk/tool/functiontool"

	"github.com/ianmckee66/L200-ianmckee/internal/store"
)

// SearchVenuesArgs defines the strict JSON input schema for search_office_venues_and_caterers.
type SearchVenuesArgs struct {
	OfficeID             string   `json:"office_id" jsonschema:"Required. Lowercase NimbusTech office identifier: austin, seattle, or london."`
	Query                string   `json:"query,omitempty" jsonschema:"Optional natural-language keywords (e.g., 'outdoor patio trivia vegan')."`
	Category             string   `json:"category,omitempty" jsonschema:"Optional filter: venue, caterer, or activity."`
	MinCapacity          int      `json:"min_capacity,omitempty" jsonschema:"Minimum attendee capacity required."`
	MaxTotalUSD          float64  `json:"max_total_usd,omitempty" jsonschema:"Optional maximum total cost ceiling in USD for this vendor."`
	RequiredDietaryTags  []string `json:"required_dietary_tags,omitempty" jsonschema:"Optional required dietary tags (e.g., vegan, gluten_free, halal, nut_free)."`
	WheelchairAccessible bool     `json:"wheelchair_accessible,omitempty" jsonschema:"If true, return only step-free wheelchair-accessible vendors."`
}

// VendorSummary is the compact structured vendor item returned to the LLM.
type VendorSummary struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	Category             string   `json:"category"`
	Description          string   `json:"description"`
	MaxCapacity          int      `json:"max_capacity"`
	FlatFeeUSD           float64  `json:"flat_fee_usd"`
	PerPersonUSD         float64  `json:"per_person_usd"`
	DietaryOptions       []string `json:"dietary_options"`
	WheelchairAccessible bool     `json:"wheelchair_accessible"`
	Rating               float64  `json:"rating"`
}

// SearchVenuesResult defines the strict JSON output schema for search_office_venues_and_caterers.
type SearchVenuesResult struct {
	Success bool             `json:"success"`
	Count   int              `json:"count"`
	Vendors []VendorSummary  `json:"vendors,omitempty"`
	Error   *GuidedToolError `json:"error,omitempty"`
}

// NewSearchVenuesTool constructs the search_office_venues_and_caterers ADK function tool.
func NewSearchVenuesTool(st store.Store) (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name: "search_office_venues_and_caterers",
		Description: "Searches the synthetic NimbusTech vendor catalog for venues, caterers, and activities in a specific office, " +
			"filtering by attendee capacity, budget ceiling, dietary accommodations, and wheelchair accessibility. " +
			"Automatically excludes prohibited vendor categories.",
	}, func(ctx agent.ToolContext, args SearchVenuesArgs) (SearchVenuesResult, error) {
		office := strings.ToLower(strings.TrimSpace(args.OfficeID))
		if office == "" {
			return SearchVenuesResult{
				Success: false,
				Error: &GuidedToolError{
					ErrorCode:     "MISSING_OFFICE_ID",
					Message:       "office_id is required to search local venues and caterers.",
					RecoverySteps: []string{"Ask the user for the target office and retry using valid_options."},
					ValidOptions:  st.ListOfficeIDs(ctx),
				},
			}, nil
		}

		vendors, err := st.SearchVendors(ctx, store.VendorSearchQuery{
			OfficeID:             office,
			QueryText:            args.Query,
			Category:             args.Category,
			MinCapacity:          args.MinCapacity,
			MaxTotalUSD:          args.MaxTotalUSD,
			Headcount:            args.MinCapacity,
			RequiredDietaryTags:  args.RequiredDietaryTags,
			WheelchairAccessible: args.WheelchairAccessible,
		})
		if err != nil {
			return SearchVenuesResult{
				Success: false,
				Error: &GuidedToolError{
					ErrorCode:     "SEARCH_FAILED",
					Message:       fmt.Sprintf("Vendor search failed: %v", err),
					RecoverySteps: []string{"Retry with broader query filters or verify office_id."},
					ValidOptions:  st.ListOfficeIDs(ctx),
				},
			}, nil
		}

		// Filter out prohibited categories before returning recommendations.
		var summaries []VendorSummary
		for _, v := range vendors {
			if v.Category == "high_risk_sports" || v.Category == "uncertified_caterer" {
				continue
			}
			summaries = append(summaries, VendorSummary{
				ID:                   v.ID,
				Name:                 v.Name,
				Category:             v.Category,
				Description:          v.Description,
				MaxCapacity:          v.MaxCapacity,
				FlatFeeUSD:           v.FlatFeeUSD,
				PerPersonUSD:         v.PerPersonUSD,
				DietaryOptions:       v.DietaryOptions,
				WheelchairAccessible: v.WheelchairAccessible,
				Rating:               v.Rating,
			})
		}

		if len(summaries) == 0 {
			return SearchVenuesResult{
				Success: false,
				Count:   0,
				Error: &GuidedToolError{
					ErrorCode: "NO_MATCHING_VENDORS",
					Message:   "No approved vendors matched all filters.",
					RecoverySteps: []string{
						"Relax max_total_usd, category, or query keywords and retry.",
						"Note that venues with 'byo_catering' can be paired with a separate caterer that satisfies dietary tags.",
					},
				},
			}, nil
		}

		return SearchVenuesResult{
			Success: true,
			Count:   len(summaries),
			Vendors: summaries,
		}, nil
	})
}

package tools

import (
	"google.golang.org/adk/tool"

	"github.com/ianmckee66/L200-ianmckee/internal/store"
)

// Toolset groups all typed ADK-Go tools by agent responsibility.
type Toolset struct {
	GetOfficeBudget   tool.Tool
	SearchVenues      tool.Tool
	RecallPreferences tool.Tool
	CalculateBudget   tool.Tool
	ReserveBooking    tool.Tool
	DispatchInvites   tool.Tool
}

// NewToolset builds and registers every CultureCraft function tool.
func NewToolset(st store.Store, hitlThresholdUSD float64) (*Toolset, error) {
	getBudget, err := NewGetOfficeBudgetTool(st)
	if err != nil {
		return nil, err
	}
	searchVenues, err := NewSearchVenuesTool(st)
	if err != nil {
		return nil, err
	}
	recallPrefs, err := NewRecallPreferencesTool(st)
	if err != nil {
		return nil, err
	}
	calcBudget, err := NewCalculateBudgetTool(st, hitlThresholdUSD)
	if err != nil {
		return nil, err
	}
	reserveBooking, err := NewReserveBookingTool(st, hitlThresholdUSD)
	if err != nil {
		return nil, err
	}
	dispatchInvites, err := NewDispatchInvitesTool(st)
	if err != nil {
		return nil, err
	}

	return &Toolset{
		GetOfficeBudget:   getBudget,
		SearchVenues:      searchVenues,
		RecallPreferences: recallPrefs,
		CalculateBudget:   calcBudget,
		ReserveBooking:    reserveBooking,
		DispatchInvites:   dispatchInvites,
	}, nil
}

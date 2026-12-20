package agents

import (
	"fmt"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/agent/llmagent"
	"google.golang.org/adk/agent/workflowagents/sequentialagent"
	"google.golang.org/adk/model"
	"google.golang.org/adk/tool"

	"github.com/ianmckee66/L200-ianmckee/internal/prompts"
	"github.com/ianmckee66/L200-ianmckee/internal/tools"
)

// ModelBundle enforces strategic model routing:
//   - Flash: fast coordination, vendor discovery, and policy self-evaluation
//   - Pro:   multi-constraint itinerary & budget optimization
type ModelBundle struct {
	Flash model.LLM
	Pro   model.LLM
}

// NewCultureCraftRootAgent assembles the ADK-Go multi-agent hierarchy:
//
//	CultureCoordinator (Flash)
//	 ├── VendorResearchAgent (Flash)
//	 └── EventPlanningPipeline (SequentialAgent)
//	      ├── EventPlannerAgent (Pro)
//	      └── PolicyAuditorAgent (Flash, self-eval guardrail)
func NewCultureCraftRootAgent(models ModelBundle, ts *tools.Toolset) (agent.Agent, error) {
	if models.Flash == nil || models.Pro == nil {
		return nil, fmt.Errorf("both Flash and Pro models are required for strategic model routing")
	}

	vendorResearcher, err := llmagent.New(llmagent.Config{
		Name:        "VendorResearchAgent",
		Model:       models.Flash,
		Description: "Looks up the office quarterly budget from GCS, recalls past office preferences, and shortlists approved venues, caterers, and activities.",
		Instruction: prompts.VendorResearchInstruction,
		Tools: []tool.Tool{
			ts.GetOfficeBudget,
			ts.RecallPreferences,
			ts.SearchVenues,
		},
		OutputKey: "research_shortlist",
	})
	if err != nil {
		return nil, fmt.Errorf("create VendorResearchAgent: %w", err)
	}

	eventPlanner, err := llmagent.New(llmagent.Config{
		Name:        "EventPlannerAgent",
		Model:       models.Pro,
		Description: "Optimizes multi-constraint office event plans and verifies exact itemized budget math.",
		Instruction: prompts.EventPlannerInstruction,
		Tools: []tool.Tool{
			ts.CalculateBudget,
			ts.GetOfficeBudget,
		},
		OutputKey: "draft_event_plan",
	})
	if err != nil {
		return nil, fmt.Errorf("create EventPlannerAgent: %w", err)
	}

	policyAuditor, err := llmagent.New(llmagent.Config{
		Name:        "PolicyAuditorAgent",
		Model:       models.Flash,
		Description: "Self-evaluation guardrail that audits the draft event plan against budget caps, vendor safety rules, and PII policy before returning to the user.",
		Instruction: prompts.PolicyAuditorInstruction,
		OutputKey:   "audited_event_plan",
	})
	if err != nil {
		return nil, fmt.Errorf("create PolicyAuditorAgent: %w", err)
	}

	planningPipeline, err := sequentialagent.New(sequentialagent.Config{
		AgentConfig: agent.Config{
			Name:        "EventPlanningPipeline",
			Description: "Sequential workflow that optimizes an itemized event plan (Gemini Pro) and immediately audits it for policy compliance (Gemini Flash).",
			SubAgents: []agent.Agent{
				eventPlanner,
				policyAuditor,
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("create EventPlanningPipeline: %w", err)
	}

	coordinator, err := llmagent.New(llmagent.Config{
		Name:              "CultureCoordinator",
		Model:             models.Flash,
		Description:       "Root coordinator for NimbusTech office culture event planning, budget compliance, and HITL-gated bookings/invites.",
		GlobalInstruction: prompts.GlobalConstitution,
		Instruction:       prompts.CoordinatorInstruction,
		SubAgents: []agent.Agent{
			vendorResearcher,
			planningPipeline,
		},
		Tools: []tool.Tool{
			ts.GetOfficeBudget,
			ts.ReserveBooking,
			ts.DispatchInvites,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("create CultureCoordinator: %w", err)
	}

	return coordinator, nil
}

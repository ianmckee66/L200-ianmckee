package tools

// GuidedToolError provides structured, actionable recovery instructions back to
// the LLM instead of crashing or returning opaque Go errors.
type GuidedToolError struct {
	ErrorCode     string   `json:"error_code" jsonschema:"Machine-readable error category (e.g., OFFICE_NOT_FOUND, OVER_BUDGET, CAPACITY_EXCEEDED, POLICY_VIOLATION)."`
	Message       string   `json:"message" jsonschema:"Human-readable explanation of why the tool call could not succeed."`
	RecoverySteps []string `json:"recovery_steps" jsonschema:"Ordered list of concrete steps the LLM should take to recover."`
	ValidOptions  []string `json:"valid_options,omitempty" jsonschema:"Optional valid values the LLM can use on retry."`
}

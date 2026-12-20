package privacy

import (
	"context"
	"fmt"
	"regexp"

	dlp "cloud.google.com/go/dlp/apiv2"
	"cloud.google.com/go/dlp/apiv2/dlppb"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
)

// Redactor scrubs sensitive PII (emails, phone numbers, payment cards, etc.)
// before data is written to structured logs or persisted to long-term memory.
type Redactor interface {
	Redact(ctx context.Context, input string) string
	Close() error
}

// RegexRedactor provides deterministic local PII redaction with zero network dependencies.
type RegexRedactor struct{}

var (
	emailRegex = regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)
	phoneRegex = regexp.MustCompile(`(?:\+?1[-.\s]?)?(?:\(\d{3}\)|\d{3})[-.\s]?\d{3}[-.\s]?\d{4}`)
	cardRegex  = regexp.MustCompile(`\b(?:\d[ -]*?){13,16}\b`)
	ssnRegex   = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)
)

// NewRegexRedactor returns a deterministic local PII scrubber.
func NewRegexRedactor() *RegexRedactor {
	return &RegexRedactor{}
}

// Redact replaces common PII patterns with typed redaction tokens.
func (r *RegexRedactor) Redact(ctx context.Context, input string) string {
	_, span := otel.Tracer("culturecraft/privacy").Start(ctx, "privacy.redact_regex")
	defer span.End()

	if input == "" {
		return ""
	}
	out := emailRegex.ReplaceAllString(input, "[REDACTED_EMAIL]")
	out = ssnRegex.ReplaceAllString(out, "[REDACTED_SSN]")
	out = cardRegex.ReplaceAllString(out, "[REDACTED_CARD]")
	out = phoneRegex.ReplaceAllString(out, "[REDACTED_PHONE]")
	span.SetAttributes(attribute.Bool("redacted", out != input))
	return out
}

// Close is a no-op for RegexRedactor.
func (r *RegexRedactor) Close() error { return nil }

// CloudDLPRedactor uses Google Cloud Sensitive Data Protection (Cloud DLP) to
// de-identify sensitive text, falling back to RegexRedactor if the API call fails.
type CloudDLPRedactor struct {
	client    *dlp.Client
	projectID string
	fallback  *RegexRedactor
}

// NewCloudDLPRedactor initializes a Cloud DLP client for active PII scrubbing.
func NewCloudDLPRedactor(ctx context.Context, projectID string) (*CloudDLPRedactor, error) {
	client, err := dlp.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("create cloud dlp client: %w", err)
	}
	return &CloudDLPRedactor{
		client:    client,
		projectID: projectID,
		fallback:  NewRegexRedactor(),
	}, nil
}

// Redact calls Cloud DLP DeidentifyContent and applies regex fallback on error.
func (d *CloudDLPRedactor) Redact(ctx context.Context, input string) string {
	ctx, span := otel.Tracer("culturecraft/privacy").Start(ctx, "dlp.redact")
	defer span.End()

	if input == "" {
		return ""
	}

	req := &dlppb.DeidentifyContentRequest{
		Parent: fmt.Sprintf("projects/%s/locations/global", d.projectID),
		InspectConfig: &dlppb.InspectConfig{
			InfoTypes: []*dlppb.InfoType{
				{Name: "EMAIL_ADDRESS"},
				{Name: "PHONE_NUMBER"},
				{Name: "CREDIT_CARD_NUMBER"},
				{Name: "US_SOCIAL_SECURITY_NUMBER"},
				{Name: "STREET_ADDRESS"},
			},
		},
		DeidentifyConfig: &dlppb.DeidentifyConfig{
			Transformation: &dlppb.DeidentifyConfig_InfoTypeTransformations{
				InfoTypeTransformations: &dlppb.InfoTypeTransformations{
					Transformations: []*dlppb.InfoTypeTransformations_InfoTypeTransformation{
						{
							PrimitiveTransformation: &dlppb.PrimitiveTransformation{
								Transformation: &dlppb.PrimitiveTransformation_ReplaceWithInfoTypeConfig{
									ReplaceWithInfoTypeConfig: &dlppb.ReplaceWithInfoTypeConfig{},
								},
							},
						},
					},
				},
			},
		},
		Item: &dlppb.ContentItem{
			DataItem: &dlppb.ContentItem_Value{Value: input},
		},
	}

	resp, err := d.client.DeidentifyContent(ctx, req)
	if err != nil {
		span.SetAttributes(attribute.Bool("dlp.fallback_used", true))
		return d.fallback.Redact(ctx, input)
	}
	out := resp.GetItem().GetValue()
	// Run deterministic regex pass as defense-in-depth.
	return d.fallback.Redact(ctx, out)
}

// Close releases the underlying Cloud DLP client connection.
func (d *CloudDLPRedactor) Close() error {
	if d.client == nil {
		return nil
	}
	return d.client.Close()
}

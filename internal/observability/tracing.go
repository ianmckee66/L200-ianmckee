package observability

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.36.0"
	"google.golang.org/adk/telemetry"
)

// BuildTelemetryOptions constructs ADK-Go OpenTelemetry options with service
// metadata and optional Google Cloud Trace export.
func BuildTelemetryOptions(ctx context.Context, serviceName, serviceVersion string, enableCloudTrace bool) ([]telemetry.Option, error) {
	res, err := resource.New(ctx, resource.WithAttributes(
		semconv.ServiceNameKey.String(serviceName),
		semconv.ServiceVersionKey.String(serviceVersion),
	))
	if err != nil {
		return nil, fmt.Errorf("create otel resource: %w", err)
	}
	opts := []telemetry.Option{
		telemetry.WithResource(res),
	}
	if enableCloudTrace {
		opts = append(opts, telemetry.WithOtelToCloud(true))
	}
	return opts, nil
}

package config

import (
	"context"
	"fmt"
	"os"
	"strings"

	secretmanager "cloud.google.com/go/secretmanager/apiv1"
	"cloud.google.com/go/secretmanager/apiv1/secretmanagerpb"
)

// SecretProvider abstracts runtime secret retrieval so production uses
// Google Cloud Secret Manager while local development and tests use env vars.
type SecretProvider interface {
	GetSecret(ctx context.Context, secretName, envFallback string) (string, error)
	Close() error
}

// GCPSecretManagerProvider loads secret versions from Google Cloud Secret Manager.
type GCPSecretManagerProvider struct {
	client    *secretmanager.Client
	projectID string
}

// NewGCPSecretManagerProvider initializes a Secret Manager client using Application Default Credentials.
func NewGCPSecretManagerProvider(ctx context.Context, projectID string) (*GCPSecretManagerProvider, error) {
	client, err := secretmanager.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("create secret manager client: %w", err)
	}
	return &GCPSecretManagerProvider{
		client:    client,
		projectID: projectID,
	}, nil
}

// GetSecret fetches the latest version of secretName from Secret Manager.
// If secretName is empty, it falls back to envFallback (if set).
func (p *GCPSecretManagerProvider) GetSecret(ctx context.Context, secretName, envFallback string) (string, error) {
	if secretName == "" {
		if envFallback != "" {
			return os.Getenv(envFallback), nil
		}
		return "", nil
	}
	resourceName := secretName
	if !strings.HasPrefix(secretName, "projects/") {
		resourceName = fmt.Sprintf("projects/%s/secrets/%s/versions/latest", p.projectID, secretName)
	}
	resp, err := p.client.AccessSecretVersion(ctx, &secretmanagerpb.AccessSecretVersionRequest{
		Name: resourceName,
	})
	if err != nil {
		return "", fmt.Errorf("access secret version %q: %w", secretName, err)
	}
	return strings.TrimSpace(string(resp.GetPayload().GetData())), nil
}

// Close releases the underlying Secret Manager gRPC connection.
func (p *GCPSecretManagerProvider) Close() error {
	if p.client == nil {
		return nil
	}
	return p.client.Close()
}

// EnvSecretProvider resolves secrets strictly from environment variables for local development/tests.
type EnvSecretProvider struct{}

// GetSecret reads the secret value from envFallback.
func (EnvSecretProvider) GetSecret(_ context.Context, _ string, envFallback string) (string, error) {
	if envFallback == "" {
		return "", nil
	}
	return strings.TrimSpace(os.Getenv(envFallback)), nil
}

// Close is a no-op for EnvSecretProvider.
func (EnvSecretProvider) Close() error { return nil }

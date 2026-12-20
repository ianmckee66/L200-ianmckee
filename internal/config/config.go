package config

import (
	"os"
	"strconv"
)

// Config holds all runtime settings for CultureCraft.
// Sensitive values are never hardcoded; in GCP mode they are loaded via
// Secret Manager (see secrets.go) or Workload Identity (ADC).
type Config struct {
	ProjectID            string
	Location             string
	UseVertexAI          bool
	StorageMode          string // "local" or "gcp"
	PrivacyMode          string // "local" or "gcp"
	AuthMode             string // "local" or "iap"
	EnableCloudTrace     bool
	BudgetGCSBucket      string
	BudgetGCSObject      string
	LocalBudgetCSV       string
	FlashModel           string
	ProModel             string
	HITLSpendThreshold   float64
	PerPersonCapUSD      float64
	DefaultOfficeBudget  float64
	IAPJWTAudience       string
	IAPAudienceSecretRef string
	GeminiAPIKeySecret   string
	HTTPAddr             string
}

// Load reads non-sensitive configuration from environment variables with safe defaults.
func Load() Config {
	return Config{
		ProjectID:            getEnv("GOOGLE_CLOUD_PROJECT", "nimbustech-demo"),
		Location:             getEnv("GOOGLE_CLOUD_LOCATION", "us-central1"),
		UseVertexAI:          getEnvBool("GOOGLE_GENAI_USE_VERTEXAI", true),
		StorageMode:          getEnv("STORAGE_MODE", "local"),
		PrivacyMode:          getEnv("PRIVACY_MODE", "local"),
		AuthMode:             getEnv("AUTH_MODE", "local"),
		EnableCloudTrace:     getEnvBool("ENABLE_CLOUD_TRACE", false),
		BudgetGCSBucket:      getEnv("BUDGET_GCS_BUCKET", ""),
		BudgetGCSObject:      getEnv("BUDGET_GCS_OBJECT", "office_budgets.csv"),
		LocalBudgetCSV:       getEnv("LOCAL_BUDGET_CSV", "data/office_budgets.csv"),
		FlashModel:           getEnv("FLASH_MODEL", "gemini-2.5-flash"),
		ProModel:             getEnv("PRO_MODEL", "gemini-2.5-pro"),
		HITLSpendThreshold:   getEnvFloat("HITL_SPEND_THRESHOLD_USD", 150.0),
		PerPersonCapUSD:      getEnvFloat("PER_PERSON_CAP_USD", 50.0),
		DefaultOfficeBudget:  getEnvFloat("DEFAULT_OFFICE_BUDGET_USD", 500.0),
		IAPJWTAudience:       getEnv("IAP_JWT_AUDIENCE", ""),
		IAPAudienceSecretRef: getEnv("IAP_AUDIENCE_SECRET_NAME", ""),
		GeminiAPIKeySecret:   getEnv("GEMINI_API_KEY_SECRET_NAME", ""),
		HTTPAddr:             getEnv("PORT", "8080"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func getEnvFloat(key string, fallback float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fallback
	}
	return f
}

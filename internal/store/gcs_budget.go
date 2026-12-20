package store

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/storage"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
)

// GCSBudgetSheetReader reads office quarterly budgets from a shared CSV sheet
// stored in Google Cloud Storage, with TTL caching and a local CSV/$500 default fallback.
type GCSBudgetSheetReader struct {
	bucket          string
	object          string
	localCSVPath    string
	defaultBudget   float64
	defaultPerCap   float64
	client          *storage.Client
	cacheTTL        time.Duration
	mu              sync.RWMutex
	cachedAt        time.Time
	cachedRows      map[string]OfficeBudget
	cachedSource    string
	supportedOffice []string
}

// NewLocalBudgetSheetReader creates a reader backed by a local CSV file and $500 default per office.
func NewLocalBudgetSheetReader(localCSVPath string, defaultBudget, defaultPerCap float64) *GCSBudgetSheetReader {
	return &GCSBudgetSheetReader{
		localCSVPath:    localCSVPath,
		defaultBudget:   defaultBudget,
		defaultPerCap:   defaultPerCap,
		cacheTTL:        60 * time.Second,
		supportedOffice: []string{"austin", "seattle", "london"},
	}
}

// NewGCSBudgetSheetReader creates a reader backed by a shared CSV sheet in GCS.
func NewGCSBudgetSheetReader(ctx context.Context, bucket, object, localCSVPath string, defaultBudget, defaultPerCap float64) (*GCSBudgetSheetReader, error) {
	client, err := storage.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("create gcs client: %w", err)
	}
	return &GCSBudgetSheetReader{
		bucket:          bucket,
		object:          object,
		localCSVPath:    localCSVPath,
		defaultBudget:   defaultBudget,
		defaultPerCap:   defaultPerCap,
		client:          client,
		cacheTTL:        60 * time.Second,
		supportedOffice: []string{"austin", "seattle", "london"},
	}, nil
}

// ListOfficeIDs returns all known synthetic NimbusTech office identifiers.
func (r *GCSBudgetSheetReader) ListOfficeIDs(_ context.Context) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, len(r.supportedOffice))
	copy(out, r.supportedOffice)
	return out
}

// GetBudgetAllocation loads the quarterly budget for officeID from GCS (or local CSV fallback).
func (r *GCSBudgetSheetReader) GetBudgetAllocation(ctx context.Context, officeID, quarter string) (OfficeBudget, error) {
	ctx, span := otel.Tracer("culturecraft/store").Start(ctx, "gcs.get_office_budget")
	defer span.End()

	normOffice := strings.ToLower(strings.TrimSpace(officeID))
	normQuarter := strings.ToUpper(strings.TrimSpace(quarter))
	if normQuarter == "" {
		normQuarter = "2026-Q3"
	}
	span.SetAttributes(
		attribute.String("office_id", normOffice),
		attribute.String("quarter", normQuarter),
	)

	rows, source, err := r.loadSheet(ctx)
	if err != nil {
		return OfficeBudget{}, err
	}

	key := normOffice + "|" + normQuarter
	if row, ok := rows[key]; ok {
		row.Source = source
		return row, nil
	}
	// Try matching office regardless of quarter using the $500 default allocation.
	for _, row := range rows {
		if row.OfficeID == normOffice {
			row.Quarter = normQuarter
			row.Source = source
			return row, nil
		}
	}

	return OfficeBudget{}, fmt.Errorf("office %q not found in budget sheet", officeID)
}

func (r *GCSBudgetSheetReader) loadSheet(ctx context.Context) (map[string]OfficeBudget, string, error) {
	r.mu.RLock()
	if r.cachedRows != nil && time.Since(r.cachedAt) < r.cacheTTL {
		defer r.mu.RUnlock()
		return r.cachedRows, r.cachedSource, nil
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()

	var reader io.ReadCloser
	source := "local_csv"

	if r.client != nil && r.bucket != "" && r.object != "" {
		objReader, err := r.client.Bucket(r.bucket).Object(r.object).NewReader(ctx)
		if err == nil {
			reader = objReader
			source = fmt.Sprintf("gs://%s/%s", r.bucket, r.object)
		}
	}

	if reader == nil && r.localCSVPath != "" {
		f, err := os.Open(r.localCSVPath)
		if err == nil {
			reader = f
			source = "local_csv"
		}
	}

	rows := make(map[string]OfficeBudget)
	if reader != nil {
		defer reader.Close()
		parsed, err := parseBudgetCSV(reader, r.defaultBudget, r.defaultPerCap)
		if err == nil && len(parsed) > 0 {
			rows = parsed
		}
	}

	// Deterministic $500/office default fallback if neither GCS nor local CSV is present.
	if len(rows) == 0 {
		source = "default_500"
		for _, office := range []struct{ id, name string }{
			{"austin", "NimbusTech Austin Hub"},
			{"seattle", "NimbusTech Seattle Hub"},
			{"london", "NimbusTech London Hub"},
		} {
			rows[office.id+"|2026-Q3"] = OfficeBudget{
				OfficeID:           office.id,
				OfficeName:         office.name,
				Quarter:            "2026-Q3",
				TotalBudgetUSD:     r.defaultBudget,
				RemainingBudgetUSD: r.defaultBudget,
				PerPersonCapUSD:    r.defaultPerCap,
				Source:             source,
			}
		}
	}

	r.cachedRows = rows
	r.cachedSource = source
	r.cachedAt = time.Now()
	return rows, source, nil
}

func parseBudgetCSV(rd io.Reader, defaultBudget, defaultPerCap float64) (map[string]OfficeBudget, error) {
	cr := csv.NewReader(rd)
	records, err := cr.ReadAll()
	if err != nil {
		return nil, err
	}
	out := make(map[string]OfficeBudget)
	for i, rec := range records {
		if i == 0 || len(rec) < 4 {
			continue
		}
		officeID := strings.ToLower(strings.TrimSpace(rec[0]))
		officeName := strings.TrimSpace(rec[1])
		quarter := strings.ToUpper(strings.TrimSpace(rec[2]))
		budgetUSD, err := strconv.ParseFloat(strings.TrimSpace(rec[3]), 64)
		if err != nil || budgetUSD <= 0 {
			budgetUSD = defaultBudget
		}
		perCap := defaultPerCap
		if len(rec) >= 5 {
			if parsedCap, err := strconv.ParseFloat(strings.TrimSpace(rec[4]), 64); err == nil && parsedCap > 0 {
				perCap = parsedCap
			}
		}
		out[officeID+"|"+quarter] = OfficeBudget{
			OfficeID:           officeID,
			OfficeName:         officeName,
			Quarter:            quarter,
			TotalBudgetUSD:     budgetUSD,
			RemainingBudgetUSD: budgetUSD,
			PerPersonCapUSD:    perCap,
		}
	}
	return out, nil
}

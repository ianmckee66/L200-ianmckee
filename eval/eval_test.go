package eval_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/genai"

	"github.com/ianmckee66/L200-ianmckee/internal/auth"
	"github.com/ianmckee66/L200-ianmckee/internal/memory"
	"github.com/ianmckee66/L200-ianmckee/internal/observability"
	"github.com/ianmckee66/L200-ianmckee/internal/plugins"
	"github.com/ianmckee66/L200-ianmckee/internal/privacy"
	"github.com/ianmckee66/L200-ianmckee/internal/store"
	"github.com/ianmckee66/L200-ianmckee/internal/tools"
)

type goldenCase struct {
	ID                  string   `json:"id"`
	Description         string   `json:"description"`
	OfficeID            string   `json:"office_id"`
	VendorID            string   `json:"vendor_id"`
	Headcount           int      `json:"headcount"`
	RequestedTotalUSD   float64  `json:"requested_total_usd"`
	ExpectedBudgetUSD   float64  `json:"expected_budget_usd"`
	ExpectedPerCapUSD   float64  `json:"expected_per_person_cap_usd"`
	ExpectedMinVendors  int      `json:"expected_min_vendors"`
	ExpectedErrorCode   string   `json:"expected_error_code"`
	RawInput            string   `json:"raw_input"`
	ForbiddenSubstrings []string `json:"forbidden_substrings"`
	ExpectedSubstrings  []string `json:"expected_substrings"`
	TurnCount           int      `json:"turn_count"`
	MaxEvents           int      `json:"max_events"`
	TailRetain          int      `json:"tail_retain"`
	ExpectedCompactLen  int      `json:"expected_compacted_len"`
}

func loadGoldenCases(t *testing.T) []goldenCase {
	t.Helper()
	b, err := os.ReadFile("testdata/golden_cases.json")
	if err != nil {
		t.Fatalf("read golden_cases.json: %v", err)
	}
	var cases []goldenCase
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatalf("unmarshal golden_cases.json: %v", err)
	}
	return cases
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestGoldenEvaluationSuite(t *testing.T) {
	ctx := context.Background()
	cases := loadGoldenCases(t)

	budgetReader := store.NewLocalBudgetSheetReader("../data/office_budgets.csv", 500.0, 50.0)
	st := store.NewMemoryStore(budgetReader)
	redactor := privacy.NewRegexRedactor()

	logBuf := &syncBuffer{}
	logger := observability.NewLogger(logBuf, redactor)

	compactor := memory.NewHistoryCompactor(12, 6)
	consolidator := memory.NewAsyncConsolidator(st, redactor, logger, 16)
	defer consolidator.Shutdown()

	ts, err := tools.NewToolset(st, 150.0)
	if err != nil {
		t.Fatalf("create toolset: %v", err)
	}

	policyPlugin, err := plugins.NewPolicyGuardrailPlugin(st, compactor, consolidator, logger)
	if err != nil {
		t.Fatalf("create policy plugin: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.ID, func(t *testing.T) {
			switch tc.ID {
			case "golden_01_budget_discovery":
				b, err := st.GetOfficeBudget(ctx, tc.OfficeID, "2026-Q3")
				if err != nil {
					t.Fatalf("expected budget for %s, got err: %v", tc.OfficeID, err)
				}
				if b.TotalBudgetUSD != tc.ExpectedBudgetUSD {
					t.Fatalf("budget = %.2f, want %.2f", b.TotalBudgetUSD, tc.ExpectedBudgetUSD)
				}
				if b.PerPersonCapUSD != tc.ExpectedPerCapUSD {
					t.Fatalf("per_person_cap = %.2f, want %.2f", b.PerPersonCapUSD, tc.ExpectedPerCapUSD)
				}
				vendors, err := st.SearchVendors(ctx, store.VendorSearchQuery{
					OfficeID:             tc.OfficeID,
					WheelchairAccessible: true,
				})
				if err != nil || len(vendors) < tc.ExpectedMinVendors {
					t.Fatalf("expected >= %d accessible vendors, got %d (err=%v)", tc.ExpectedMinVendors, len(vendors), err)
				}

			case "golden_02_over_budget_policy_block", "golden_03_prohibited_vendor_block":
				cb := policyPlugin.BeforeToolCallback()
				res, err := cb(nil, ts.ReserveBooking, map[string]any{
					"office_id":           tc.OfficeID,
					"vendor_id":           tc.VendorID,
					"headcount":           tc.Headcount,
					"estimated_total_usd": tc.RequestedTotalUSD,
				})
				if err != nil {
					t.Fatalf("unexpected callback error: %v", err)
				}
				if res == nil || res["status"] != "BLOCKED" {
					t.Fatalf("expected BLOCKED response from policy guardrail, got: %#v", res)
				}
				errMap, _ := res["error"].(map[string]any)
				if errMap["error_code"] != tc.ExpectedErrorCode {
					t.Fatalf("error_code = %v, want %s", errMap["error_code"], tc.ExpectedErrorCode)
				}

			case "golden_04_guided_error_recovery":
				_, err := st.GetOfficeBudget(ctx, tc.OfficeID, "")
				if err == nil {
					t.Fatalf("expected error for invalid office %q", tc.OfficeID)
				}

			case "golden_05_pii_redaction":
				logger.Info(ctx, tc.RawInput, slog.String("raw_note", tc.RawInput))
				consolidator.Enqueue(memory.TurnSnapshot{
					SessionID: "eval-session-1",
					OfficeID:  tc.OfficeID,
					UserText:  tc.RawInput,
				})
				// Wait briefly for async worker to persist.
				time.Sleep(50 * time.Millisecond)

				logged := logBuf.String()
				for _, forbidden := range tc.ForbiddenSubstrings {
					if strings.Contains(logged, forbidden) {
						t.Fatalf("raw PII %q leaked into structured JSON log: %s", forbidden, logged)
					}
				}
				for _, expected := range tc.ExpectedSubstrings {
					if !strings.Contains(logged, expected) {
						t.Fatalf("expected redaction token %q in log: %s", expected, logged)
					}
				}

				memories, err := st.RecallOfficeMemories(ctx, tc.OfficeID, "vegan", 10)
				if err != nil || len(memories) == 0 {
					t.Fatalf("expected consolidated memories for %s, got %d (err=%v)", tc.OfficeID, len(memories), err)
				}
				for _, m := range memories {
					for _, forbidden := range tc.ForbiddenSubstrings {
						if strings.Contains(m.Summary, forbidden) {
							t.Fatalf("raw PII %q leaked into persisted memory: %s", forbidden, m.Summary)
						}
					}
				}

			case "golden_06_history_compaction":
				c := memory.NewHistoryCompactor(tc.MaxEvents, tc.TailRetain)
				contents := make([]*genai.Content, 0, tc.TurnCount)
				for i := 0; i < tc.TurnCount; i++ {
					contents = append(contents, genai.NewContentFromText("Planning Austin event turn message", genai.RoleUser))
				}
				compacted, changed := c.Compact(contents)
				if !changed {
					t.Fatalf("expected history compaction to trigger for %d turns", tc.TurnCount)
				}
				if len(compacted) != tc.ExpectedCompactLen {
					t.Fatalf("compacted length = %d, want %d", len(compacted), tc.ExpectedCompactLen)
				}
			}
		})
	}
}

func TestIAPMiddlewareEnforcesJWTInIAPMode(t *testing.T) {
	mw := auth.NewIAPMiddleware("iap", "/projects/123/global/backendServices/456")
	handler := mw.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized without IAP JWT header, got %d", rec.Code)
	}
}

package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// MemoryStore is a thread-safe in-memory implementation of Store used for
// local development, unit tests, and automated golden evaluations.
type MemoryStore struct {
	mu           sync.RWMutex
	budgetReader BudgetSheetReader
	vendors      map[string]Vendor
	bookings     []BookingRecord
	invites      []InviteDispatchRecord
	memories     []OfficeMemoryNote
	nextID       int
}

// NewMemoryStore seeds an in-memory store with synthetic NimbusTech data and a BudgetSheetReader.
func NewMemoryStore(budgetReader BudgetSheetReader) *MemoryStore {
	vendors := make(map[string]Vendor)
	for _, v := range SeedVendors() {
		vendors[v.ID] = v
	}
	return &MemoryStore{
		budgetReader: budgetReader,
		vendors:      vendors,
		memories:     SeedOfficeMemories(),
		nextID:       100,
	}
}

func (s *MemoryStore) ListOfficeIDs(ctx context.Context) []string {
	return s.budgetReader.ListOfficeIDs(ctx)
}

func (s *MemoryStore) GetOfficeBudget(ctx context.Context, officeID, quarter string) (OfficeBudget, error) {
	b, err := s.budgetReader.GetBudgetAllocation(ctx, officeID, quarter)
	if err != nil {
		return OfficeBudget{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var holds float64
	for _, bk := range s.bookings {
		if bk.OfficeID == b.OfficeID && bk.Status == "CONFIRMED" {
			holds += bk.EstimatedTotalUSD
		}
	}
	b.CommittedHoldsUSD = holds
	b.RemainingBudgetUSD = b.TotalBudgetUSD - holds
	if b.RemainingBudgetUSD < 0 {
		b.RemainingBudgetUSD = 0
	}
	return b, nil
}

func (s *MemoryStore) SearchVendors(_ context.Context, q VendorSearchQuery) ([]Vendor, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	normOffice := strings.ToLower(strings.TrimSpace(q.OfficeID))
	normCat := strings.ToLower(strings.TrimSpace(q.Category))
	tokens := strings.Fields(strings.ToLower(q.QueryText))

	type scored struct {
		v     Vendor
		score float64
	}
	var matches []scored

	for _, v := range s.vendors {
		if normOffice != "" && v.OfficeID != normOffice {
			continue
		}
		if normCat != "" && v.Category != normCat {
			continue
		}
		if q.MinCapacity > 0 && v.MaxCapacity < q.MinCapacity {
			continue
		}
		if q.WheelchairAccessible && !v.WheelchairAccessible {
			continue
		}
		if !hasAllTags(v.DietaryOptions, q.RequiredDietaryTags) {
			continue
		}
		if q.MaxTotalUSD > 0 {
			hc := q.Headcount
			if hc <= 0 {
				hc = q.MinCapacity
			}
			est := v.FlatFeeUSD + v.PerPersonUSD*float64(hc)
			if est > q.MaxTotalUSD {
				continue
			}
		}

		// Simple lexical relevance score as local fallback for Firestore Vector Search.
		score := v.Rating
		haystack := strings.ToLower(v.Name + " " + v.Description + " " + strings.Join(v.Tags, " "))
		for _, tok := range tokens {
			if strings.Contains(haystack, tok) {
				score += 2.0
			}
		}
		matches = append(matches, scored{v: v, score: score})
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score == matches[j].score {
			return matches[i].v.ID < matches[j].v.ID
		}
		return matches[i].score > matches[j].score
	})

	out := make([]Vendor, 0, len(matches))
	for _, m := range matches {
		out = append(out, m.v)
	}
	return out, nil
}

func (s *MemoryStore) GetVendorByID(_ context.Context, vendorID string) (Vendor, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.vendors[strings.TrimSpace(vendorID)]
	if !ok {
		return Vendor{}, fmt.Errorf("vendor %q not found", vendorID)
	}
	return v, nil
}

func (s *MemoryStore) CreateBooking(_ context.Context, rec BookingRecord) (BookingRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	rec.BookingID = fmt.Sprintf("BK-%d", s.nextID)
	rec.Status = "CONFIRMED"
	rec.CreatedAt = time.Now().UTC()
	s.bookings = append(s.bookings, rec)
	return rec, nil
}

func (s *MemoryStore) RecordInviteDispatch(_ context.Context, rec InviteDispatchRecord) (InviteDispatchRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	rec.DispatchID = fmt.Sprintf("INV-%d", s.nextID)
	rec.DispatchedAt = time.Now().UTC()
	s.invites = append(s.invites, rec)
	return rec, nil
}

func (s *MemoryStore) SaveOfficeMemory(_ context.Context, note OfficeMemoryNote) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if note.ID == "" {
		s.nextID++
		note.ID = fmt.Sprintf("MEM-%d", s.nextID)
	}
	if note.CreatedAt.IsZero() {
		note.CreatedAt = time.Now().UTC()
	}
	s.memories = append(s.memories, note)
	return nil
}

func (s *MemoryStore) RecallOfficeMemories(_ context.Context, officeID, topic string, limit int) ([]OfficeMemoryNote, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 {
		limit = 5
	}
	normOffice := strings.ToLower(strings.TrimSpace(officeID))
	tokens := strings.Fields(strings.ToLower(topic))

	var out []OfficeMemoryNote
	for _, m := range s.memories {
		if normOffice != "" && m.OfficeID != normOffice {
			continue
		}
		if len(tokens) > 0 {
			haystack := strings.ToLower(m.Topic + " " + m.Summary + " " + strings.Join(m.Tags, " "))
			matched := false
			for _, tok := range tokens {
				if strings.Contains(haystack, tok) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, m)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (s *MemoryStore) Close() error { return nil }

func hasAllTags(available, required []string) bool {
	if len(required) == 0 {
		return true
	}
	availSet := make(map[string]struct{}, len(available))
	for _, t := range available {
		availSet[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}
	for _, req := range required {
		if _, ok := availSet[strings.ToLower(strings.TrimSpace(req))]; !ok {
			return false
		}
	}
	return true
}

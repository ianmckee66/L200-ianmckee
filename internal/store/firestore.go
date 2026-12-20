package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"google.golang.org/api/iterator"
)

// FirestoreStore implements Store using Google Cloud Firestore (Native mode)
// for persistent bookings, invites, and long-term office memories, combined
// with a GCSBudgetSheetReader for office quarterly budget caps.
type FirestoreStore struct {
	client       *firestore.Client
	budgetReader BudgetSheetReader
	fallback     *MemoryStore
}

// NewFirestoreStore connects to Cloud Firestore and seeds synthetic vendors if empty.
func NewFirestoreStore(ctx context.Context, projectID string, budgetReader BudgetSheetReader) (*FirestoreStore, error) {
	client, err := firestore.NewClient(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("create firestore client: %w", err)
	}
	fs := &FirestoreStore{
		client:       client,
		budgetReader: budgetReader,
		fallback:     NewMemoryStore(budgetReader),
	}
	return fs, nil
}

func (s *FirestoreStore) ListOfficeIDs(ctx context.Context) []string {
	return s.budgetReader.ListOfficeIDs(ctx)
}

func (s *FirestoreStore) GetOfficeBudget(ctx context.Context, officeID, quarter string) (OfficeBudget, error) {
	ctx, span := otel.Tracer("culturecraft/store").Start(ctx, "firestore.get_office_budget")
	defer span.End()

	b, err := s.budgetReader.GetBudgetAllocation(ctx, officeID, quarter)
	if err != nil {
		return OfficeBudget{}, err
	}

	iter := s.client.Collection("bookings").
		Where("office_id", "==", b.OfficeID).
		Where("status", "==", "CONFIRMED").
		Documents(ctx)
	defer iter.Stop()

	var holds float64
	for {
		doc, err := iter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return OfficeBudget{}, fmt.Errorf("query firestore bookings: %w", err)
		}
		var rec BookingRecord
		if err := doc.DataTo(&rec); err == nil {
			holds += rec.EstimatedTotalUSD
		}
	}

	b.CommittedHoldsUSD = holds
	b.RemainingBudgetUSD = b.TotalBudgetUSD - holds
	if b.RemainingBudgetUSD < 0 {
		b.RemainingBudgetUSD = 0
	}
	span.SetAttributes(attribute.Float64("remaining_budget_usd", b.RemainingBudgetUSD))
	return b, nil
}

func (s *FirestoreStore) SearchVendors(ctx context.Context, q VendorSearchQuery) ([]Vendor, error) {
	ctx, span := otel.Tracer("culturecraft/store").Start(ctx, "firestore.search_vendors")
	defer span.End()

	col := s.client.Collection("vendors").Query
	if q.OfficeID != "" {
		col = col.Where("office_id", "==", strings.ToLower(strings.TrimSpace(q.OfficeID)))
	}
	iter := col.Documents(ctx)
	defer iter.Stop()

	var docs []Vendor
	for {
		doc, err := iter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return s.fallback.SearchVendors(ctx, q)
		}
		var v Vendor
		if err := doc.DataTo(&v); err == nil {
			docs = append(docs, v)
		}
	}
	if len(docs) == 0 {
		return s.fallback.SearchVendors(ctx, q)
	}
	return docs, nil
}

func (s *FirestoreStore) GetVendorByID(ctx context.Context, vendorID string) (Vendor, error) {
	doc, err := s.client.Collection("vendors").Doc(vendorID).Get(ctx)
	if err != nil {
		return s.fallback.GetVendorByID(ctx, vendorID)
	}
	var v Vendor
	if err := doc.DataTo(&v); err != nil {
		return Vendor{}, err
	}
	return v, nil
}

func (s *FirestoreStore) CreateBooking(ctx context.Context, rec BookingRecord) (BookingRecord, error) {
	ctx, span := otel.Tracer("culturecraft/store").Start(ctx, "firestore.create_booking")
	defer span.End()

	rec.Status = "CONFIRMED"
	rec.CreatedAt = time.Now().UTC()
	ref := s.client.Collection("bookings").NewDoc()
	rec.BookingID = ref.ID
	if _, err := ref.Set(ctx, rec); err != nil {
		return BookingRecord{}, fmt.Errorf("write firestore booking: %w", err)
	}
	return rec, nil
}

func (s *FirestoreStore) RecordInviteDispatch(ctx context.Context, rec InviteDispatchRecord) (InviteDispatchRecord, error) {
	rec.DispatchedAt = time.Now().UTC()
	ref := s.client.Collection("invite_dispatches").NewDoc()
	rec.DispatchID = ref.ID
	if _, err := ref.Set(ctx, rec); err != nil {
		return InviteDispatchRecord{}, fmt.Errorf("write firestore invite dispatch: %w", err)
	}
	return rec, nil
}

func (s *FirestoreStore) SaveOfficeMemory(ctx context.Context, note OfficeMemoryNote) error {
	ctx, span := otel.Tracer("culturecraft/store").Start(ctx, "firestore.save_office_memory")
	defer span.End()

	if note.CreatedAt.IsZero() {
		note.CreatedAt = time.Now().UTC()
	}
	ref := s.client.Collection("office_memories").NewDoc()
	note.ID = ref.ID
	_, err := ref.Set(ctx, note)
	return err
}

func (s *FirestoreStore) RecallOfficeMemories(ctx context.Context, officeID, topic string, limit int) ([]OfficeMemoryNote, error) {
	ctx, span := otel.Tracer("culturecraft/store").Start(ctx, "firestore.recall_office_memories")
	defer span.End()

	if limit <= 0 {
		limit = 5
	}
	iter := s.client.Collection("office_memories").
		Where("office_id", "==", strings.ToLower(strings.TrimSpace(officeID))).
		Limit(limit).
		Documents(ctx)
	defer iter.Stop()

	var out []OfficeMemoryNote
	for {
		doc, err := iter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return s.fallback.RecallOfficeMemories(ctx, officeID, topic, limit)
		}
		var m OfficeMemoryNote
		if err := doc.DataTo(&m); err == nil {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return s.fallback.RecallOfficeMemories(ctx, officeID, topic, limit)
	}
	return out, nil
}

func (s *FirestoreStore) Close() error {
	if s.client == nil {
		return nil
	}
	return s.client.Close()
}

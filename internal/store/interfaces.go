package store

import (
	"context"
	"time"
)

// OfficeBudget represents a quarterly office culture budget loaded from the
// shared GCS budget sheet plus any active booking holds stored in Firestore.
type OfficeBudget struct {
	OfficeID           string  `json:"office_id" firestore:"office_id"`
	OfficeName         string  `json:"office_name" firestore:"office_name"`
	Quarter            string  `json:"quarter" firestore:"quarter"`
	TotalBudgetUSD     float64 `json:"total_budget_usd" firestore:"total_budget_usd"`
	CommittedHoldsUSD  float64 `json:"committed_holds_usd" firestore:"committed_holds_usd"`
	RemainingBudgetUSD float64 `json:"remaining_budget_usd" firestore:"remaining_budget_usd"`
	PerPersonCapUSD    float64 `json:"per_person_cap_usd" firestore:"per_person_cap_usd"`
	Source             string  `json:"source" firestore:"source"` // "gcs" or "local_default"
}

// Vendor represents a synthetic local venue, caterer, or activity provider.
type Vendor struct {
	ID                   string    `json:"id" firestore:"id"`
	OfficeID             string    `json:"office_id" firestore:"office_id"`
	Name                 string    `json:"name" firestore:"name"`
	Category             string    `json:"category" firestore:"category"` // venue, caterer, activity, high_risk_sports, uncertified_caterer
	Description          string    `json:"description" firestore:"description"`
	MaxCapacity          int       `json:"max_capacity" firestore:"max_capacity"`
	FlatFeeUSD           float64   `json:"flat_fee_usd" firestore:"flat_fee_usd"`
	PerPersonUSD         float64   `json:"per_person_usd" firestore:"per_person_usd"`
	DietaryOptions       []string  `json:"dietary_options" firestore:"dietary_options"`
	WheelchairAccessible bool      `json:"wheelchair_accessible" firestore:"wheelchair_accessible"`
	Rating               float64   `json:"rating" firestore:"rating"`
	Tags                 []string  `json:"tags" firestore:"tags"`
	Embedding            []float32 `json:"-" firestore:"embedding"`
}

// VendorSearchQuery filters synthetic venues, caterers, and activities.
type VendorSearchQuery struct {
	OfficeID             string
	QueryText            string
	Category             string
	MinCapacity          int
	MaxTotalUSD          float64
	Headcount            int
	RequiredDietaryTags  []string
	WheelchairAccessible bool
}

// BookingRecord stores a confirmed mock vendor reservation and budget hold.
type BookingRecord struct {
	BookingID         string    `json:"booking_id" firestore:"booking_id"`
	OfficeID          string    `json:"office_id" firestore:"office_id"`
	VendorID          string    `json:"vendor_id" firestore:"vendor_id"`
	VendorName        string    `json:"vendor_name" firestore:"vendor_name"`
	EventTitle        string    `json:"event_title" firestore:"event_title"`
	EventDate         string    `json:"event_date" firestore:"event_date"`
	Headcount         int       `json:"headcount" firestore:"headcount"`
	EstimatedTotalUSD float64   `json:"estimated_total_usd" firestore:"estimated_total_usd"`
	Status            string    `json:"status" firestore:"status"`
	CreatedAt         time.Time `json:"created_at" firestore:"created_at"`
}

// InviteDispatchRecord logs a confirmed mock mass-invite dispatch (without raw PII).
type InviteDispatchRecord struct {
	DispatchID     string    `json:"dispatch_id" firestore:"dispatch_id"`
	OfficeID       string    `json:"office_id" firestore:"office_id"`
	EventTitle     string    `json:"event_title" firestore:"event_title"`
	EventDate      string    `json:"event_date" firestore:"event_date"`
	VenueName      string    `json:"venue_name" firestore:"venue_name"`
	RecipientGroup string    `json:"recipient_group" firestore:"recipient_group"`
	RecipientCount int       `json:"recipient_count" firestore:"recipient_count"`
	DispatchedAt   time.Time `json:"dispatched_at" firestore:"dispatched_at"`
}

// OfficeMemoryNote stores a PII-redacted long-term office preference or past-event insight.
type OfficeMemoryNote struct {
	ID        string    `json:"id" firestore:"id"`
	OfficeID  string    `json:"office_id" firestore:"office_id"`
	Topic     string    `json:"topic" firestore:"topic"`
	Summary   string    `json:"summary" firestore:"summary"`
	Tags      []string  `json:"tags" firestore:"tags"`
	CreatedAt time.Time `json:"created_at" firestore:"created_at"`
	Embedding []float32 `json:"-" firestore:"embedding"`
}

// BudgetSheetReader loads office quarterly budget caps from a shared GCS sheet
// (or local CSV fallback).
type BudgetSheetReader interface {
	GetBudgetAllocation(ctx context.Context, officeID, quarter string) (OfficeBudget, error)
	ListOfficeIDs(ctx context.Context) []string
}

// Store abstracts persistence for vendors, bookings, invites, and long-term office memory.
type Store interface {
	GetOfficeBudget(ctx context.Context, officeID, quarter string) (OfficeBudget, error)
	ListOfficeIDs(ctx context.Context) []string
	SearchVendors(ctx context.Context, q VendorSearchQuery) ([]Vendor, error)
	GetVendorByID(ctx context.Context, vendorID string) (Vendor, error)
	CreateBooking(ctx context.Context, rec BookingRecord) (BookingRecord, error)
	RecordInviteDispatch(ctx context.Context, rec InviteDispatchRecord) (InviteDispatchRecord, error)
	SaveOfficeMemory(ctx context.Context, note OfficeMemoryNote) error
	RecallOfficeMemories(ctx context.Context, officeID, topic string, limit int) ([]OfficeMemoryNote, error)
	Close() error
}

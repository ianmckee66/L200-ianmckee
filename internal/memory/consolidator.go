package memory

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/ianmckee66/L200-ianmckee/internal/observability"
	"github.com/ianmckee66/L200-ianmckee/internal/privacy"
	"github.com/ianmckee66/L200-ianmckee/internal/store"
)

// TurnSnapshot captures the minimal data needed for asynchronous preference extraction.
type TurnSnapshot struct {
	SessionID string
	OfficeID  string
	UserText  string
	AgentText string
}

// AsyncConsolidator processes completed conversation turns on a background goroutine
// so PII scrubbing and long-term memory persistence never block the user response.
type AsyncConsolidator struct {
	store    store.Store
	redactor privacy.Redactor
	logger   *observability.Logger
	queue    chan TurnSnapshot
	wg       sync.WaitGroup
	cancel   context.CancelFunc
	closed   bool
	mu       sync.Mutex
}

// NewAsyncConsolidator starts a non-blocking background memory worker.
func NewAsyncConsolidator(st store.Store, redactor privacy.Redactor, logger *observability.Logger, bufferSize int) *AsyncConsolidator {
	if bufferSize <= 0 {
		bufferSize = 64
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &AsyncConsolidator{
		store:    st,
		redactor: redactor,
		logger:   logger,
		queue:    make(chan TurnSnapshot, bufferSize),
		cancel:   cancel,
	}
	c.wg.Add(1)
	go c.run(ctx)
	return c
}

// Enqueue schedules a turn for asynchronous memory consolidation without blocking.
func (c *AsyncConsolidator) Enqueue(snap TurnSnapshot) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return false
	}
	select {
	case c.queue <- snap:
		return true
	default:
		return false
	}
}

// Shutdown drains queued memory tasks gracefully and stops the background worker.
func (c *AsyncConsolidator) Shutdown() {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		close(c.queue)
	}
	c.mu.Unlock()
	c.wg.Wait()
	c.cancel()
}

func (c *AsyncConsolidator) run(ctx context.Context) {
	defer c.wg.Done()
	for snap := range c.queue {
		c.consolidateOne(ctx, snap)
	}
}

func (c *AsyncConsolidator) consolidateOne(ctx context.Context, snap TurnSnapshot) {
	combined := strings.TrimSpace(snap.UserText)
	if combined == "" {
		return
	}
	office := inferOffice(snap.OfficeID, combined)
	if office == "" {
		return
	}

	// Only persist turns that express durable dietary, accessibility, or vendor preferences.
	tags := extractPreferenceTags(combined)
	if len(tags) == 0 {
		return
	}

	// Active PII scrubbing before any long-term memory write.
	sanitized := c.redactor.Redact(ctx, combined)

	note := store.OfficeMemoryNote{
		OfficeID:  office,
		Topic:     "consolidated_preference",
		Summary:   sanitized,
		Tags:      tags,
		CreatedAt: time.Now().UTC(),
	}
	if err := c.store.SaveOfficeMemory(ctx, note); err != nil {
		if c.logger != nil {
			c.logger.Warn(ctx, "async memory consolidation failed",
				slog.String("office_id", office),
				slog.String("error", err.Error()),
			)
		}
		return
	}
	if c.logger != nil {
		c.logger.Info(ctx, "async memory consolidated",
			slog.String("event_type", "memory_consolidated"),
			slog.String("office_id", office),
			slog.String("session_id", snap.SessionID),
			slog.Any("tags", tags),
		)
	}
}

func inferOffice(explicit, text string) string {
	if explicit != "" {
		return strings.ToLower(strings.TrimSpace(explicit))
	}
	lower := strings.ToLower(text)
	for _, office := range []string{"austin", "seattle", "london"} {
		if strings.Contains(lower, office) {
			return office
		}
	}
	return ""
}

func extractPreferenceTags(text string) []string {
	lower := strings.ToLower(text)
	keywords := []string{"vegan", "vegetarian", "gluten-free", "gluten_free", "halal", "nut-free", "peanut", "wheelchair", "accessible", "patio", "trivia", "allergy"}
	var tags []string
	for _, kw := range keywords {
		if strings.Contains(lower, kw) {
			tags = append(tags, strings.ReplaceAll(kw, "-", "_"))
		}
	}
	return tags
}

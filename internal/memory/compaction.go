package memory

import (
	"fmt"
	"strings"

	"google.golang.org/genai"
)

// HistoryCompactor manages context window bloat using a sliding-window +
// rolling-summary compaction strategy. Recent raw turns are retained verbatim
// for crisp pronoun and tool-result resolution while older turns are compacted
// into a concise summary block.
type HistoryCompactor struct {
	MaxEventsBeforeCompact int
	TailRetainEvents       int
	MaxSummaryChars        int
}

// NewHistoryCompactor creates a compactor with sensible production defaults.
func NewHistoryCompactor(maxEvents, tailRetain int) *HistoryCompactor {
	if maxEvents <= 0 {
		maxEvents = 12
	}
	if tailRetain <= 0 || tailRetain >= maxEvents {
		tailRetain = 6
	}
	return &HistoryCompactor{
		MaxEventsBeforeCompact: maxEvents,
		TailRetainEvents:       tailRetain,
		MaxSummaryChars:        1200,
	}
}

// Compact reduces contents if len(contents) > MaxEventsBeforeCompact, returning
// the compacted slice and true when compaction occurred.
func (c *HistoryCompactor) Compact(contents []*genai.Content) ([]*genai.Content, bool) {
	if len(contents) <= c.MaxEventsBeforeCompact {
		return contents, false
	}

	splitIdx := len(contents) - c.TailRetainEvents
	if splitIdx <= 1 {
		return contents, false
	}

	older := contents[:splitIdx]
	tail := contents[splitIdx:]

	var summaryParts []string
	for _, msg := range older {
		if msg == nil {
			continue
		}
		var textBits []string
		for _, p := range msg.Parts {
			if p != nil && strings.TrimSpace(p.Text) != "" {
				textBits = append(textBits, strings.TrimSpace(p.Text))
			}
		}
		if len(textBits) > 0 {
			line := fmt.Sprintf("[%s]: %s", msg.Role, strings.Join(textBits, " "))
			if len(line) > 160 {
				line = line[:157] + "..."
			}
			summaryParts = append(summaryParts, line)
		}
	}

	summaryBody := strings.Join(summaryParts, "\n")
	if len(summaryBody) > c.MaxSummaryChars {
		summaryBody = summaryBody[:c.MaxSummaryChars] + "\n...[compacted]"
	}

	summaryContent := genai.NewContentFromText(
		fmt.Sprintf("COMPACTED CONVERSATION SUMMARY (%d earlier turns):\n%s", len(older), summaryBody),
		genai.RoleUser,
	)

	compacted := make([]*genai.Content, 0, 1+len(tail))
	compacted = append(compacted, summaryContent)
	compacted = append(compacted, tail...)
	return compacted, true
}

package link

import (
	"context"
	"encoding/json"
	"errors"
)

var ErrSummaryRetryConflict = errors.New("summary_retry_conflict")

type Summary struct {
	State   string   `json:"state" enums:"processing,ready,failed"`
	Attempt int      `json:"attempt" minimum:"1"`
	Bullets []string `json:"bullets,omitempty" minItems:"3" maxItems:"3"`
}

const providerAvailable = `NOT EXISTS (
 SELECT 1 FROM summary_provider_status provider WHERE provider.config_id=s.summary_config AND provider.rejected
)`

func (s *Service) summaryProjection() string {
	if s.summaryConfigID == "" {
		return "NULL::jsonb"
	}
	return `CASE WHEN s.summary_state IN ('processing','ready','failed') AND ` + providerAvailable + `
 THEN jsonb_build_object('config',s.summary_config,'state',s.summary_state,'attempt',s.summary_attempt,'bullets',s.summary_bullets)
 END`
}

func (s *Service) cardColumns() string {
	if s.summaryConfigID == "" {
		return columns + ", NULL::jsonb"
	}
	return columns + `, (SELECT ` + s.summaryProjection() + `
 FROM snapshots s WHERE s.link_id=links.id AND s.generation=links.generation)`
}

func (s *Service) visibleSummary(raw []byte) *Summary {
	if len(raw) == 0 {
		return nil
	}
	var stored struct {
		Summary
		Config string `json:"config"`
	}
	if json.Unmarshal(raw, &stored) != nil || stored.Config != s.summaryConfigID {
		return nil
	}
	return &stored.Summary
}

// RetrySummary only schedules an observed failed attempt. Replays return the
// latest state even if the new attempt has already finished.
func (s *Service) RetrySummary(ctx context.Context, owner, id string, attempt int) (Card, error) {
	if s.summaryConfigID != "" {
		_, err := s.db.ExecContext(ctx, `
UPDATE snapshots s SET summary_state='processing', summary_attempt=s.summary_attempt+1
FROM links l WHERE s.link_id=l.id AND s.generation=l.generation AND l.id=$1 AND l.user_id=$2
  AND l.state='ready' AND s.summary_config=$3 AND s.summary_state='failed' AND s.summary_attempt=$4 AND `+providerAvailable,
			id, owner, s.summaryConfigID, attempt)
		if err != nil {
			return Card{}, err
		}
	}
	card, err := s.Get(ctx, owner, id)
	if err != nil {
		return Card{}, err
	}
	if card.Summary == nil || card.Summary.Attempt <= attempt {
		return Card{}, ErrSummaryRetryConflict
	}
	return card, nil
}

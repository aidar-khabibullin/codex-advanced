package summary

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"linkbook/linkprocessing"
)

const requestTimeout = 45 * time.Second

type job struct {
	linkID     string
	generation int
	leaseUntil time.Time
	title      string
	document   []byte
}

// Run handles summaries in a separate loop so a slow provider cannot hold up archiving.
func Run(ctx context.Context, db *sql.DB, config linkprocessing.SummaryConfig) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		found, err := processNext(ctx, db, config)
		if err != nil && ctx.Err() == nil {
			slog.Error("Article summary queue operation failed")
		}
		if found && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func processNext(ctx context.Context, db *sql.DB, config linkprocessing.SummaryConfig) (bool, error) {
	var work job
	claimCtx, stopClaim := context.WithTimeout(ctx, 5*time.Second)
	err := db.QueryRowContext(claimCtx, `
WITH next AS (
    SELECT s.link_id, s.generation, l.title
    FROM snapshots s JOIN links l ON l.id=s.link_id AND l.generation=s.generation
    WHERE s.summary_config=$1 AND s.summary_state='processing' AND l.state='ready'
      AND (s.summary_lease_until IS NULL OR s.summary_lease_until<=clock_timestamp())
    ORDER BY s.extracted_at, s.link_id
    LIMIT 1 FOR UPDATE OF s SKIP LOCKED
)
UPDATE snapshots s SET summary_lease_until=clock_timestamp()+interval '60 seconds'
FROM next WHERE s.link_id=next.link_id AND s.generation=next.generation
RETURNING s.link_id::text, s.generation, s.summary_lease_until, COALESCE(next.title,''), s.document`, config.ID()).
		Scan(&work.linkID, &work.generation, &work.leaseUntil, &work.title, &work.document)
	stopClaim()
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	state := "failed"
	var raw []byte
	doc, err := linkprocessing.DecodeDocument(work.document)
	if err == nil {
		article := articleText(doc)
		if article != "" {
			bullets, err := generate(ctx, config, work.title, article)
			switch {
			case errors.Is(err, errProviderConfig):
				state = "disabled"
			case err == nil:
				raw, _ = json.Marshal(bullets)
				state = "ready"
			}
		}
	}
	if ctx.Err() != nil {
		// A later worker can reclaim this lease after shutdown.
		return true, ctx.Err()
	}
	publishCtx, stopPublish := context.WithTimeout(ctx, 5*time.Second)
	defer stopPublish()
	_, err = db.ExecContext(publishCtx, `
WITH completed AS (
    UPDATE snapshots SET summary_state=$4, summary_bullets=$5, summary_lease_until=NULL
    WHERE link_id=$1 AND generation=$2 AND summary_state='processing'
      AND summary_lease_until=$3 AND summary_lease_until>clock_timestamp()
    RETURNING summary_config, summary_state
)
INSERT INTO summary_provider_status(config_id, rejected, observed_lease)
SELECT summary_config, summary_state='disabled', $3
FROM completed WHERE summary_state IN ('ready','disabled')
ON CONFLICT (config_id) DO UPDATE SET rejected=EXCLUDED.rejected, observed_lease=EXCLUDED.observed_lease
WHERE summary_provider_status.observed_lease<=EXCLUDED.observed_lease`,
		work.linkID, work.generation, work.leaseUntil, state, raw)
	if err == nil && state != "ready" {
		slog.Info("Article summary ended", "link_id", work.linkID, "outcome", state)
	}
	return true, err
}

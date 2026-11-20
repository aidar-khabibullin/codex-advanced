ALTER TABLE snapshots
    ADD COLUMN summary_config TEXT,
    ADD COLUMN summary_state TEXT CHECK (summary_state IN ('processing', 'ready', 'failed', 'disabled')),
    ADD COLUMN summary_attempt INTEGER NOT NULL DEFAULT 1 CHECK (summary_attempt > 0),
    ADD COLUMN summary_bullets JSONB,
    ADD COLUMN summary_lease_until TIMESTAMPTZ,
    ADD CONSTRAINT snapshots_summary_config_matches_state CHECK (
        (summary_state IS NULL) = (summary_config IS NULL)
    ),
    ADD CONSTRAINT snapshots_summary_bullets_match_state CHECK (
        CASE WHEN summary_state IS NOT DISTINCT FROM 'ready'
            THEN summary_bullets IS NOT NULL AND jsonb_typeof(summary_bullets) = 'array' AND jsonb_array_length(summary_bullets) = 3
            ELSE summary_bullets IS NULL
        END
    ),
    ADD CONSTRAINT snapshots_summary_lease_matches_state CHECK (
        summary_lease_until IS NULL OR summary_state IS NOT DISTINCT FROM 'processing'
    );

CREATE INDEX snapshots_summary_queue ON snapshots(summary_config, extracted_at, link_id)
    WHERE summary_state = 'processing';

CREATE TABLE summary_provider_status (
    config_id TEXT PRIMARY KEY,
    rejected BOOLEAN NOT NULL,
    observed_lease TIMESTAMPTZ NOT NULL
);

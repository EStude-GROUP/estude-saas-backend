-- A scheduled move of one academic year's students to the next year. The
-- scheduler runs each SCHEDULED row once, when run_at has passed.
CREATE TABLE year_promotions (
 id uuid PRIMARY KEY, source_year_id uuid NOT NULL REFERENCES academic_years(id),
 plan jsonb NOT NULL, run_at timestamptz NOT NULL,
 status text NOT NULL CHECK(status IN('SCHEDULED','COMPLETED','FAILED','CANCELLED')),
 target_year_id uuid REFERENCES academic_years(id), result jsonb,
 error_message text NOT NULL DEFAULT '', created_by_id uuid NOT NULL REFERENCES users(id),
 finished_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
-- A year is promoted at most once; a failed or cancelled schedule can be replaced.
CREATE UNIQUE INDEX one_promotion_per_year ON year_promotions(source_year_id) WHERE status IN('SCHEDULED','COMPLETED');
CREATE INDEX due_year_promotions ON year_promotions(run_at) WHERE status='SCHEDULED';

-- Grade levels are a per-school catalogue managed by the administrator.
CREATE TABLE grade_levels (
 id uuid PRIMARY KEY, name text NOT NULL CHECK(char_length(name) BETWEEN 1 AND 60),
 sort_order integer NOT NULL DEFAULT 0 CHECK(sort_order BETWEEN 0 AND 1000), deleted_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX grade_levels_name ON grade_levels(lower(name)) WHERE deleted_at IS NULL;
INSERT INTO grade_levels(id,name,sort_order) VALUES
 (gen_random_uuid(),'Khối 10',10),(gen_random_uuid(),'Khối 11',11),(gen_random_uuid(),'Khối 12',12);
-- Existing classes stay unassigned: class names are not a reliable source for the grade.
ALTER TABLE school_classes ADD COLUMN grade_level_id uuid REFERENCES grade_levels(id);

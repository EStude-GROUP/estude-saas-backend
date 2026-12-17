-- Templates apply only to new course gradebooks; existing books remain intact.
ALTER TABLE subjects
 ADD COLUMN gradebook_assessment_mode text NOT NULL DEFAULT 'NUMERIC' CHECK (gradebook_assessment_mode IN ('NUMERIC','COMMENT')),
 ADD COLUMN gradebook_regular_columns integer NOT NULL DEFAULT 2 CHECK (gradebook_regular_columns BETWEEN 1 AND 20),
 ADD COLUMN gradebook_regular_weight double precision NOT NULL DEFAULT 1 CHECK (gradebook_regular_weight > 0 AND gradebook_regular_weight <= 100),
 ADD COLUMN gradebook_midterm_weight double precision NOT NULL DEFAULT 2 CHECK (gradebook_midterm_weight > 0 AND gradebook_midterm_weight <= 100),
 ADD COLUMN gradebook_final_weight double precision NOT NULL DEFAULT 3 CHECK (gradebook_final_weight > 0 AND gradebook_final_weight <= 100),
 ADD COLUMN gradebook_specialized boolean NOT NULL DEFAULT false,
 ADD CONSTRAINT subjects_gradebook_assessment CHECK (NOT gradebook_specialized OR gradebook_assessment_mode = 'NUMERIC');

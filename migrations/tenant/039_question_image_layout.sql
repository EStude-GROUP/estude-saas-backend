ALTER TABLE questions ADD COLUMN image_layout text NOT NULL DEFAULT 'QUESTION' CHECK (image_layout IN ('QUESTION','FIGURE'));

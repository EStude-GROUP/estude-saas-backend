-- Question bank trash: folders and questions are soft-deleted, restorable for 15 days, then a
-- daily job removes them. trash_batch groups everything removed by one folder deletion
-- (it holds the id of the deleted top folder); a question deleted on its own has none.
ALTER TABLE question_folders ADD COLUMN deleted_at timestamptz, ADD COLUMN trash_batch uuid;
ALTER TABLE questions ADD COLUMN trash_batch uuid, ADD COLUMN purged_at timestamptz;

-- Questions deleted before the trash existed are already gone for good (image released).
UPDATE questions SET purged_at=deleted_at WHERE deleted_at IS NOT NULL;

-- A trashed folder must not block creating a new folder with the same name.
DROP INDEX question_folder_name;
CREATE UNIQUE INDEX question_folder_name ON question_folders(teacher_id,coalesce(parent_id,'00000000-0000-0000-0000-000000000000'::uuid),name_key) WHERE deleted_at IS NULL;

CREATE INDEX question_folders_trash ON question_folders(teacher_id,deleted_at) WHERE deleted_at IS NOT NULL;
CREATE INDEX question_trash ON questions(teacher_id,deleted_at) WHERE deleted_at IS NOT NULL AND purged_at IS NULL;
CREATE INDEX question_trash_batch ON questions(trash_batch) WHERE trash_batch IS NOT NULL;

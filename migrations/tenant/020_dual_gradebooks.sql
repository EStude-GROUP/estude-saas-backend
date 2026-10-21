-- Keep academic semester marks and independent self-study results in one scoped
-- book, with explicit channels and separate publication snapshots.
ALTER TABLE gradebooks DROP CONSTRAINT gradebooks_result_mode_check;
ALTER TABLE gradebooks ADD CHECK(result_mode IN ('INTERNAL','LEGACY','DUAL'));
ALTER TABLE gradebooks ADD COLUMN regular_columns integer NOT NULL DEFAULT 0 CHECK(regular_columns BETWEEN 0 AND 20);
ALTER TABLE gradebooks ADD COLUMN regular_weight numeric NOT NULL DEFAULT 1 CHECK(regular_weight>0 AND regular_weight<=100);
ALTER TABLE gradebooks ADD COLUMN midterm_weight numeric NOT NULL DEFAULT 2 CHECK(midterm_weight>0 AND midterm_weight<=100);
ALTER TABLE gradebooks ADD COLUMN final_weight numeric NOT NULL DEFAULT 3 CHECK(final_weight>0 AND final_weight<=100);
UPDATE gradebooks SET regular_columns=CASE WHEN assessment_mode='COMMENT' THEN 2 ELSE (CASE WHEN annual_periods<=35 THEN 2 WHEN annual_periods<=70 THEN 3 ELSE 4 END)+(CASE WHEN specialized THEN 1 ELSE 0 END) END;
UPDATE gradebooks SET result_mode='DUAL';
ALTER TABLE grade_slot_mappings DROP CONSTRAINT grade_slot_mappings_slot_key_check;
ALTER TABLE grade_slot_mappings ADD CHECK(slot_key IN('GK','CK') OR slot_key ~ '^TX([1-9]|1[0-9]|20)$');
ALTER TABLE grade_items ADD COLUMN result_channel text NOT NULL DEFAULT 'INTERNAL' CHECK(result_channel IN ('INTERNAL','OFFICIAL'));
UPDATE grade_items SET result_channel='OFFICIAL' WHERE source_type='LEGACY' OR source_type='MANUAL' AND EXISTS(SELECT 1 FROM grade_slot_mappings m WHERE m.grade_item_id=grade_items.id);
ALTER TABLE gradebook_student_comments ADD COLUMN published_comment text;
ALTER TABLE gradebook_student_comments ADD COLUMN published_at timestamptz;
UPDATE gradebook_student_comments SET published_comment=comment,published_at=updated_at;
-- Freeze historical assignment/exam mappings as independent academic copies.
-- Future source edits must not silently change the academic marks.
CREATE TEMP TABLE grade_migration_copies(old_id uuid,new_id uuid) ON COMMIT DROP;
INSERT INTO grade_migration_copies SELECT i.id,gen_random_uuid() FROM grade_items i JOIN grade_slot_mappings m ON m.grade_item_id=i.id WHERE i.source_type IN('ASSIGNMENT','EXAM','LEGACY') OR i.max_score<>10;
INSERT INTO grade_items(id,revision,gradebook_id,class_id,subject_id,academic_year_id,term_id,source_type,source_id,source_key,title,max_score,assessment_purpose,status,attempt_policy,policy_version,created_by_id,published_at,created_at,course_offering_id,result_channel)
 SELECT c.new_id,0,i.gradebook_id,i.class_id,i.subject_id,i.academic_year_id,i.term_id,'MANUAL',NULL,'MANUAL:ACADEMIC_COPY:'||c.new_id::text,i.title,10,i.assessment_purpose,i.status,i.attempt_policy,i.policy_version,i.created_by_id,i.published_at,i.created_at,i.course_offering_id,'OFFICIAL' FROM grade_migration_copies c JOIN grade_items i ON i.id=c.old_id;
INSERT INTO student_grades(id,revision,grade_item_id,student_id,assessment_value,published_assessment_value,evaluation_status,publication_status,raw_score,max_score_snapshot,source_attempt_id,feedback,graded_by_id,graded_at,published_raw_score,published_evaluation_status,published_source_attempt_id,published_feedback,published_by_id,published_at)
 SELECT gen_random_uuid(),0,c.new_id,g.student_id,g.published_assessment_value,g.published_assessment_value,coalesce(g.published_evaluation_status,'NOT_GRADED'),CASE WHEN g.published_at IS NULL THEN 'DRAFT' ELSE 'PUBLISHED' END,round(g.published_raw_score/g.max_score_snapshot*10,1),10,NULL,coalesce(g.published_feedback,''),g.graded_by_id,g.graded_at,round(g.published_raw_score/g.max_score_snapshot*10,1),g.published_evaluation_status,NULL,g.published_feedback,g.published_by_id,g.published_at FROM grade_migration_copies c JOIN student_grades g ON g.grade_item_id=c.old_id;
UPDATE grade_slot_mappings m SET grade_item_id=c.new_id FROM grade_migration_copies c WHERE m.grade_item_id=c.old_id;

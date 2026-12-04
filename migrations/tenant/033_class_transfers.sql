-- Append-only record of why a student moved between classes of one year.
CREATE TABLE class_student_transfers (
 id uuid PRIMARY KEY, student_id uuid NOT NULL REFERENCES users(id),
 from_enrollment_id uuid NOT NULL REFERENCES class_student_enrollments(id),
 to_enrollment_id uuid NOT NULL REFERENCES class_student_enrollments(id),
 reason text NOT NULL DEFAULT '' CHECK(char_length(reason)<=500), actor_id uuid NOT NULL REFERENCES users(id),
 created_at timestamptz NOT NULL DEFAULT now()
);

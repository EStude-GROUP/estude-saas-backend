package tenancy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"

	"github.com/EStude-IUH/estude-backend/migrations"
	"gorm.io/gorm"
)

func MigrateControl(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(53946201001)`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`CREATE SCHEMA IF NOT EXISTS platform; REVOKE ALL ON SCHEMA platform FROM PUBLIC`).Error; err != nil {
			return err
		}
		return applyMigrations(tx, "control", "platform")
	})
}

func applyMigrations(tx *gorm.DB, folder, schema string) error {
	// schema is either the literal platform or generated solely from a UUID.
	table := `"` + schema + `".schema_migrations`
	if err := tx.Exec(`CREATE TABLE IF NOT EXISTS ` + table + ` (version text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`).Error; err != nil {
		return err
	}
	paths, err := fs.Glob(migrations.Files, folder+"/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(paths)
	for _, path := range paths {
		body, err := migrations.Files.ReadFile(path)
		if err != nil {
			return err
		}
		hash := sha256.Sum256(body)
		checksum := hex.EncodeToString(hash[:])
		var applied []struct{ Checksum string }
		if err := tx.Raw(`SELECT checksum FROM `+table+` WHERE version = ?`, path).Scan(&applied).Error; err != nil {
			return err
		}
		if len(applied) > 0 {
			if applied[0].Checksum != checksum {
				return fmt.Errorf("migration checksum changed: %s", path)
			}
			continue
		}
		if err := tx.Exec(string(body)).Error; err != nil {
			return fmt.Errorf("migration %s: %w", path, err)
		}
		if err := tx.Exec(`INSERT INTO `+table+` (version, checksum) VALUES (?, ?)`, path, checksum).Error; err != nil {
			return err
		}
	}
	return nil
}

// UpgradeAll is an explicit owner CLI operation, never an API/worker startup hook.
// Each tenant commits independently, while a per-tenant advisory lock serializes
// provisioning and upgrades. Failures preserve the old version; healthy tenants continue, and the CLI exits nonzero with a summary.
func UpgradeAll(ctx context.Context, db *gorm.DB) error {
	var tenants []Tenant
	if err := db.WithContext(ctx).Order("created_at").Find(&tenants).Error; err != nil {
		return err
	}
	var failures error
	for _, t := range tenants {
		if t.SchemaName != Schema(t.ID) {
			return ErrUnavailable
		}
		if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tenantLock(tx, t.Slug); err != nil {
				return err
			}
			if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, "estude:tenant-id:"+t.ID.String()).Error; err != nil {
				return err
			}
			if err := tx.Exec(`SELECT set_config('search_path', ?, true)`, `"`+t.SchemaName+`", pg_catalog, pg_temp`).Error; err != nil {
				return err
			}
			if err := applyMigrations(tx, "tenant", t.SchemaName); err != nil {
				return err
			}
			if err := grantTenant(tx, t); err != nil {
				return err
			}
			return tx.Exec(`INSERT INTO platform.tenant_audits(id,tenant_id,action,operator) VALUES(gen_random_uuid(),?,'SCHEMA_UPGRADE','migration-cli')`, t.ID).Error
		}); err != nil {
			failures = errors.Join(failures, fmt.Errorf("upgrade tenant %s: %w", t.Slug, err))
		}
	}
	return failures
}

func tenantLock(tx *gorm.DB, slug string) error {
	return tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, "estude:tenant:"+slug).Error
}

func grantTenant(tx *gorm.DB, t Tenant) error {
	schema, role := `"`+t.SchemaName+`"`, `"`+Role(t.ID)+`"`
	statements := []string{
		`GRANT USAGE ON SCHEMA ` + schema + ` TO ` + role,
		`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA ` + schema + ` TO ` + role,
		`REVOKE ALL ON TABLE ` + schema + `.schema_migrations FROM ` + role,
		`GRANT SELECT ON TABLE ` + schema + `.schema_migrations TO ` + role,
		`REVOKE UPDATE,DELETE ON TABLE ` + schema + `.exam_print_template_audits,` + schema + `.job_operation_audits,` + schema + `.identity_audits,` + schema + `.permission_policy_audits,` + schema + `.academic_audits,` + schema + `.parent_student_link_audits,` + schema + `.course_offering_audits,` + schema + `.content_audits,` + schema + `.content_resource_access_history,` + schema + `.grade_record_audits,` + schema + `.question_audits,` + schema + `.question_snapshots,` + schema + `.exam_audits,` + schema + `.exam_result_publications,` + schema + `.exam_scoring_versions,` + schema + `.student_lesson_completions,` + schema + `.progress_audits,` + schema + `.attendance_audits,` + schema + `.attendance_session_recipients,` + schema + `.ai_audits,` + schema + `.study_learning_events,` + schema + `.study_bundles,` + schema + `.study_practice_batches,` + schema + `.study_analysis_versions,` + schema + `.assessment_evidence,` + schema + `.baseline_selection_history,` + schema + `.study_ai_review_history,` + schema + `.study_ai_feedback,` + schema + `.learning_plan_history,` + schema + `.learning_task_history,` + schema + `.learning_reassessment_history,` + schema + `.learning_support_messages,` + schema + `.learning_audits,` + schema + `.online_session_audits,` + schema + `.online_session_join_events,` + schema + `.class_student_transfers FROM ` + role,
		`REVOKE DELETE ON TABLE ` + schema + `.class_teacher_assignments,` + schema + `.class_student_enrollments,` + schema + `.subject_teacher_assignments,` + schema + `.parent_student_links,` + schema + `.class_topics,` + schema + `.lessons,` + schema + `.lesson_resources,` + schema + `.learning_materials,` + schema + `.lms_assignments,` + schema + `.assignment_recipients,` + schema + `.assignment_submissions,` + schema + `.submission_files,` + schema + `.grade_items,` + schema + `.student_grades,` + schema + `.questions,` + schema + `.exams,` + schema + `.exam_recipients,` + schema + `.exam_attempts,` + schema + `.attendance_sessions,` + schema + `.attendance_records,` + schema + `.class_chat_messages,` + schema + `.class_chat_attachments,` + schema + `.online_sessions FROM ` + role,
		`GRANT USAGE ON SCHEMA platform,extensions TO ` + role,
		`GRANT EXECUTE ON FUNCTION platform.current_tenant(),platform.reserve_quota(text,bigint,text,uuid),platform.settle_quota(uuid,boolean),platform.tenant_entitled(text),platform.tenant_branding(),platform.tenant_logo(),platform.tenant_cover(),platform.reclaim_storage_quota(uuid),platform.settle_ai_quota(uuid,bigint) TO ` + role,
		`GRANT ` + role + ` TO estude_api, estude_worker WITH INHERIT FALSE, SET TRUE`,
		`GRANT USAGE ON SCHEMA ` + schema + ` TO estude_dispatcher`,
		`GRANT SELECT, UPDATE ON TABLE ` + schema + `.outbox_events TO estude_dispatcher`,
		`GRANT SELECT ON TABLE ` + schema + `.consumed_events,` + schema + `.schema_migrations TO estude_dispatcher`,
	}
	for _, statement := range statements {
		if err := tx.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

var ErrSchema = errors.New("database schema is unavailable or incompatible")

// Exact version and checksum matching also denies a newer schema to an older binary.
func CheckSchema(tx *gorm.DB, folder, schema string) error {
	if schema != "platform" && !regexpSchema.MatchString(schema) {
		return ErrSchema
	}
	var rows []struct{ Version, Checksum string }
	if err := tx.Raw(`SELECT version,checksum FROM "` + schema + `".schema_migrations`).Scan(&rows).Error; err != nil {
		return ErrSchema
	}
	files, err := fs.Glob(migrations.Files, folder+"/*.sql")
	if err != nil {
		return err
	}
	if len(rows) != len(files) {
		return ErrSchema
	}
	applied := map[string]string{}
	for _, r := range rows {
		applied[r.Version] = r.Checksum
	}
	for _, file := range files {
		body, err := migrations.Files.ReadFile(file)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		if applied[file] != hex.EncodeToString(sum[:]) {
			return ErrSchema
		}
	}
	return nil
}

var regexpSchema = regexp.MustCompile(`^tenant_[a-f0-9]{32}$`)

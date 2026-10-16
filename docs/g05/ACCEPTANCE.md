# Nghiệm thu G05

[Manifest source/log có hash](evidence/results.json) ghi đủ 20 API với HTTP successStatus theo contract G00; không coi sự có mặt route/model là bằng chứng parity.

| Gate | Nhóm kiểm chứng |
|---|---|
| SC-026 assignment-lifecycle | draft_crud_permissions_frozen_audience_and_pending_grade_core; upcoming_preview_and_parent_visibility_no_history_content_bypass; late_enrollment_explicit_extension_and_excuse_preserve_history; republish_retains_audience_notifications_and_extension_is_monotonic |
| SC-027 submission-retry | concurrent_idempotent_submit_hash_conflict_and_attempt_limit; private_submission_files_sealed_owner_scope_and_one_attempt_only |
| SC-028 submission-deadline | submission_deadline_due_inclusive_cutoff_exclusive_and_retry_after_close; upload_confirm_rechecks_deadline_after_external_io; registered_closure_validator_blocks_pending_submissions |
| SC-029 grade-return-atomic | source_grade_failure_rolls_back_return_audit_notification_and_outbox; source_configuration_reconcile_keeps_draft_and_published_snapshots |
| SC-030 resubmit-history | draft_grade_zero_return_regrade_privacy_and_highest_returned; withdraw_rejoin_requires_new_grant_but_own_history_and_files_survive |

Các kiểm bổ sung: content_guards_reject_unsettled_archive_and_show, never_published_delete_and_foreign_tenant_permission_boundary, file_validation_total_size_and_unused_quota_cleanup, regrant_and_teacher_replacement_apply_to_current_commands, outbox_inbox_idempotence_and_database_history_protection. G04 content guard được kiểm lại với source assignment thực tế; SC-024/025 chỉ mở rộng assignment evidence/history, completion tổng hợp vẫn G08.

91 integration subtest (18 G05), 17 unit Go với race detector, 257 frontend test; ESLint/Next production build; Chrome 2 trang G05 và teacher lesson panel, hồi quy 41 route G02–G04; Docker build và process smoke. Chrome tạo/công bố bài, học sinh PUT/confirm file và nộp, giáo viên lưu nháp, kiểm học sinh không thấy điểm/feedback, trả kết quả và đọc file private. Hạ tầng test disposable, không sửa Mongo/provider thật.

Gradebook source configuration được kiểm nối sourceKey/item hiện có mà giữ thang điểm/định danh; không tính là nghiệm thu API configure/official reports của G08. File tổng 25 MiB được kiểm bằng metadata sealed fixture có owner/context, còn PUT/GET/seal/ẩn danh dùng HTTP S3 fixture thật; không khai báo production load. CompletionRule/threshold được lưu và trả source evidence; UI tiến độ và quyết định completion G08 chưa bật. Exam-owned callbacks G07, notification/chat đầy đủ G09, AI G10 và backup/restore/TLS/performance G13 còn ngoài phạm vi.

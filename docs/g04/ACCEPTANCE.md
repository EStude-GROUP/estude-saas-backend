# Nghiệm thu G04

Xem [manifest có hash nguồn/log](evidence/results.json). Không suy nghiệm thu từ số route hoặc table. Bằng chứng HTTP đủ 38 route và status thành công theo contract nguồn; test lỗi kiểm phạm vi, role, permission, UUID/DTO và lifecycle riêng.

| Gate G00 | Bằng chứng G04 | Phạm vi |
|---|---|---|
| SC-022 content-visibility | draft_tree_scope_and_strict_contract; publication_chain_windows_and_retained_history; show_selected_resource_never_publishes_unrelated_content | Ba tầng công bố/lịch mở, preview giáo viên, xóa mềm/history, không lộ sibling |
| SC-023 file-confirm | signed_upload_verification_immutable_seal_and_no_generic_bypass; invalid_bytes_pending_visibility_and_upload_limits; checksum_mismatch_and_expired_orphan_cleanup; confirm_fence_rechecks_scope_after_external_io | Confirm retry, sai bytes/checksum, staging overwrite, expired cleanup, scope đổi giữa external I/O; S3 privacy unit + Chrome |
| SC-024 lesson-revision | access_revision_snapshots_remain_immutable | G04 bàn giao raw observation/snapshot và tăng requirement revision; không cấp completion. Quyết định bảo vệ/tính lại completion theo revision phải kiểm lại ở G08 |
| SC-025 content-withdrawal | reassignment_and_withdrawal_revoke_current_access; chunk_provenance_model_and_database_history_boundaries | Quyền đọc mới bị thu hồi; source và access history giữ nguyên. Submission/attempt history phải kiểm lại G05/G07 |

Các nhóm bổ sung: exact_sibling_order_and_concurrent_writers; reusable_library_atomic_assign_dedupe_and_archive; catalog_topics_and_never_published_soft_delete; activity_guards_and_transactional_outbox_inbox; outbox_consumer_rollback_dedupe_and_foreign_tenant_ids; permissions_rechecked_inside_domain_transaction. Chunk model kiểm persistence/provenance, không chạy extraction/embedding/AI provider.

73 integration subtest trên database tạm, 16 nhóm G04; Go vet/race/build, 13 Go unit test và 257 frontend test; ESLint, Next production build; Chrome 4 route G04 và hồi quy 37 route G02/G03. Chrome thao tác tạo chủ đề → PUT S3 → confirm → công bố → student signed preview → library → tạm ẩn; unsigned GET bị từ chối. Docker CLI/API/control/worker/dispatcher/scheduler smoke cùng schema mới.

Chưa nghiệm thu: assignment/gradebook/exam, completion tổng hợp G08, RAG/AI G10, notification/chat G09, dashboard/report G12, tải lớn/backup/restore/TLS/provider production G13. Việc tách SaaS admin được giữ và không chuyển UI control plane lại vào FE trường.

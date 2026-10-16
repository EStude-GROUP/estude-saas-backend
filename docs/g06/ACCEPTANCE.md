# Nghiệm thu G06

[Manifest log/source có hash](evidence/results.json) kiểm 14 API với HTTP successStatus từ contract G00, 2 models, 3 trang và 3 work package. Không coi route tồn tại là parity.

| Gate | Bằng chứng G06 |
|---|---|
| SC-031 question-validity | manual_crud_all_types_server_classification_and_search; definition_validation_unknown_fields_and_nullable_patch; ownership_role_permission_and_tenant_isolation; current_permission_is_rechecked_for_stale_principal |
| SC-032 folder-cycle | folder_tree_three_levels_duplicate_names_and_empty_delete; bulk_folder_move_atomic_and_owner_scoped; concurrent_duplicate_folder_has_one_winner |
| SC-033 question-snapshot — port readiness | snapshot_copies_definition_and_retains_image_after_replace_remove; snapshot_rejects_disabled_foreign_invalid_deleted_and_is_append_only; soft_delete_and_folder_release_preserve_snapshot_history; bulk_topic_move_creates_catalog_atomic_and_preserves_snapshot |

Kiểm thêm private_png_upload_sealed_scope_generic_bypass_denied; transaction_failure_rolls_back_question_folder_and_audit; external_io_rechecks_deleted_source_before_image_settlement; unattached_image_cleanup_reclaims_only_unreferenced_objects; current_assignment_revocation_blocks_new_work_but_keeps_own_bank.

Chrome dùng real Next production/Go API/private S3: tạo thư mục và câu hỏi, chọn đáp án/điểm/lời giải, canvas PNG → multipart → signed private read, sửa/gỡ ảnh, bulk move và xóa; mở đủ list/new/edit. Hồi quy G02–G05 vẫn chạy cùng fixture. Unit PNG kiểm cả dữ liệu giả/truncated/CRC/size; definition kiểm các loại, đáp án trùng/sai, partial-null và normalization tiếng Việt.

SC-033 ở G06 chứng minh snapshot port bất biến và giữ object; đề công bố/active attempt/projection đáp án học sinh phải kiểm lại G07. G06 từ chối student vào toàn bộ bank và không có public snapshot route; không tuyên bố student exam projection đã triển khai. Không kiểm provider thật, production performance/backup/retention hoặc AI generation.

Bộ nghiệm thu đầy đủ gồm 107 integration subtest (16 G06), 20 unit Go với race detector, 257 frontend test, ESLint/Next production build, 46 route Chrome G02–G06, Docker build và process smoke. Textarea dùng label/htmlFor để tên trường ổn định khi mở nội dung đã lưu; Chrome sửa câu hỏi xác minh trực tiếp thay đổi này.

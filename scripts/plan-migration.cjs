// Builds the planning ledger from source inventories; does not query a database.
// Status/evidence updates are retained by stable key on subsequent generations.
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const root = path.resolve(__dirname, '..');
const inventoryFile = path.join(root, 'docs/legacy-inventory.json');
const inventory = JSON.parse(fs.readFileSync(inventoryFile, 'utf8'));
const target = path.join(root, 'docs/MIGRATION_SCOPE.json');
const previous = fs.existsSync(target) ? JSON.parse(fs.readFileSync(target, 'utf8')) : {};
const phases = [
  ['G00', 'Khóa phạm vi và hợp đồng nghiệp vụ', []],
  ['G01', 'Hoàn thiện nền SaaS và adapters dùng chung', ['G00']],
  ['G02', 'Tài khoản, OTP, phiên và phân quyền', ['G01']],
  ['G03', 'Học vụ, phân công, ghi danh và liên kết phụ huynh', ['G02']],
  ['G04', 'Nội dung, tài liệu và không gian học tập', ['G03']],
  ['G05', 'Nền sổ điểm và bài tập/nộp bài', ['G04']],
  ['G06', 'Ngân hàng câu hỏi thủ công', ['G03', 'G04']],
  ['G07', 'Bài thi, lượt làm bài và chấm thi', ['G05', 'G06']],
  ['G08', 'Sổ điểm hoàn chỉnh, kết quả học kỳ và tiến độ', ['G05', 'G07']],
  ['G09', 'Điểm danh, lịch, thông báo và chat', ['G03', 'G04', 'G05', 'G07', 'G08']],
  ['G10', 'AI, RAG và Study Coach', ['G01', 'G04', 'G06', 'G07', 'G08', 'G09']],
  ['G11', 'Phân tích học tập, minh chứng và can thiệp', ['G08', 'G09', 'G10']],
  ['G12', 'Dashboard, portal phụ huynh và quản trị SaaS', ['G02', 'G03', 'G08', 'G09', 'G10', 'G11']],
  ['G13', 'Nghiệm thu toàn hệ thống và chuyển môi trường chạy', ['G12']],
].map(([id, name, dependencies]) => {
  const old = previous.phases?.find(p => p.id === id);
  const status = ['PLANNED', 'IN_PROGRESS', 'VERIFYING', 'ACCEPTED'].includes(old?.status) ? old.status : ['G00', 'G01'].includes(id) ? 'IN_PROGRESS' : 'PLANNED';
  if (status === 'ACCEPTED' && !old.evidence?.length) throw new Error(`Accepted phase lacks evidence: ${id}`);
  return { id, name, dependencies, status, evidence: old?.evidence ?? [] };
});
const phaseIds = new Set(phases.map(p => p.id));
const contentHandlers = new Set('classTopics createClassTopic updateClassTopic deleteClassTopic createMaterialUpload materialLibrary createLibraryMaterialUpload bulkAssignMaterials removeMaterialFromTopic confirmMaterialUpload materialDownloadUrl studentCourses studentCourse studentMaterialDownloadUrl studentMaterialPreviewUrl materialPreviewUrl deleteMaterial topics createTopic'.split(' '));
const coreExamHandlers = new Set('findAll findOne create update remove publish publishResults regradeAnswerKey createMakeup resolveQuestion archive grantException exceptions submissions classReport'.split(' '));
const examAIHandlers = new Set('examListAiAnalysis getClassReportAiAnalysis classReportAiAnalysis'.split(' '));
const parentLinkHandlers = new Set('getMyChildren listParentStudentLinks createParentStudentLinks getParentLinkSettings updateParentLinkSettings getParentChildren linkParentToStudent approveParentStudentLink updateParentStudentLink rejectParentStudentLink unlinkParentFromStudent'.split(' '));
function apiPhase(e) {
  switch (e.controller) {
    case 'HealthController': return 'G01';
    case 'AuthController': case 'PermissionsController': return 'G02';
    case 'UsersController': return ['getMyStudentOverview', 'getStudentOverview'].includes(e.handler) ? 'G12' : parentLinkHandlers.has(e.handler) ? 'G03' : 'G02';
    case 'AcademicDataController': return e.handler === 'termClosureChecklist' ? 'G08' : contentHandlers.has(e.handler) ? 'G04' : 'G03';
    case 'CourseController': return 'G03';
    case 'ContentController': return 'G04';
    case 'AssignmentController': return 'G05';
    case 'QuestionsController': return 'G06';
    case 'ExamAttemptsController': case 'TeacherSettingsController': return 'G07';
    case 'ExamsController': return coreExamHandlers.has(e.handler) ? 'G07' : examAIHandlers.has(e.handler) ? 'G10' : 'G11';
    case 'GradebookController': case 'ProgressController': return 'G08';
    case 'AttendanceController': case 'CalendarController': case 'ClassChatController': return 'G09';
    case 'EngagementController': return ['parentOverview', 'parentChildOverview'].includes(e.handler) ? 'G12' : 'G09';
    case 'AiQuestionsController': case 'DifficultySettingsController': case 'StudyCoachController': return 'G10';
    case 'LearningPlansController': case 'StudyAnalysisController': return 'G11';
    case 'DashboardController': return 'G12';
    default: throw new Error(`Unassigned controller ${e.controller}`);
  }
}
const modelGroups = {
  G02: 'User PermissionConfiguration SystemAccountSettings RefreshSession AuthOtpChallenge',
  G03: 'ParentStudentLink ParentStudentLinkAudit SystemParentLinkSettings AcademicYear Term Subject GradeComponent SchoolClass ClassTeacherAssignment ClassStudentEnrollment SubjectTeacherAssignment CourseOffering CourseTeacherAssignment CourseEnrollment CourseOfferingAudit',
  G04: 'Topic ClassTopic Lesson LessonResource LearningMaterial LearningMaterialChunk LearningMaterialAssignment',
  G05: 'Gradebook GradeItem StudentGrade GradeRecordAudit Assignment AssignmentRecipient Submission SubmissionFile',
  G06: 'Question QuestionFolder',
  G07: 'TeacherSettings Exam ExamRecipient ExamAttempt',
  G08: 'GradeSlotMapping GradebookStudentComment StudentGradeRecord StudentResourceProgress StudentLessonCompletion',
  G09: 'AcademicCalendarState AttendanceSession AttendanceSessionRecipient AttendanceRecord AttendanceAudit Notification NotificationRecipient ClassChatMessage ClassChatAttachment',
  G10: 'GeneratedQuestion AiQuestionDraft SystemAiQuestionSettings TeacherAiQuestionSettings ExamClassAnalysis KnowledgeMap KnowledgeTopic KnowledgeConcept KnowledgeConceptRelation Flashcard LearningEvent ConceptMastery ReviewSchedule Recommendation AiGenerationJob',
  G11: 'SubjectSupportReportCache ExamStudentTeacherReview StudyAnalysis StudyPracticeSet LearningObjective StudyPracticeAttempt StudyMaterialView AssessmentEvidence BaselineSelection BaselineSelectionHistory StudyAiFeedback StudyAiReview StudyAiReviewHistory LearningPlan LearningReassessment LearningReassessmentHistory LearningPlanHistory LearningTask LearningTaskHistory TaskProgress LearningSupportRequest LearningSupportMessage',
};
const modelOwners = new Map();
for (const [phase, names] of Object.entries(modelGroups)) for (const name of names.split(' ')) {
  if (modelOwners.has(name)) throw new Error(`Duplicate model owner: ${name}`);
  modelOwners.set(name, phase);
}
for (const name of inventory.models) if (!modelOwners.has(name)) throw new Error(`Unassigned model ${name}`);
for (const name of modelOwners.keys()) if (!inventory.models.includes(name)) throw new Error(`Model absent from source: ${name}`);
function pagePhase(route) {
  if (route === '/platform' || route.startsWith('/platform/')) return 'G12';
  if (['/', '/about', '/help'].includes(route)) return 'G13';
  if (['/dashboard', '/login', '/register', '/first-login/setup'].includes(route)) return 'G02';
  if (/\/(login|forgot-password|settings\/sessions)$/.test(route) || /^\/(admin|teacher|student|parent)$/.test(route)) return 'G02';
  if (route.startsWith('/parent/dashboard')) return 'G12';
  if (route.startsWith('/admin/')) {
    if (/^\/admin\/users\/students\/[^/]+$/.test(route)) return 'G12';
    if (/^\/admin\/(accounts|users)(\/|$)/.test(route) || /^\/admin\/settings\/(permissions|default-passwords|security)$/.test(route)) return 'G02';
    if (/^\/admin\/(academic-data|subjects|classes|subject-assignments|parent-student-links|course-offerings)$/.test(route) || route === '/admin/settings/parent-links') return 'G03';
    if (route === '/admin/settings/ai-question') return 'G10';
    if (/^\/admin\/settings\/(attendance|notifications)$/.test(route)) return 'G09';
    if (['/admin/dashboard', '/admin/settings', '/admin/settings/performance'].includes(route)) return 'G12';
  }
  if (route.startsWith('/teacher/')) {
    if (route === '/teacher/dashboard' || /^\/teacher\/students\/[^/]+$/.test(route)) return 'G12';
    if (['/teacher/classes', '/teacher/courses', '/teacher/students'].includes(route)) return 'G03';
    if (/^\/teacher\/classes\/[^/]+$/.test(route) || route === '/teacher/materials') return 'G04';
    if (route === '/teacher/question-bank/generate') return 'G10';
    if (route.startsWith('/teacher/question-bank')) return 'G06';
    if (/^\/teacher\/(learning-plans|learning-support|cohorts|support-requests)(\/|$)/.test(route) || /\/exams\/[^/]+\/(improvement|subject-support)$/.test(route)) return 'G11';
    if (/\/exams\/[^/]+\/analysis$/.test(route)) return 'G10';
    if (route.startsWith('/teacher/exams') || route === '/teacher/settings/exam-defaults') return 'G07';
    if (['/teacher/attendance', '/teacher/notifications'].includes(route)) return 'G09';
  }
  if (route.startsWith('/student/')) {
    if (route === '/student/dashboard') return 'G12';
    if (route.startsWith('/student/courses')) return 'G04';
    if (route.startsWith('/student/assignments')) return 'G05';
    if (route.startsWith('/student/learning-plans') || /\/attempts\/[^/]+\/study$/.test(route) || /^\/student\/study-coach\/practice(-results)?\//.test(route)) return 'G11';
    if (route.startsWith('/student/exams') || route.startsWith('/student/attempts')) return 'G07';
    if (route === '/student/grades') return 'G08';
    if (['/student/activity', '/student/calendar'].includes(route)) return 'G09';
    if (route.startsWith('/student/study-coach') || route.startsWith('/student/review')) return 'G10';
  }
  throw new Error(`Unassigned frontend page: ${route}`);
}
const verifyAgain = {
  G02: ['G09', 'G12', 'G13'], G03: ['G05', 'G07', 'G08', 'G09', 'G12', 'G13'], G04: ['G05', 'G07', 'G08', 'G10', 'G13'],
  G05: ['G08', 'G09', 'G13'], G06: ['G07', 'G10', 'G13'], G07: ['G08', 'G09', 'G10', 'G11', 'G13'],
  G08: ['G11', 'G12', 'G13'], G09: ['G11', 'G12', 'G13'], G10: ['G11', 'G12', 'G13'], G11: ['G12', 'G13'], G12: ['G13'],
};
function retain(section, key, fallback) {
  const old = previous[section]?.find(row => row.key === key);
  if (old?.status === 'ACCEPTED' && !old.evidence?.length) throw new Error(`Accepted item lacks evidence: ${key}`);
  return { status: old?.status ?? fallback, evidence: old?.evidence ?? [], notes: old?.notes ?? '' };
}
const legacyEndpoints = inventory.endpoints.map(e => {
  const phaseId = apiPhase(e), key = `${e.method} ${e.route}`;
  const goRoutePresent = e.status === 'FOUNDATION_SUBSET_REQUIRES_PARITY';
  return { key, phaseId, controller: e.controller, handler: e.handler, source: e.source, goRoutePresent,
    behavior: e.controller === 'CourseController' ? 'PORT_WITH_EXISTING_PAUSE_GATES; DO_NOT_ACTIVATE' : e.handler === 'register' && e.controller === 'AuthController' ? 'PRESERVE_DISABLED_STUDENT_SELF_REGISTRATION' : 'PRESERVE_BUSINESS_RULES',
    verifyAgainAt: verifyAgain[phaseId] ?? ['G13'], ...retain('legacyEndpoints', key, goRoutePresent ? 'FOUNDATION_ONLY' : 'NOT_STARTED') };
});
const foundationModels = new Set(['User', 'RefreshSession', 'PermissionConfiguration', 'Notification']);
const designFile = path.join(root, 'docs/g00/data-model.json');
const modelDesign = fs.existsSync(designFile) ? JSON.parse(fs.readFileSync(designFile, 'utf8')) : null;
const legacyModels = inventory.models.map(name => ({ key: name, phaseId: modelOwners.get(name),
  firstNeededAt: ['StudentResourceProgress', 'StudentLessonCompletion'].includes(name) ? 'G04' : modelOwners.get(name),
  targetStrategy: modelDesign?.models.find(m => m.model === name)?.strategy ?? 'DESIGN_RELATIONAL_MAPPING; NOT_REQUIRED_ONE_TABLE_PER_LEGACY_MODEL',
  ...(modelDesign ? {
    targetModule: modelDesign.models.find(m => m.model === name)?.module,
    designEvidence: ['docs/g00/data-model.json', 'docs/g00/MODEL_MATRIX.md'],
  } : {}),
  verifyAgainAt: verifyAgain[modelOwners.get(name)] ?? ['G13'],
  ...retain('legacyModels', name, foundationModels.has(name) ? 'FOUNDATION_ONLY' : 'NOT_STARTED') }));
const walk = dir => fs.readdirSync(dir, { withFileTypes: true }).flatMap(entry => entry.isDirectory() ? walk(path.join(dir, entry.name)) : [path.join(dir, entry.name)]);
const frontend = path.resolve(root, '../estude-frontend');
const frontendPages = walk(path.join(frontend, 'app')).filter(file => file.endsWith('/page.tsx')).sort().map(file => {
  const source = path.relative(frontend, file), route = '/' + source.slice(4, -9), phaseId = pagePhase(route);
  return { key: route, phaseId, source, strategy: ['/', '/about', '/help'].includes(route) ? 'RETAIN_FRONTEND_ONLY; VERIFY_LINKS_AND_TENANCY' : 'KEEP_UI; BIND_TO_GO_AND_VERIFY',
    verifyAgainAt: verifyAgain[phaseId] ?? [], ...retain('frontendPages', route, 'NOT_STARTED') };
});
// SaaS admin is a separate deployable, not one of the legacy school pages.
const adminRoot = path.resolve(root, '../estude-saas-admin');
const saasAdminPages = fs.existsSync(path.join(adminRoot, 'app')) ? walk(path.join(adminRoot, 'app')).filter(file => file.endsWith('/page.tsx')).sort().map(file => {
  const route = '/' + path.relative(path.join(adminRoot, 'app'), file).slice(0, -9);
  const state = retain('saasAdminPages', route, 'NOT_STARTED');
  return { key: route, phaseId: 'G12', source: path.relative(root, file), application: 'estude-saas-admin', strategy: 'INDEPENDENT_ADMIN_APP; SAME_ORIGIN_GO_CONTROL_PROXY', verifyAgainAt: ['G13'], ...state };
}) : [];
const backgroundJobs = [
  ['identity.session-cleanup', 'G02', 'src/modules/auth/application/services/session-cleanup.service.ts', 'startup + configurable interval', 'maintenance', 'expire sessions, retired tokens, OTP; bounded batches; tenant lifecycle'],
  ['assessment.attempt-expiration', 'G07', 'src/modules/assessment/application/services/assessment.service.ts', 'current 30s sweep + authoritative deadline checks on request', 'critical', 'idempotent finalize; row lock; grade snapshot; catch-up after downtime'],
  ['assessment.class-analysis', 'G10', 'src/modules/assessment/application/services/exam-class-analysis.service.ts', 'current 3s polling + user requests', 'ai', 'input version, quota, lease fencing, cancellation; no DB tx held across AI call'],
  ['learning.subject-support-cache', 'G11', 'src/modules/assessment/application/services/subject-support.service.ts', 'interval refresh + invalidation', 'reports', 'invalidate by source version; stale result cannot replace fresh result'],
  ['learning.review-reminder', 'G11', 'src/modules/assessment/application/services/study-review-reminder.service.ts', '18:00 Asia/Ho_Chi_Minh each day', 'notifications', 'dedupe tenant/student/local date; pause/unlink/withdrawal checks'],
  ['study-coach.material-processing', 'G10', 'src/modules/study-coach/application/services/study-coach-worker.service.ts', 'enqueue after upload confirmation/request', 'ai', 'source fingerprint, hash/model/schema version, fencing and atomic bundle'],
].map(([key, phaseId, source, trigger, queue, acceptance]) => ({ key, phaseId, source, trigger, queue, acceptance, ...retain('backgroundJobs', key, 'NOT_STARTED') }));
const newSaaSItems = [
  ['platform.lifecycle', 'G01', 'tenant registry/domain/provision/suspend/resume/delete policy; operator audit; migration version and rollback'],
  ['platform.identity', 'G01', 'separate platform administrator credentials, audience, sessions and permissions'],
  ['platform.entitlements', 'G01', 'plan/subscription state, entitlement checks, atomic reserve/capture/release for quotas'],
  ['platform.storage-mail', 'G01', 'private tenant-prefixed storage; SMTP adapter and template/version contracts'],
  ['platform.queue-operations', 'G01', 'dispatcher/inbox, scheduling ownership, retries/DLQ/replay/reconciliation and alerts'],
  ['platform.api-contract', 'G00', 'OpenAPI/error/pagination/UUID contracts and fixture scenarios'],
  ['platform.admin-ui', 'G12', 'tenant onboarding/admin assignment, branding, plan/usage and job operations screens'],
  ['platform.release-operations', 'G13', 'TLS/secrets/proxy, backup/restore, per-tenant migration rollout, SLO/load/rollback acceptance'],
].map(([key, phaseId, acceptance]) => ({ key, phaseId, acceptance, ...retain('newSaaSItems', key, 'NOT_STARTED') }));
const plan = fs.readFileSync(path.join(root, 'docs/MIGRATION_PLAN.md'), 'utf8');
const planningWorkItems = [...plan.matchAll(/^- \*\*(G\d{2}\.\d+)[^*]*\*\*[^\n]*/gm)].map(match => {
  const key = match[1];
  const fallback = ['G00.1', 'G00.2'].includes(key) ? 'IN_PROGRESS' : ['G01.1', 'G01.2', 'G01.3', 'G02.4'].includes(key) ? 'FOUNDATION_ONLY' : 'NOT_STARTED';
  return { key, phaseId: key.split('.')[0], description: match[0].replace(/^- /, '').replaceAll('**', ''), ...retain('planningWorkItems', key, fallback) };
});
if (planningWorkItems.length === 0) throw new Error('No work packages found in MIGRATION_PLAN.md');
const allSections = { legacyEndpoints, legacyModels, frontendPages, saasAdminPages, backgroundJobs, newSaaSItems, planningWorkItems };
for (const [name, rows] of Object.entries(allSections)) {
  if (new Set(rows.map(row => row.key)).size !== rows.length) throw new Error(`Duplicate planning key in ${name}`);
  if (rows.some(row => !phaseIds.has(row.phaseId))) throw new Error(`Invalid phase in ${name}`);
}
const scope = { schemaVersion: 1, baselineDate: '2026-10-15',
  sourceInventorySHA256: crypto.createHash('sha256').update(fs.readFileSync(inventoryFile)).digest('hex'),
  decisions: { tenantUnit: 'school_or_training_center', database: 'one_postgresql_database_separate_schema_per_tenant', data: 'fresh_start_no_mongodb_import', frontend: 'retain_nextjs_ui', backend: 'all_authoritative_business_logic_in_go', courseOffering: 'carry_forward_paused_state_no_automatic_activation' },
  statusPolicy: 'Only ACCEPTED with recorded evidence counts as business parity; route/model presence alone is insufficient.', phases, ...allSections };
fs.writeFileSync(target, JSON.stringify(scope, null, 2) + '\n');
const summary = ['# Độ bao phủ kế hoạch chuyển đổi', '',
  `Kế hoạch có **${phases.length} giai đoạn, ${planningWorkItems.length} work package**; đã gán **${legacyEndpoints.length} endpoint, ${legacyModels.length} model, ${frontendPages.length} trang Next.js và ${backgroundJobs.length} luồng nền cũ** vào giai đoạn.`, '',
  `Số lượng dưới đây là phạm vi được lên kế hoạch, không phải khối lượng đã chuyển xong. Phần nền có ${legacyEndpoints.filter(e => e.goRoutePresent).length} route trùng path; số endpoint đã ACCEPTED về toàn bộ nghiệp vụ: ${legacyEndpoints.filter(e => e.status === 'ACCEPTED').length}.`, '',
  '| Giai đoạn | Trạng thái | Nội dung | Work packages | API cũ | Model cũ | Trang hiện có | Luồng nền cũ |', '|---|---|---|---:|---:|---:|---:|---:|',
  ...phases.map(p => `| ${p.id} | ${p.status} | ${p.name} | ${planningWorkItems.filter(r => r.phaseId === p.id).length} | ${legacyEndpoints.filter(r => r.phaseId === p.id).length} | ${legacyModels.filter(r => r.phaseId === p.id).length} | ${frontendPages.filter(r => r.phaseId === p.id).length} | ${backgroundJobs.filter(r => r.phaseId === p.id).length} |`), '',
  `SaaS admin là project riêng estude-saas-admin, có ${saasAdminPages.length} page routes theo dõi trong saasAdminPages; không gộp vào số trang FE trường học.`, '',
  'Registry, SaaS admin, plans/quotas, storage/email adapters và vận hành mới được theo dõi thêm trong `newSaaSItems`; chúng không nằm trong 339 endpoint cũ.', '',
  'CourseOffering: đủ 15 endpoint được giao G03 để không mất dấu phạm vi. Triển khai bảo toàn trạng thái tạm dừng và gate hiện có; không tự mở/cutover CourseOffering.', '',
  'Xem [kế hoạch](MIGRATION_PLAN.md) và [sổ theo dõi chi tiết](MIGRATION_SCOPE.json). Các trường `verifyAgainAt` ghi giai đoạn phải chạy lại kiểm chứng liên module.', '',
  'Tái tạo: chạy `node scripts/inventory-legacy.cjs` rồi `node scripts/plan-migration.cjs`. Script giữ `status`, `evidence`, `notes` theo stable key; thay đổi phân giai đoạn phải rà soát lại bằng chứng cũ.', '',
].join('\n');
fs.writeFileSync(path.join(root, 'docs/MIGRATION_COVERAGE.md'), summary);
console.log(JSON.stringify({ phases: phases.length, workPackages: planningWorkItems.length, endpoints: legacyEndpoints.length, models: legacyModels.length, pages: frontendPages.length, saasAdminPages: saasAdminPages.length, backgroundJobs: backgroundJobs.length, newSaaSItems: newSaaSItems.length, acceptedEndpoints: legacyEndpoints.filter(e => e.status === 'ACCEPTED').length }));

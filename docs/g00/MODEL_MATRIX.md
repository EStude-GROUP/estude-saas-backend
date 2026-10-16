# Sở hữu và ánh xạ đủ 92 model

| Model | Module | Table / normalization | Phase | Scalar fields | FK / typed references |
|---|---|---|---|---:|---|
| User | identity | users | G02 | 31 | updatedById→User |
| ParentStudentLink | academic | parent_student_links | G03 | 15 | parentId→User; studentId→User; createdById→User; approvedById→User; revokedById→User; rejectedById→User |
| ParentStudentLinkAudit | academic | parent_student_link_audits | G03 | 8 | linkId→ParentStudentLink; parentId→User; studentId→User; actorId→User |
| SystemParentLinkSettings | academic | system_parent_link_settings | G03 | 6 | updatedById→User |
| PermissionConfiguration | identity | policy_state, permission_groups, group_permissions, user_permission_assignments, user_permission_groups, permission_policy_audits | G02 | 4 |  |
| SystemAccountSettings | identity | system_account_settings | G02 | 8 | updatedById→User |
| RefreshSession | identity | refresh_sessions | G02 | 9 | userId→User |
| AcademicCalendarState | engagement | academic_calendar_state | G09 | 2 |  |
| Question | questions | questions | G06 | 33 | teacherId→User; folderId→QuestionFolder; ownerStudentId→User; subjectId→Subject; topicId→Topic; generatedQuestionId→GeneratedQuestion; sourceMaterialId→LearningMaterial; conceptIds→KnowledgeConcept; generationJobId→AiGenerationJob |
| QuestionFolder | questions | question_folders | G06 | 8 | teacherId→User; parentId→QuestionFolder |
| GeneratedQuestion | questions | generated_questions | G10 | 20 | teacherId→User; materialId→LearningMaterial; subjectId→Subject; topicId→Topic |
| AiQuestionDraft | questions | ai_question_drafts | G10 | 4 | teacherId→User |
| SystemAiQuestionSettings | questions | system_ai_question_settings | G10 | 7 | updatedById→User |
| TeacherAiQuestionSettings | questions | teacher_ai_question_settings | G10 | 6 | teacherId→User |
| TeacherSettings | exams | teacher_settings | G07 | 5 | teacherId→User |
| Exam | exams | exams | G07 | 38 | makeupOfExamId→Exam; courseOfferingId→CourseOffering; teacherId→User; ownerStudentId→User; sourceMaterialId→LearningMaterial; subjectId→Subject; classId→SchoolClass; lessonId→Lesson; termId→Term; resultPublishedBy→User |
| ExamRecipient | exams | exam_recipients | G07 | 7 | examId→Exam; studentId→User; enrollmentId→ClassStudentEnrollment |
| AttendanceSession | engagement | attendance_sessions | G09 | 19 | courseOfferingId→CourseOffering; classId→SchoolClass; subjectId→Subject; termId→Term; createdBy→User; finalizedBy→User |
| AttendanceSessionRecipient | engagement | attendance_session_recipients | G09 | 7 | sessionId→AttendanceSession; studentId→User; enrollmentId→ClassStudentEnrollment |
| AttendanceRecord | engagement | attendance_records | G09 | 14 | sessionId→AttendanceSession; classId→SchoolClass; subjectId→Subject; teacherId→User; studentId→User; markedBy→User; updatedBy→User |
| AttendanceAudit | engagement | attendance_audits | G09 | 11 | sessionId→AttendanceSession; studentId→User; actorId→User |
| Notification | engagement | notifications | G09 | 13 | senderId→User; classId→SchoolClass; subjectId→Subject; examId→Exam; studentId→User |
| NotificationRecipient | engagement | notification_recipients | G09 | 5 | notificationId→Notification; userId→User |
| ExamAttempt | exams | exam_attempts | G07 | 24 | examId→Exam; studentId→User; finalizedBy→User |
| ExamClassAnalysis | studycoach | exam_class_analyses | G10 | 16 | id→Exam; teacherId→User |
| SubjectSupportReportCache | learning | subject_support_report_caches | G11 | 14 | anchorExamId→Exam; teacherId→User; classId→SchoolClass; subjectId→Subject |
| ExamStudentTeacherReview | exams | exam_student_teacher_reviews | G11 | 10 | examId→Exam; studentId→User; teacherId→User |
| StudyAnalysis | learning | study_analyses | G11 | 24 | attemptId→ExamAttempt; examId→Exam; studentId→User; classId→SchoolClass; subjectId→Subject; documentId→LearningMaterial |
| StudyPracticeSet | learning | study_practice_sets | G11 | 13 | analysisId→StudyAnalysis; studentId→User; activeAttemptId→StudyPracticeAttempt |
| LearningObjective | learning | learning_objectives | G11 | 9 | classId→SchoolClass; subjectId→Subject; topicId→Topic |
| StudyPracticeAttempt | learning | study_practice_attempts | G11 | 20 | practiceSetId→StudyPracticeSet; studentId→User |
| StudyMaterialView | learning | study_material_views | G11 | 10 | analysisId→StudyAnalysis; studentId→User; materialId→LearningMaterial |
| AssessmentEvidence | learning | assessment_evidence | G11 | 25 | studentId→User; classId→SchoolClass; subjectId→Subject; objectiveId→LearningObjective; examId→Exam; sourceAttemptId→POLYMORPHIC; practiceSetId→StudyPracticeSet |
| BaselineSelection | learning | baseline_selections | G11 | 8 | studentId→User; objectiveId→LearningObjective; evidenceId→AssessmentEvidence; teacherId→User |
| BaselineSelectionHistory | learning | baseline_selection_history | G11 | 7 | selectionId→BaselineSelection; evidenceId→AssessmentEvidence; teacherId→User |
| StudyAiFeedback | learning | study_ai_feedback | G11 | 7 | analysisId→StudyAnalysis; reporterId→User |
| StudyAiReview | learning | study_ai_reviews | G11 | 10 | analysisId→StudyAnalysis; teacherId→User |
| StudyAiReviewHistory | learning | study_ai_review_history | G11 | 9 | reviewId→StudyAiReview; teacherId→User |
| LearningPlan | learning | learning_plans | G11 | 19 | cohortId→LOGICAL_GROUP; examId→Exam; studentId→User; teacherId→User; classId→SchoolClass; subjectId→Subject; objectiveId→LearningObjective; baselineEvidenceId→AssessmentEvidence |
| LearningReassessment | learning | learning_reassessments | G11 | 21 | planId→LearningPlan; examId→Exam; teacherId→User; evidenceId→AssessmentEvidence |
| LearningReassessmentHistory | learning | learning_reassessment_history | G11 | 7 | reassessmentId→LearningReassessment; teacherId→User |
| LearningPlanHistory | learning | learning_plan_history | G11 | 7 | planId→LearningPlan; teacherId→User |
| LearningTask | learning | learning_tasks | G11 | 14 | planId→LearningPlan; materialId→LearningMaterial; practiceSetId→StudyPracticeSet |
| LearningTaskHistory | learning | learning_task_history | G11 | 7 | taskId→LearningTask; teacherId→User |
| TaskProgress | learning | task_progress | G11 | 11 | taskId→LearningTask; planId→LearningPlan; studentId→User; practiceSetId→StudyPracticeSet; sourceAttemptId→POLYMORPHIC |
| LearningSupportRequest | learning | learning_support_requests | G11 | 11 | planId→LearningPlan; taskId→LearningTask; studentId→User; teacherId→User |
| LearningSupportMessage | learning | learning_support_messages | G11 | 6 | requestId→LearningSupportRequest; authorId→User |
| AcademicYear | academic | academic_years | G03 | 10 |  |
| Term | academic | terms | G03 | 13 | academicYearId→AcademicYear |
| Gradebook | gradebook | gradebooks | G05 | 14 | courseOfferingId→CourseOffering; classId→SchoolClass; subjectId→Subject; termId→Term; updatedById→User |
| GradeItem | gradebook | grade_items | G05 | 21 | courseOfferingId→CourseOffering; gradebookId→Gradebook; classId→SchoolClass; subjectId→Subject; academicYearId→AcademicYear; termId→Term; sourceId→POLYMORPHIC; createdById→User |
| GradeSlotMapping | gradebook | grade_slot_mappings | G08 | 6 | gradebookId→Gradebook; gradeItemId→GradeItem; mappedById→User |
| GradebookStudentComment | gradebook | gradebook_student_comments | G08 | 7 | gradebookId→Gradebook; studentId→User; updatedById→User |
| StudentGrade | gradebook | student_grades | G05 | 22 | gradeItemId→GradeItem; studentId→User; sourceAttemptId→POLYMORPHIC; gradedById→User; publishedSourceAttemptId→POLYMORPHIC; publishedById→User |
| StudentGradeRecord | gradebook | student_grade_records | G08 | 8 | gradebookId→Gradebook; studentId→User; updatedById→User |
| GradeRecordAudit | gradebook | grade_record_audits | G05 | 17 | gradebookId→Gradebook; assignmentId→Assignment; submissionId→Submission; gradeItemId→GradeItem; studentGradeId→StudentGrade; examId→Exam; examAttemptId→ExamAttempt; studentId→User; actorId→User |
| Subject | academic | subjects | G03 | 11 | createdById→User |
| GradeComponent | academic | grade_components | G03 | 12 | subjectId→Subject |
| SchoolClass | academic | school_classes | G03 | 10 | academicYearId→AcademicYear |
| ClassTeacherAssignment | academic | class_teacher_assignments | G03 | 7 | classId→SchoolClass; teacherId→User |
| ClassStudentEnrollment | academic | class_student_enrollments | G03 | 7 | classId→SchoolClass; studentId→User |
| ClassChatMessage | engagement | class_chat_messages | G09 | 7 | classId→SchoolClass; senderId→User |
| ClassChatAttachment | engagement | class_chat_attachments | G09 | 7 | messageId→ClassChatMessage |
| SubjectTeacherAssignment | academic | subject_teacher_assignments | G03 | 9 | classId→SchoolClass; subjectId→Subject; teacherId→User |
| CourseOffering | academic | course_offerings | G03 | 16 | academicYearId→AcademicYear; termId→Term; primaryClassId→SchoolClass; subjectId→Subject; createdById→User |
| CourseTeacherAssignment | academic | course_teacher_assignments | G03 | 9 | courseOfferingId→CourseOffering; teacherId→User; assignedById→User; endedById→User |
| CourseEnrollment | academic | course_enrollments | G03 | 10 | courseOfferingId→CourseOffering; studentId→User; sourceClassEnrollmentId→ClassStudentEnrollment; assignedById→User; withdrawnById→User |
| CourseOfferingAudit | academic | course_offering_audits | G03 | 8 | courseOfferingId→CourseOffering; actorId→User |
| Topic | content | topics | G04 | 8 | subjectId→Subject |
| ClassTopic | content | class_topics | G04 | 17 | courseOfferingId→CourseOffering; classId→SchoolClass; subjectId→Subject; teacherId→User |
| Lesson | content | lessons | G04 | 17 | topicId→ClassTopic; createdBy→User |
| Assignment | assignments | lms_assignments | G05 | 27 | courseOfferingId→CourseOffering; lessonId→Lesson; termId→Term; createdBy→User |
| AssignmentRecipient | assignments | assignment_recipients | G05 | 13 | assignmentId→Assignment; studentId→User; enrollmentId→ClassStudentEnrollment; excusedBy→User |
| Submission | assignments | assignment_submissions | G05 | 23 | assignmentId→Assignment; studentId→User; gradedBy→User; returnedBy→User |
| SubmissionFile | assignments | submission_files | G05 | 14 | assignmentId→Assignment; studentId→User; submissionId→Submission |
| LessonResource | content | lesson_resources | G04 | 17 | lessonId→Lesson; materialId→LearningMaterial; createdBy→User |
| StudentResourceProgress | progress | student_resource_progress | G08 | 6 | studentId→User; resourceId→LessonResource |
| StudentLessonCompletion | progress | student_lesson_completions | G08 | 6 | studentId→User; lessonId→Lesson |
| LearningMaterial | content | learning_materials | G04 | 22 | topicId→ClassTopic; teacherId→User; ownerId→User; subjectId→Subject |
| LearningMaterialChunk | studycoach | learning_material_chunks | G04 | 10 | learningMaterialId→LearningMaterial; teacherId→User |
| LearningMaterialAssignment | content | learning_material_assignments | G04 | 4 | materialId→LearningMaterial; topicId→ClassTopic |
| KnowledgeMap | studycoach | knowledge_maps | G10 | 10 | documentId→LearningMaterial; generationJobId→AiGenerationJob |
| KnowledgeTopic | studycoach | knowledge_topics | G10 | 14 | knowledgeMapId→KnowledgeMap; documentId→LearningMaterial; generationJobId→AiGenerationJob; canonicalTopicId→Topic; parentTopicId→KnowledgeTopic |
| KnowledgeConcept | studycoach | knowledge_concepts | G10 | 13 | topicId→KnowledgeTopic; documentId→LearningMaterial; generationJobId→AiGenerationJob |
| KnowledgeConceptRelation | studycoach | knowledge_concept_relations | G10 | 10 | documentId→LearningMaterial; generationJobId→AiGenerationJob; fromConceptId→KnowledgeConcept; toConceptId→KnowledgeConcept |
| Flashcard | studycoach | flashcards | G10 | 12 | documentId→LearningMaterial; conceptId→KnowledgeConcept; generationJobId→AiGenerationJob |
| LearningEvent | studycoach | learning_events | G10 | 15 | studentId→User; conceptId→KnowledgeConcept; documentId→LearningMaterial; flashcardId→Flashcard; examId→Exam; attemptId→ExamAttempt; recommendationId→Recommendation |
| ConceptMastery | studycoach | concept_masteries | G10 | 19 | studentId→User; conceptId→KnowledgeConcept |
| ReviewSchedule | studycoach | review_schedules | G10 | 12 | studentId→User; flashcardId→Flashcard |
| Recommendation | studycoach | recommendations | G10 | 15 | studentId→User; documentId→LearningMaterial; conceptId→KnowledgeConcept; targetId→POLYMORPHIC; sourceAnalysisId→StudyAnalysis |
| AiGenerationJob | studycoach | ai_generation_jobs | G10 | 30 | documentId→LearningMaterial; ownerStudentId→User |
| AuthOtpChallenge | identity | auth_otp_challenges | G02 | 13 | userId→User |

Chi tiết từng field, null/default/type/enum và index trong `data-model.json`. `schema.target.sql` là thiết kế để kiểm chứng trên DB tạm, chưa phải migration triển khai.

import { Module } from '@nestjs/common';
import { PrismaModule } from '../../database/prisma.module';
import { AcademicDataModule } from '../academic-data/academic-data.module';
import { ExamAttemptsController } from './presentation/exam-attempts.controller';
import { ExamsController } from './presentation/exams.controller';
import { QuestionsController } from './presentation/questions.controller';
import { AiQuestionsController } from './presentation/ai-questions.controller';
import { DifficultySettingsController } from './presentation/difficulty-settings.controller';
import { TeacherSettingsController } from './presentation/teacher-settings.controller';
import { StudyAnalysisController } from './presentation/study-analysis.controller';
import { AssessmentService } from './application/services/assessment.service';
import { AiQuestionGenerationService } from './application/services/ai-question-generation.service';
import { GeminiQuestionService } from './application/services/gemini-question.service';
import { MaterialRagService } from './application/services/material-rag.service';
import { DifficultySettingsService } from './application/services/difficulty-settings.service';
import { TeacherSettingsService } from './application/services/teacher-settings.service';
import { StudyAnalysisService } from './application/services/study-analysis.service';
import { ClassReportAiService } from './application/services/class-report-ai.service';
import { ExamClassAnalysisService } from './application/services/exam-class-analysis.service';
import { SubjectSupportService } from './application/services/subject-support.service';
import { StudyPracticeAttemptService } from './application/services/study-practice-attempt.service';
import { StudyActivityService } from './application/services/study-activity.service';
import { StudyEvidenceService } from './application/services/study-evidence.service';
import { StudyAiReviewService } from './application/services/study-ai-review.service';
import { LearningPlanService } from './application/services/learning-plan.service';
import { LearningSupportRequestService } from './application/services/learning-support-request.service';
import { LearningImprovementService } from './application/services/learning-improvement.service';
import { StudyReviewReminderService } from './application/services/study-review-reminder.service';
import { LearningPlansController } from './presentation/learning-plans.controller';
import { AuthModule } from '../auth/auth.module';
import { EngagementModule } from '../engagement/engagement.module';

@Module({
  imports: [PrismaModule, AcademicDataModule, AuthModule, EngagementModule],
  controllers: [
    QuestionsController,
    ExamsController,
    ExamAttemptsController,
    AiQuestionsController,
    DifficultySettingsController,
    TeacherSettingsController,
    StudyAnalysisController,
    LearningPlansController,
  ],
  providers: [
    AssessmentService,
    AiQuestionGenerationService,
    GeminiQuestionService,
    MaterialRagService,
    DifficultySettingsService,
    TeacherSettingsService,
    StudyAnalysisService,
    ClassReportAiService,
    ExamClassAnalysisService,
    SubjectSupportService,
    StudyPracticeAttemptService,
    StudyActivityService,
    StudyEvidenceService,
    StudyAiReviewService,
    LearningPlanService,
    LearningSupportRequestService,
    LearningImprovementService,
    StudyReviewReminderService,
  ],
  exports: [GeminiQuestionService],
})
export class AssessmentModule {}

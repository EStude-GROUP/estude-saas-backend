import { Module } from '@nestjs/common';
import { PrismaModule } from '../../database/prisma.module';
import { AcademicDataModule } from '../academic-data/academic-data.module';
import { AssessmentModule } from '../assessment/assessment.module';
import { StudyCoachContentGenerator } from './domain/study-coach-processing';
import { AiGenerationJobService } from './application/services/ai-generation-job.service';
import { ContentHashService } from './application/services/content-hash.service';
import { DocumentChunkingService } from './application/services/document-chunking.service';
import {
  DocumentExtractionService,
  PdfDocumentExtractor,
} from './application/services/document-extraction.service';
import { DocumentNormalizationService } from './application/services/document-normalization.service';
import { StudyCoachBundlePersistenceService } from './application/services/study-coach-bundle-persistence.service';
import { StudyCoachGenerationService } from './application/services/study-coach-generation.service';
import { StudyCoachFlashcardService } from './application/services/study-coach-flashcard.service';
import { StudyCoachMaterialService } from './application/services/study-coach-material.service';
import { StudyCoachQuizService } from './application/services/study-coach-quiz.service';
import { StudyCoachOwnershipService } from './application/services/study-coach-ownership.service';
import { StudyCoachOutputValidator } from './application/services/study-coach-output-validator.service';
import { ConceptMasteryService } from './application/services/concept-mastery.service';
import { GeminiStudyCoachContentGenerator } from './infrastructure/gemini-study-coach-content-generator.service';
import { StudyCoachController } from './presentation/study-coach.controller';
import { LearningSummaryService } from './application/services/learning-summary.service';
import { LearningInsightService } from './application/services/learning-insight.service';
import { GeminiLearningInsightService } from './infrastructure/gemini-learning-insight.service';
import { StudyCoachReadService } from './application/services/study-coach-read.service';
import { StudyCoachCapabilityService } from './application/services/study-coach-capability.service';
import { StudyCoachWorkerService } from './application/services/study-coach-worker.service';

@Module({
  imports: [PrismaModule, AcademicDataModule, AssessmentModule],
  controllers: [StudyCoachController],
  providers: [
    LearningSummaryService,
    LearningInsightService,
    GeminiLearningInsightService,
    AiGenerationJobService,
    ConceptMasteryService,
    ContentHashService,
    DocumentChunkingService,
    DocumentExtractionService,
    DocumentNormalizationService,
    PdfDocumentExtractor,
    StudyCoachBundlePersistenceService,
    StudyCoachGenerationService,
    StudyCoachFlashcardService,
    StudyCoachMaterialService,
    StudyCoachQuizService,
    StudyCoachReadService,
    StudyCoachCapabilityService,
    StudyCoachOutputValidator,
    StudyCoachOwnershipService,
    StudyCoachWorkerService,
    { provide: StudyCoachContentGenerator, useClass: GeminiStudyCoachContentGenerator },
  ],
  exports: [
    AiGenerationJobService,
    ConceptMasteryService,
    StudyCoachGenerationService,
    StudyCoachFlashcardService,
    StudyCoachMaterialService,
    StudyCoachQuizService,
    StudyCoachReadService,
    StudyCoachOwnershipService,
  ],
})
export class StudyCoachModule {}

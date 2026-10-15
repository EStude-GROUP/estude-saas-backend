import { INestApplication } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { JwtService } from '@nestjs/jwt';
import { Test } from '@nestjs/testing';
import {
  AiGenerationJobKind,
  Difficulty,
  ExamKind,
  ExamStatus,
  KnowledgeConceptImportance,
  LearningMaterialPurpose,
  LearningMaterialStatus,
  Prisma,
  QuestionOrigin,
  QuestionType,
  StudyCoachContentStatus,
  StudyCoachProcessingStatus,
  UserRole,
  UserStatus,
} from '@prisma/client';
import argon2 from 'argon2';
import { randomBytes } from 'node:crypto';
import request from 'supertest';
import { AppModule } from '../../src/app.module';
import { PrismaService } from '../../src/database/prisma.service';
import { SessionCleanupService } from '../../src/modules/auth/application/services/session-cleanup.service';
import { GeminiLearningInsightService } from '../../src/modules/study-coach/infrastructure/gemini-learning-insight.service';
import { stagingEnvironment } from './staging-environment';

export const E2E_PASSWORD = 'Staging@12345';

export interface StagingIdentity {
  id: string;
  accountName: string;
  role: UserRole;
  accessToken: string;
  sessionId: string;
}

export interface StudyCoachFixture {
  studentA: StagingIdentity;
  studentB: StagingIdentity;
  teacher: StagingIdentity;
  admin: StagingIdentity;
  materialId: string;
  pendingMaterialId: string;
  incoherentMaterialId: string;
  mapId: string;
  topicId: string;
  conceptId: string;
  flashcardId: string;
  questionId: string;
  examId: string;
  generationJobId: string;
  subjectId: string;
}

export interface StagingHarness {
  app: INestApplication;
  prisma: PrismaService;
  fixture: StudyCoachFixture;
  close(): Promise<void>;
}

export interface StagingHarnessOptions {
  // Only the external AI provider may be replaced, and only for explicit failure-path tests.
  insightGeneratorOverride?: Pick<GeminiLearningInsightService, 'generate' | 'getProfile'>;
}

function objectId(): string {
  return randomBytes(12).toString('hex');
}

function marker(): string {
  return `${stagingEnvironment.runId}_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`;
}

function bearer(identity: StagingIdentity): string {
  return `Bearer ${identity.accessToken}`;
}

export const authorization = { bearer };

async function assertDatabasePrerequisites(prisma: PrismaService): Promise<void> {
  const hello = (await prisma.$runCommandRaw({ hello: 1 })) as Record<string, unknown>;
  if (
    typeof hello.setName !== 'string' ||
    typeof hello.logicalSessionTimeoutMinutes !== 'number' ||
    hello.isWritablePrimary !== true
  ) {
    throw new Error('Staging MongoDB is not a writable transaction-capable replica-set primary');
  }

  const requiredIndexes = [
    ['learning_events', 'learning_events_student_id_client_event_id_key'],
    ['concept_masteries', 'concept_masteries_student_id_concept_id_key'],
    ['review_schedules', 'review_schedules_student_id_flashcard_id_key'],
  ] as const;
  for (const [collection, expectedName] of requiredIndexes) {
    const response = (await prisma.$runCommandRaw({
      listIndexes: collection,
      cursor: { batchSize: 100 },
    })) as { cursor?: { firstBatch?: Array<{ name?: string }> } };
    if (!response.cursor?.firstBatch?.some(({ name }) => name === expectedName)) {
      throw new Error(`Required staging index is missing: ${collection}.${expectedName}`);
    }
  }
}

async function createIdentity(
  app: INestApplication,
  prisma: PrismaService,
  role: UserRole,
  suffix: string,
): Promise<StagingIdentity> {
  const id = objectId();
  const accountName = `sc-e2e-${suffix}-${Math.random().toString(36).slice(2, 8)}`;
  await prisma.user.create({
    data: {
      id,
      fullName: `${stagingEnvironment.runId} ${suffix}`,
      accountName,
      passwordHash: await argon2.hash(E2E_PASSWORD),
      role,
      status: UserStatus.ACTIVE,
      keyword: stagingEnvironment.runId,
      deletedAt: null,
    },
  });
  const portal = role.toLowerCase();
  const response = await request(app.getHttpServer())
    .post(`/api/v1/auth/${portal}/login`)
    .send({ accountName, password: E2E_PASSWORD })
    .expect(200);
  const accessToken = response.body?.data?.accessToken as unknown;
  if (typeof accessToken !== 'string') throw new Error('Staging login did not return an access token');
  const session = await prisma.refreshSession.findFirstOrThrow({
    where: { userId: id },
    orderBy: { createdAt: 'desc' },
  });
  return { id, accountName, role, accessToken, sessionId: session.id };
}

async function createFixture(
  app: INestApplication,
  prisma: PrismaService,
): Promise<StudyCoachFixture> {
  // Keep initial session creation sequential. A pristine Mongo database creates
  // refresh_sessions on the first login, and concurrent implicit collection
  // creation can abort otherwise unrelated authentication transactions.
  const studentA = await createIdentity(app, prisma, UserRole.STUDENT, 'student-a');
  const studentB = await createIdentity(app, prisma, UserRole.STUDENT, 'student-b');
  const teacher = await createIdentity(app, prisma, UserRole.TEACHER, 'teacher');
  const admin = await createIdentity(app, prisma, UserRole.ADMIN, 'admin');
  const runMarker = marker();
  const materialId = objectId();
  const pendingMaterialId = objectId();
  const incoherentMaterialId = objectId();
  const generationJobId = objectId();
  const mapId = objectId();
  const topicId = objectId();
  const conceptId = objectId();
  const flashcardId = objectId();
  const questionId = objectId();
  const examId = objectId();
  const subjectId = objectId();
  const contentHash = 'a'.repeat(64);
  const sourceReferences = [
    { documentId: materialId, pageNumber: 1, sourceText: 'Synthetic staging content.' },
  ] as unknown as Prisma.InputJsonValue;

  await prisma.subject.create({
    data: {
      id: subjectId,
      code: runMarker,
      name: `${runMarker} subject`,
      keyword: runMarker,
      isActive: true,
      deletedAt: null,
    },
  });
  await prisma.learningMaterial.createMany({
    data: [
      {
        id: materialId,
        ownerId: studentA.id,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        subjectId,
        originalName: `${runMarker}-ready.pdf`,
        s3Key: `study-coach/e2e/${runMarker}/ready.pdf`,
        mimeType: 'application/pdf',
        size: 128,
        status: LearningMaterialStatus.READY,
        processingStatus: StudyCoachProcessingStatus.COMPLETED,
        contentHash,
        pageCount: 1,
        contentVersion: 1,
        processedAt: new Date(),
        keyword: runMarker,
      },
      {
        id: pendingMaterialId,
        ownerId: studentA.id,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        subjectId,
        originalName: `${runMarker}-pending.pdf`,
        s3Key: `study-coach/e2e/${runMarker}/pending.pdf`,
        mimeType: 'application/pdf',
        size: 128,
        status: LearningMaterialStatus.READY,
        processingStatus: StudyCoachProcessingStatus.PENDING,
        contentVersion: 1,
        keyword: runMarker,
      },
      {
        id: incoherentMaterialId,
        ownerId: studentA.id,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        subjectId,
        originalName: `${runMarker}-incoherent.pdf`,
        s3Key: `study-coach/e2e/${runMarker}/incoherent.pdf`,
        mimeType: 'application/pdf',
        size: 128,
        status: LearningMaterialStatus.READY,
        processingStatus: StudyCoachProcessingStatus.COMPLETED,
        contentHash: 'b'.repeat(64),
        contentVersion: 1,
        processedAt: new Date(),
        keyword: runMarker,
      },
    ],
  });
  await prisma.aiGenerationJob.create({
    data: {
      id: generationJobId,
      kind: AiGenerationJobKind.CONTENT_BUNDLE,
      documentId: materialId,
      ownerStudentId: studentA.id,
      contentHash,
      contentVersion: 1,
      generationVersion: 1,
      promptVersion: 'STAGING_E2E',
      schemaVersion: '1',
      provider: 'synthetic',
      model: 'none',
      generationProfileHash: 'c'.repeat(64),
      status: StudyCoachProcessingStatus.COMPLETED,
      idempotencyKey: `${runMarker}:content`,
      completedAt: new Date(),
    },
  });
  await prisma.knowledgeMap.create({
    data: {
      id: mapId,
      documentId: materialId,
      version: 1,
      title: `${runMarker} map`,
      summary: 'Synthetic staging map.',
      contentHash,
      status: StudyCoachProcessingStatus.COMPLETED,
      generationJobId,
    },
  });
  await prisma.knowledgeTopic.create({
    data: {
      id: topicId,
      knowledgeMapId: mapId,
      documentId: materialId,
      generationJobId,
      version: 1,
      stableKey: `${runMarker}-topic`,
      name: 'Synthetic topic',
      summary: 'Synthetic topic for staging validation.',
      order: 0,
      sourceReferences,
    },
  });
  await prisma.knowledgeConcept.create({
    data: {
      id: conceptId,
      topicId,
      documentId: materialId,
      generationJobId,
      stableKey: `${runMarker}-concept`,
      name: 'Synthetic concept',
      definition: 'Synthetic definition.',
      importance: KnowledgeConceptImportance.CORE,
      sourceReferences,
      version: 1,
      status: StudyCoachContentStatus.ACTIVE,
    },
  });
  await prisma.flashcard.create({
    data: {
      id: flashcardId,
      documentId: materialId,
      conceptId,
      front: 'Synthetic front?',
      back: 'Synthetic back.',
      difficulty: Difficulty.EASY,
      generationJobId,
      sourceReferences,
      generationVersion: 1,
      status: StudyCoachContentStatus.ACTIVE,
    },
  });
  await prisma.question.create({
    data: {
      id: questionId,
      ownerStudentId: studentA.id,
      origin: QuestionOrigin.STUDY_COACH_AI,
      subjectId,
      subjectName: 'Synthetic subject',
      topicId,
      topicName: 'Synthetic topic',
      content: 'Select the correct synthetic option.',
      type: QuestionType.SINGLE_CHOICE,
      difficulty: Difficulty.EASY,
      options: [
        { id: 'correct', label: 'A', text: 'Correct' },
        { id: 'incorrect', label: 'B', text: 'Incorrect' },
      ],
      correctOptionIds: ['correct'],
      defaultPoints: 1,
      explanation: 'Synthetic explanation.',
      disabled: false,
      sourceMaterialId: materialId,
      sourceReferences,
      conceptIds: [conceptId],
      generationVersion: 1,
      generationJobId,
      keyword: runMarker,
    },
  });
  await prisma.exam.create({
    data: {
      id: examId,
      kind: ExamKind.STUDY_COACH,
      ownerStudentId: studentA.id,
      sourceMaterialId: materialId,
      title: `${runMarker} quiz`,
      subjectId,
      subjectName: 'Synthetic subject',
      topicName: 'Synthetic topic',
      description: 'Synthetic staging quiz.',
      keyword: runMarker,
      status: ExamStatus.DRAFT,
      published: false,
      questions: [{ questionId }],
      questionBankSize: 1,
      generationVersion: 1,
      totalPoints: 1,
      settings: {},
      deletedAt: null,
    },
  });

  return {
    studentA,
    studentB,
    teacher,
    admin,
    materialId,
    pendingMaterialId,
    incoherentMaterialId,
    mapId,
    topicId,
    conceptId,
    flashcardId,
    questionId,
    examId,
    generationJobId,
    subjectId,
  };
}

async function cleanupFixture(prisma: PrismaService, fixture: StudyCoachFixture): Promise<void> {
  const studentIds = [fixture.studentA.id, fixture.studentB.id];
  const userIds = [...studentIds, fixture.teacher.id, fixture.admin.id];
  const materialIds = [fixture.materialId, fixture.pendingMaterialId, fixture.incoherentMaterialId];

  await prisma.studyAnalysis.deleteMany({ where: { studentId: { in: studentIds } } });
  await prisma.recommendation.deleteMany({ where: { studentId: { in: studentIds } } });
  await prisma.learningEvent.deleteMany({ where: { studentId: { in: studentIds } } });
  await prisma.conceptMastery.deleteMany({ where: { studentId: { in: studentIds } } });
  await prisma.reviewSchedule.deleteMany({ where: { studentId: { in: studentIds } } });
  await prisma.examAttempt.deleteMany({ where: { studentId: { in: studentIds } } });
  await prisma.exam.deleteMany({ where: { sourceMaterialId: { in: materialIds } } });
  await prisma.question.deleteMany({ where: { sourceMaterialId: { in: materialIds } } });
  await prisma.flashcard.deleteMany({ where: { documentId: { in: materialIds } } });
  await prisma.knowledgeConceptRelation.deleteMany({
    where: { documentId: { in: materialIds } },
  });
  await prisma.knowledgeConcept.deleteMany({ where: { documentId: { in: materialIds } } });
  await prisma.knowledgeTopic.deleteMany({ where: { documentId: { in: materialIds } } });
  await prisma.knowledgeMap.deleteMany({ where: { documentId: { in: materialIds } } });
  await prisma.aiGenerationJob.deleteMany({ where: { documentId: { in: materialIds } } });
  await prisma.learningMaterial.deleteMany({ where: { id: { in: materialIds } } });
  await prisma.subject.deleteMany({ where: { id: fixture.subjectId } });
  await prisma.refreshSession.deleteMany({ where: { userId: { in: userIds } } });
  await prisma.user.deleteMany({ where: { id: { in: userIds } } });

  const residueCounts = await Promise.all([
    prisma.studyAnalysis.count({ where: { studentId: { in: studentIds } } }),
    prisma.recommendation.count({ where: { studentId: { in: studentIds } } }),
    prisma.learningEvent.count({ where: { studentId: { in: studentIds } } }),
    prisma.conceptMastery.count({ where: { studentId: { in: studentIds } } }),
    prisma.reviewSchedule.count({ where: { studentId: { in: studentIds } } }),
    prisma.examAttempt.count({ where: { studentId: { in: studentIds } } }),
    prisma.exam.count({ where: { sourceMaterialId: { in: materialIds } } }),
    prisma.question.count({ where: { sourceMaterialId: { in: materialIds } } }),
    prisma.flashcard.count({ where: { documentId: { in: materialIds } } }),
    prisma.knowledgeConceptRelation.count({ where: { documentId: { in: materialIds } } }),
    prisma.knowledgeConcept.count({ where: { documentId: { in: materialIds } } }),
    prisma.knowledgeTopic.count({ where: { documentId: { in: materialIds } } }),
    prisma.knowledgeMap.count({ where: { documentId: { in: materialIds } } }),
    prisma.aiGenerationJob.count({ where: { documentId: { in: materialIds } } }),
    prisma.learningMaterial.count({ where: { id: { in: materialIds } } }),
    prisma.refreshSession.count({ where: { userId: { in: userIds } } }),
    prisma.user.count({ where: { id: { in: userIds } } }),
    prisma.subject.count({ where: { id: fixture.subjectId } }),
  ]);
  if (residueCounts.some((count) => count !== 0)) {
    throw new Error(`Synthetic staging fixture cleanup is incomplete: ${residueCounts.join(',')}`);
  }
}

export async function createStagingHarness(
  options: StagingHarnessOptions = {},
): Promise<StagingHarness> {
  if (!stagingEnvironment.enabled) {
    throw new Error(`Staging mutation gate is closed: ${stagingEnvironment.blockers.join('; ')}`);
  }
  const builder = Test.createTestingModule({ imports: [AppModule] })
    // Session expiry cleanup is unrelated to Study Coach and must not touch shared staging fixtures.
    .overrideProvider(SessionCleanupService)
    .useValue({});
  if (options.insightGeneratorOverride) {
    builder
      .overrideProvider(GeminiLearningInsightService)
      .useValue(options.insightGeneratorOverride);
  }
  const module = await builder.compile();
  const app = module.createNestApplication();
  app.setGlobalPrefix('api/v1');
  await app.init();
  const prisma = app.get(PrismaService);
  await assertDatabasePrerequisites(prisma);
  const fixture = await createFixture(app, prisma);
  return {
    app,
    prisma,
    fixture,
    async close(): Promise<void> {
      await cleanupFixture(prisma, fixture);
      await app.close();
    },
  };
}

export async function expiredAccessToken(
  harness: StagingHarness,
  identity: StagingIdentity,
): Promise<string> {
  const jwt = harness.app.get(JwtService);
  const config = harness.app.get(ConfigService);
  return jwt.signAsync(
    {
      sub: identity.id,
      sessionId: identity.sessionId,
      accountName: identity.accountName,
      role: identity.role,
      tokenType: 'access',
    },
    {
      secret: config.getOrThrow<string>('jwt.accessSecret'),
      algorithm: 'HS256',
      issuer: config.getOrThrow<string>('jwt.issuer'),
      audience: config.getOrThrow<string>('jwt.audience'),
      expiresIn: -1,
    },
  );
}

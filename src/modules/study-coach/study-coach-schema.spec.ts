import { readFileSync } from 'node:fs';
import { join } from 'node:path';

describe('Study Coach Prisma schema contract', () => {
  const schema = readFileSync(join(process.cwd(), 'prisma', 'schema.prisma'), 'utf8');
  it('extends canonical StudyAnalysis with nullable legacy context and scoped insight metadata', () => {
    const analysis = schema.split('model StudyAnalysis {')[1].split('\n}')[0];
    expect(analysis).toMatch(/attemptId\s+String\?\s+@map/);
    expect(analysis).not.toMatch(/attemptId[^\n]*@unique/);
    expect(analysis).toMatch(/examId\s+String\?/);
    expect(analysis).toMatch(/classId\s+String\?/);
    expect(analysis).toMatch(/subjectId\s+String\?/);
    expect(analysis).toContain('schemaVersion');
    expect(analysis).toContain('language');
    expect(schema).not.toMatch(/model (LearningInsight|AIInsight|StudentInsight|StudyCoachInsight) \{/);
  });

  it.each([
    'KnowledgeMap',
    'KnowledgeTopic',
    'KnowledgeConcept',
    'KnowledgeConceptRelation',
    'Flashcard',
    'LearningEvent',
    'ConceptMastery',
    'ReviewSchedule',
    'Recommendation',
    'AiGenerationJob',
  ])('contains the %s model', (model) => {
    expect(schema).toContain(`model ${model} {`);
  });

  it('enforces mastery, schedule, map, concept, event and job idempotency keys', () => {
    expect(schema).toContain('@@unique([studentId, conceptId])');
    expect(schema).toContain('@@unique([studentId, flashcardId])');
    expect(schema).toContain('@@unique([documentId, version])');
    expect(schema).toContain('@@unique([documentId, stableKey, version])');
    expect(schema).toContain('@@unique([studentId, clientEventId])');
    expect(schema).toMatch(/idempotencyKey\s+String\s+@unique/);
  });

  it('extends shared entities instead of creating duplicate document, quiz, attempt or answer models', () => {
    expect(schema).not.toMatch(/model (Document|Quiz|QuizAttempt|Answer|LearningInsight) \{/);
    expect(schema).toMatch(/model LearningMaterial \{[\s\S]*purpose\s+LearningMaterialPurpose\?/);
    expect(schema).toMatch(/model Exam \{[\s\S]*kind\s+ExamKind\?/);
    expect(schema).toMatch(/model Question \{[\s\S]*origin\s+QuestionOrigin\?/);
    expect(schema).toMatch(/model ExamAttempt \{[\s\S]*questionSnapshot\s+Json\?/);
  });

  it('persists Prompt 03 generation trace and provider metadata', () => {
    expect(schema).toMatch(/model KnowledgeTopic \{[\s\S]*stableKey\s+String/);
    expect(schema).toMatch(/model Question \{[\s\S]*generationJobId\s+String\?/);
    expect(schema).toMatch(/model AiGenerationJob \{[\s\S]*ownerStudentId\s+String\?/);
    expect(schema).toMatch(/model AiGenerationJob \{[\s\S]*schemaVersion\s+String/);
    expect(schema).toMatch(/model AiGenerationJob \{[\s\S]*generationVersion\s+Int/);
  });

  it('extends LearningEvent for quiz lifecycle without adding quiz persistence models', () => {
    expect(schema).toMatch(/enum LearningEventType \{[\s\S]*QUIZ_STARTED[\s\S]*QUESTION_ANSWERED[\s\S]*QUIZ_SUBMITTED/);
    expect(schema).toMatch(/model LearningEvent \{[\s\S]*masteryProcessedAt\s+DateTime\?/);
    expect(schema).toMatch(/model LearningEvent \{[\s\S]*masteryAlgorithmVersion\s+Int\?/);
    expect(schema).toMatch(/model ConceptMastery \{[\s\S]*policyVersion\s+Int/);
    expect(schema).not.toMatch(/model (StudyQuiz|StudyQuestion|QuizQuestion|QuizAnswer) \{/);
  });
});

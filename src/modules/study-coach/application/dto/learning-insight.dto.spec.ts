import 'reflect-metadata';
import { plainToInstance } from 'class-transformer';
import { validate } from 'class-validator';
import { insightDocumentId } from '../../learning-insight-test.fixture';
import { LearningInsightQueryDto } from './learning-insight.dto';

describe('Learning insight request contract', () => {
  it('defaults to Vietnamese student scope and falls back for unsupported languages', async () => {
    expect(new LearningInsightQueryDto()).toMatchObject({ scope: 'STUDENT', language: 'vi' });
    const dto = plainToInstance(LearningInsightQueryDto, { language: 'fr' });
    expect(dto.language).toBe('vi');
    expect(await validate(dto)).toHaveLength(0);
  });
  it('requires a canonical document ID for DOCUMENT scope', async () => {
    expect(
      await validate(plainToInstance(LearningInsightQueryDto, { scope: 'DOCUMENT' })),
    ).not.toHaveLength(0);
    expect(
      await validate(
        plainToInstance(LearningInsightQueryDto, {
          scope: 'DOCUMENT',
          documentId: insightDocumentId,
          language: 'en',
        }),
      ),
    ).toHaveLength(0);
  });
  it('rejects client studentId, mastery and unknown fields with the global validation settings', async () => {
    const dto = plainToInstance(LearningInsightQueryDto, { studentId: 'other', masteryScore: 1 });
    const errors = await validate(dto, { whitelist: true, forbidNonWhitelisted: true });
    expect(errors.map((e) => e.property)).toEqual(
      expect.arrayContaining(['studentId', 'masteryScore']),
    );
  });
});

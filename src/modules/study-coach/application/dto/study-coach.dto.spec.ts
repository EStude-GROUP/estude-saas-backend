import 'reflect-metadata';
import { plainToInstance } from 'class-transformer';
import { validate } from 'class-validator';
import { QuestionOrigin } from '@prisma/client';
import {
  CompleteFlashcardSessionDto,
  FlashcardReviewFoundationDto,
  ListConceptMasteryDto,
  SubmitStudyCoachQuizAnswerDto,
  StudyCoachFlashcardQueueDto,
  StudyCoachQuestionMetadataDto,
  StudyCoachQuizConfigurationDto,
} from './study-coach.dto';
import { ConceptMasteryState } from '../../domain/study-coach-mastery';

describe('Study Coach DTO foundation', () => {
  it('validates mastery filters against canonical IDs and policy states', async () => {
    const valid = plainToInstance(ListConceptMasteryDto, {
      documentId: '507f1f77bcf86cd799439012',
      state: ConceptMasteryState.NEEDS_SUPPORT,
    });
    expect(await validate(valid)).toHaveLength(0);
    const invalid = plainToInstance(ListConceptMasteryDto, {
      documentId: 'not-an-object-id',
      state: 'WEAK',
      studentId: '507f1f77bcf86cd799439099',
    });
    expect(await validate(invalid, { whitelist: true, forbidNonWhitelisted: true })).not.toHaveLength(0);
  });
  it('rejects the removed client-controlled question count', async () => {
    const dto = plainToInstance(StudyCoachQuizConfigurationDto, {
      questionCount: 20,
      clientEventId: 'start-invalid',
    });
    expect(await validate(dto, { whitelist: true, forbidNonWhitelisted: true })).not.toHaveLength(0);
  });

  it('lets the backend choose all available questions up to the server maximum', async () => {
    const dto = plainToInstance(StudyCoachQuizConfigurationDto, { clientEventId: 'start-auto' });
    expect(await validate(dto)).toHaveLength(0);
  });

  it('validates answer index shape without coercing strings', async () => {
    const base = {
      questionId: '507f1f77bcf86cd799439012',
      clientEventId: 'answer-1',
    };
    await expect(
      validate(
        plainToInstance(SubmitStudyCoachQuizAnswerDto, {
          ...base,
          selectedOptionIndexes: [0, 2],
        }),
      ),
    ).resolves.toHaveLength(0);
    for (const invalid of [[], [0, 0], [-1], [0.5], ['0'], null]) {
      expect(
        await validate(
          plainToInstance(SubmitStudyCoachQuizAnswerDto, {
            ...base,
            selectedOptionIndexes: invalid,
          }),
        ),
      ).not.toHaveLength(0);
    }
  });

  it('accepts a fill-blank answer without requiring option indexes', async () => {
    const base = {
      questionId: '507f1f77bcf86cd799439012',
      clientEventId: 'fill-answer-1',
      textAnswer: 'độc lập',
    };

    await expect(
      validate(plainToInstance(SubmitStudyCoachQuizAnswerDto, base)),
    ).resolves.toHaveLength(0);
    await expect(
      validate(
        plainToInstance(SubmitStudyCoachQuizAnswerDto, {
          ...base,
          selectedOptionIndexes: [],
        }),
      ),
    ).resolves.toHaveLength(0);
  });

  it('requires concept provenance for Study Coach question metadata', async () => {
    const valid = plainToInstance(StudyCoachQuestionMetadataDto, {
      origin: QuestionOrigin.STUDY_COACH_AI,
      conceptIds: ['507f1f77bcf86cd799439012'],
      sourceReferences: [
        {
          documentId: '507f1f77bcf86cd799439013',
          pageNumber: 1,
          sourceText: 'Grounded source excerpt',
        },
      ],
    });
    expect(await validate(valid)).toHaveLength(0);

    const invalid = plainToInstance(StudyCoachQuestionMetadataDto, {
      origin: QuestionOrigin.STUDY_COACH_AI,
      conceptIds: [],
      sourceReferences: [],
    });
    expect(await validate(invalid)).not.toHaveLength(0);

    const wrongOrigin = plainToInstance(StudyCoachQuestionMetadataDto, {
      ...valid,
      origin: QuestionOrigin.MANUAL,
    });
    expect(await validate(wrongOrigin)).not.toHaveLength(0);
  });

  it.each([1, 2, 3, 4])('accepts flashcard rating %s', async (rating) => {
    const dto = plainToInstance(FlashcardReviewFoundationDto, {
      rating,
      clientEventId: `review-${rating}`,
    });
    await expect(validate(dto)).resolves.toHaveLength(0);
  });

  it.each([0, 5, -1, '3', null])('rejects invalid flashcard rating %p', async (rating) => {
    const dto = plainToInstance(FlashcardReviewFoundationDto, {
      rating,
      clientEventId: 'review-invalid',
    });
    expect(await validate(dto)).not.toHaveLength(0);
  });

  it('accepts a flashcard queue filter without a client-controlled size', async () => {
    await expect(
      validate(plainToInstance(StudyCoachFlashcardQueueDto, {})),
    ).resolves.toHaveLength(0);
    expect(
      await validate(plainToInstance(StudyCoachFlashcardQueueDto, { size: 20 }), {
        whitelist: true,
        forbidNonWhitelisted: true,
      }),
    ).not.toHaveLength(0);
  });

  it.each(['DUE', 'ALL'])('accepts flashcard queue mode %s', async (mode) => {
    await expect(
      validate(plainToInstance(StudyCoachFlashcardQueueDto, { mode })),
    ).resolves.toHaveLength(0);
  });

  it('validates a document-scoped flashcard session completion', async () => {
    const valid = plainToInstance(CompleteFlashcardSessionDto, {
      documentId: '507f1f77bcf86cd799439012',
      reviewedCardCount: 12,
      mode: 'DUE',
      clientEventId: 'flashcard-session-1',
    });
    await expect(validate(valid)).resolves.toHaveLength(0);

    const invalid = plainToInstance(CompleteFlashcardSessionDto, {
      documentId: 'invalid',
      reviewedCardCount: 31,
      mode: 'UNKNOWN',
      clientEventId: '',
    });
    expect(await validate(invalid)).not.toHaveLength(0);
  });

  it('rejects an unknown flashcard queue mode', async () => {
    expect(
      await validate(plainToInstance(StudyCoachFlashcardQueueDto, { mode: 'UNKNOWN' })),
    ).not.toHaveLength(0);
  });
});

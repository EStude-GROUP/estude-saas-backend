import 'reflect-metadata';
import { ValidationPipe } from '@nestjs/common';
import { LearningMaterialStatus, StudyCoachProcessingStatus } from '@prisma/client';
import { ListStudyCoachMaterialsDto } from './study-coach-read.dto';

describe('Study Coach read DTO contract', () => {
  const pipe = new ValidationPipe({
    transform: true,
    whitelist: true,
    forbidNonWhitelisted: true,
  });

  it('transforms bounded pagination and persisted lifecycle filters', async () => {
    await expect(
      pipe.transform(
        {
          page: '2',
          limit: '50',
          uploadStatus: LearningMaterialStatus.READY,
          processingStatus: StudyCoachProcessingStatus.COMPLETED,
        },
        { type: 'query', metatype: ListStudyCoachMaterialsDto },
      ),
    ).resolves.toEqual({
      page: 2,
      limit: 50,
      uploadStatus: LearningMaterialStatus.READY,
      processingStatus: StudyCoachProcessingStatus.COMPLETED,
    });
  });

  it.each([
    'studentId',
    'userId',
    'ownerId',
    'alpha',
    'beta',
    'masteryScore',
    'provider',
    'rawPrompt',
    'secret',
  ])('rejects injected ownership or internal query field %s', async (field) => {
    await expect(
      pipe.transform(
        { [field]: 'injected' },
        { type: 'query', metatype: ListStudyCoachMaterialsDto },
      ),
    ).rejects.toMatchObject({ status: 400 });
  });

  it('rejects unbounded list requests', async () => {
    await expect(
      pipe.transform(
        { page: '0', limit: '101' },
        { type: 'query', metatype: ListStudyCoachMaterialsDto },
      ),
    ).rejects.toMatchObject({ status: 400 });
  });
});

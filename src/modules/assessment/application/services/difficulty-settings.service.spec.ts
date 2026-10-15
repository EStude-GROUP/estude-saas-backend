import { Difficulty } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import {
  DEFAULT_DIFFICULTY_LEVELS,
  DifficultySettingsService,
} from './difficulty-settings.service';

describe('DifficultySettingsService', () => {
  const systemFindUnique = jest.fn();
  const teacherFindUnique = jest.fn();
  const teacherUpsert = jest.fn();
  const prisma = {
    systemAiQuestionSettings: { findUnique: systemFindUnique },
    teacherAiQuestionSettings: {
      findUnique: teacherFindUnique,
      upsert: teacherUpsert,
    },
  } as unknown as PrismaService;
  const service = new DifficultySettingsService(prisma);

  beforeEach(() => {
    jest.clearAllMocks();
  });

  it('uses the built-in three levels when Admin has not configured defaults', async () => {
    systemFindUnique.mockResolvedValue(null);

    const result = await service.getSystemSettings();

    expect(result.configured).toBe(false);
    expect(result.levels).toEqual(DEFAULT_DIFFICULTY_LEVELS.slice(0, 3));
    expect(result.maxQuestionsPerGeneration).toBe(100);
  });

  it('inherits blank teacher text from Admin while preserving four enabled levels', async () => {
    const adminLevels = DEFAULT_DIFFICULTY_LEVELS.map((level) => ({
      ...level,
      label: `Admin ${level.code}`,
      description: `Admin description ${level.code}`,
    }));
    systemFindUnique.mockResolvedValue({ difficultyLevels: adminLevels });
    teacherFindUnique.mockResolvedValue({
      difficultyLevels: adminLevels.map((level) => ({
        code: level.code,
        label: level.code === Difficulty.HARD ? 'Phan tich' : '',
        description: '',
      })),
    });

    const result = await service.getTeacherSettings('teacher-id');

    expect(result.effectiveLevels).toHaveLength(4);
    expect(result.effectiveLevels[0].label).toBe('Admin EASY');
    expect(result.effectiveLevels[2].label).toBe('Phan tich');
    expect(result.effectiveLevels[2].description).toBe('Admin description HARD');
    expect(result.defaultQuantity).toBe(5);
    expect(result.maxQuestionsPerGeneration).toBe(100);
  });

  it('rejects a teacher default quantity above the Admin limit', async () => {
    systemFindUnique.mockResolvedValue({
      difficultyLevels: DEFAULT_DIFFICULTY_LEVELS.slice(0, 3),
      maxQuestionsPerGeneration: 10,
    });

    await expect(
      service.updateTeacherSettings(undefined, 'teacher-id', 11),
    ).rejects.toThrow('Số lượng mặc định không được vượt quá 10 câu.');
    expect(teacherUpsert).not.toHaveBeenCalled();
  });

  it('stores blank teacher fields so each field can inherit independently', async () => {
    systemFindUnique.mockResolvedValue(null);
    teacherFindUnique.mockResolvedValue({
      difficultyLevels: DEFAULT_DIFFICULTY_LEVELS.slice(0, 3),
    });
    teacherUpsert.mockResolvedValue({});

    await service.updateTeacherSettings(
      [
        { code: Difficulty.EASY, label: '', description: '' },
        { code: Difficulty.MEDIUM, label: 'Ap dung', description: '' },
        { code: Difficulty.HARD, label: '', description: 'Can phan tich.' },
      ],
      'teacher-id',
    );

    const difficultyLevels = [
      { code: Difficulty.EASY, label: '', description: '' },
      { code: Difficulty.MEDIUM, label: 'Ap dung', description: '' },
      { code: Difficulty.HARD, label: '', description: 'Can phan tich.' },
    ];
    expect(teacherUpsert).toHaveBeenCalledWith({
      where: { teacherId: 'teacher-id' },
      create: { teacherId: 'teacher-id', difficultyLevels },
      update: { difficultyLevels },
    });
  });
});

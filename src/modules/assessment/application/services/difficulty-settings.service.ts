import { BadRequestException, Injectable } from '@nestjs/common';
import { Difficulty, Prisma } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { DifficultyLevelDto } from '../dto/difficulty-settings.dto';

export interface DifficultyLevelDefinition {
  code: Difficulty;
  label: string;
  description: string;
}

export const DEFAULT_DIFFICULTY_LEVELS: DifficultyLevelDefinition[] = [
  {
    code: Difficulty.EASY,
    label: 'Dễ',
    description: 'Kiểm tra khả năng ghi nhớ, nhận biết và hiểu trực tiếp kiến thức trong tài liệu.',
  },
  {
    code: Difficulty.MEDIUM,
    label: 'Trung bình',
    description: 'Yêu cầu áp dụng kiến thức hoặc liên kết hai ý có liên quan trong tài liệu.',
  },
  {
    code: Difficulty.HARD,
    label: 'Khó',
    description: 'Yêu cầu phân tích, so sánh hoặc suy luận từ nhiều thông tin trong tài liệu.',
  },
  {
    code: Difficulty.VERY_HARD,
    label: 'Rất khó',
    description:
      'Yêu cầu tổng hợp nhiều phần, đánh giá tình huống và tránh các phương án nhiễu tinh vi.',
  },
];

const DIFFICULTY_ORDER = DEFAULT_DIFFICULTY_LEVELS.map((level) => level.code);
export const DEFAULT_MAX_QUESTIONS_PER_GENERATION = 100;
export const DEFAULT_TEACHER_QUESTION_QUANTITY = 5;

@Injectable()
export class DifficultySettingsService {
  constructor(private readonly prisma: PrismaService) {}

  async getSystemSettings() {
    const record = await this.prisma.systemAiQuestionSettings.findUnique({
      where: { key: 'default' },
    });
    const stored = this.parseLevels(record?.difficultyLevels);
    return {
      levels: stored.length >= 3 ? stored : DEFAULT_DIFFICULTY_LEVELS.slice(0, 3),
      maxQuestionsPerGeneration: this.positiveInteger(
        record?.maxQuestionsPerGeneration,
        DEFAULT_MAX_QUESTIONS_PER_GENERATION,
        DEFAULT_MAX_QUESTIONS_PER_GENERATION,
      ),
      configured: Boolean(record),
    };
  }

  async updateSystemSettings(
    levels: DifficultyLevelDto[],
    adminId: string,
    maxQuestionsPerGeneration?: number,
  ) {
    const normalized = this.normalizeLevels(levels, true);
    await this.prisma.systemAiQuestionSettings.upsert({
      where: { key: 'default' },
      create: {
        key: 'default',
        difficultyLevels: normalized as unknown as Prisma.InputJsonValue,
        maxQuestionsPerGeneration:
          maxQuestionsPerGeneration ?? DEFAULT_MAX_QUESTIONS_PER_GENERATION,
        updatedById: adminId,
      },
      update: {
        difficultyLevels: normalized as unknown as Prisma.InputJsonValue,
        ...(maxQuestionsPerGeneration === undefined
          ? {}
          : { maxQuestionsPerGeneration }),
        updatedById: adminId,
      },
    });
    return this.getSystemSettings();
  }

  async getTeacherSettings(teacherId: string) {
    const [system, teacherRecord] = await Promise.all([
      this.getSystemSettings(),
      this.prisma.teacherAiQuestionSettings.findUnique({ where: { teacherId } }),
    ]);
    const customLevels = this.parseLevels(teacherRecord?.difficultyLevels, true);
    const requestedLevels = customLevels.length >= 3 ? customLevels : system.levels;
    const effectiveLevels = requestedLevels.map((custom) => {
      const systemLevel =
        system.levels.find((level) => level.code === custom.code) ??
        DEFAULT_DIFFICULTY_LEVELS.find((level) => level.code === custom.code)!;
      return {
        code: custom.code,
        label: custom.label.trim() || systemLevel.label,
        description: custom.description.trim() || systemLevel.description,
      };
    });
    return {
      systemLevels: system.levels,
      customLevels: customLevels.length >= 3 ? customLevels : null,
      effectiveLevels,
      maxQuestionsPerGeneration: system.maxQuestionsPerGeneration,
      defaultQuantity: this.positiveInteger(
        teacherRecord?.defaultQuantity,
        DEFAULT_TEACHER_QUESTION_QUANTITY,
        system.maxQuestionsPerGeneration,
      ),
      usingSystemDefaults: customLevels.length < 3,
    };
  }

  async updateTeacherSettings(
    levels: DifficultyLevelDto[] | undefined,
    teacherId: string,
    defaultQuantity?: number,
  ) {
    if (defaultQuantity !== undefined) {
      const system = await this.getSystemSettings();
      if (defaultQuantity > system.maxQuestionsPerGeneration) {
        throw new BadRequestException(
          `Số lượng mặc định không được vượt quá ${system.maxQuestionsPerGeneration} câu.`,
        );
      }
    }
    const normalized = levels ? this.normalizeLevels(levels, false) : undefined;
    await this.prisma.teacherAiQuestionSettings.upsert({
      where: { teacherId },
      create: {
        teacherId,
        difficultyLevels: (normalized ?? []) as unknown as Prisma.InputJsonValue,
        ...(defaultQuantity === undefined ? {} : { defaultQuantity }),
      },
      update: {
        ...(normalized === undefined
          ? {}
          : { difficultyLevels: normalized as unknown as Prisma.InputJsonValue }),
        ...(defaultQuantity === undefined ? {} : { defaultQuantity }),
      },
    });
    return this.getTeacherSettings(teacherId);
  }

  private normalizeLevels(
    levels: DifficultyLevelDto[],
    requireText: boolean,
  ): DifficultyLevelDefinition[] {
    const codes = levels.map((level) => level.code);
    const uniqueCodes = new Set(codes);
    const requiredCodes = [Difficulty.EASY, Difficulty.MEDIUM, Difficulty.HARD];
    const validSet =
      uniqueCodes.size === levels.length &&
      requiredCodes.every((code) => uniqueCodes.has(code)) &&
      (levels.length === 3 || uniqueCodes.has(Difficulty.VERY_HARD));
    if (!validSet) {
      throw new BadRequestException(
        'Cấu hình phải có 3 mức Dễ, Trung bình, Khó và mức thứ tư Rất khó nếu được bật.',
      );
    }

    const normalized = levels
      .map((level) => ({
        code: level.code,
        label: level.label?.trim() ?? '',
        description: level.description?.trim() ?? '',
      }))
      .sort(
        (left, right) => DIFFICULTY_ORDER.indexOf(left.code) - DIFFICULTY_ORDER.indexOf(right.code),
      );
    if (requireText && normalized.some((level) => !level.label || !level.description)) {
      throw new BadRequestException('Mỗi mức độ mặc định phải có tên và mô tả phân loại.');
    }
    return normalized;
  }

  private parseLevels(
    value: Prisma.JsonValue | undefined,
    preserveBlank = false,
  ): DifficultyLevelDefinition[] {
    if (!Array.isArray(value)) return [];
    const levels = value.flatMap((item) => {
      if (!item || typeof item !== 'object' || Array.isArray(item)) return [];
      const code = item.code;
      const label = item.label;
      const description = item.description;
      if (
        typeof code !== 'string' ||
        !DIFFICULTY_ORDER.includes(code as Difficulty) ||
        typeof label !== 'string' ||
        typeof description !== 'string'
      )
        return [];
      if (!preserveBlank && (!label.trim() || !description.trim())) return [];
      return [{ code: code as Difficulty, label, description }];
    });
    const uniqueCodes = new Set(levels.map((level) => level.code));
    if (uniqueCodes.size !== levels.length) return [];
    return levels.sort(
      (left, right) => DIFFICULTY_ORDER.indexOf(left.code) - DIFFICULTY_ORDER.indexOf(right.code),
    );
  }

  private positiveInteger(value: unknown, fallback: number, max: number): number {
    return typeof value === 'number' && Number.isInteger(value) && value >= 1 && value <= max
      ? value
      : Math.min(fallback, max);
  }
}

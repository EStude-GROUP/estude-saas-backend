import { Injectable } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { UpdateTeacherExamDefaultsDto } from '../dto/teacher-settings.dto';

export interface TeacherExamDefaults {
  durationMinutes: number;
  attemptsAllowed: number;
  availabilityDays: number;
  shuffleQuestions: boolean;
  shuffleAnswers: boolean;
  showScoreImmediately: boolean;
  showCorrectAnswers: boolean;
}

export const DEFAULT_TEACHER_EXAM_SETTINGS: TeacherExamDefaults = {
  durationMinutes: 45,
  attemptsAllowed: 1,
  availabilityDays: 7,
  shuffleQuestions: false,
  shuffleAnswers: false,
  showScoreImmediately: true,
  showCorrectAnswers: true,
};

@Injectable()
export class TeacherSettingsService {
  constructor(private readonly prisma: PrismaService) {}

  async getExamDefaults(teacherId: string) {
    const record = await this.prisma.teacherSettings.findUnique({ where: { teacherId } });
    return {
      examDefaults: this.parseExamDefaults(record?.examDefaults),
      configured: Boolean(record),
      updatedAt: record?.updatedAt ?? null,
    };
  }

  async updateExamDefaults(teacherId: string, dto: UpdateTeacherExamDefaultsDto) {
    const examDefaults = this.normalizeExamDefaults(dto);
    const record = await this.prisma.teacherSettings.upsert({
      where: { teacherId },
      create: {
        teacherId,
        examDefaults: examDefaults as unknown as Prisma.InputJsonValue,
      },
      update: {
        examDefaults: examDefaults as unknown as Prisma.InputJsonValue,
      },
    });
    return { examDefaults, configured: true, updatedAt: record.updatedAt };
  }

  private normalizeExamDefaults(value: UpdateTeacherExamDefaultsDto): TeacherExamDefaults {
    return {
      durationMinutes: value.durationMinutes,
      attemptsAllowed: value.attemptsAllowed,
      availabilityDays: value.availabilityDays,
      shuffleQuestions: value.shuffleQuestions,
      shuffleAnswers: value.shuffleAnswers,
      showScoreImmediately: value.showScoreImmediately,
      showCorrectAnswers: value.showCorrectAnswers,
    };
  }

  private parseExamDefaults(value: Prisma.JsonValue | undefined): TeacherExamDefaults {
    if (!value || typeof value !== 'object' || Array.isArray(value)) {
      return { ...DEFAULT_TEACHER_EXAM_SETTINGS };
    }
    const defaults = DEFAULT_TEACHER_EXAM_SETTINGS;
    return {
      durationMinutes: this.positiveInteger(value.durationMinutes, defaults.durationMinutes, 1440),
      attemptsAllowed: this.positiveInteger(value.attemptsAllowed, defaults.attemptsAllowed, 20),
      availabilityDays: this.positiveInteger(
        value.availabilityDays,
        defaults.availabilityDays,
        365,
      ),
      shuffleQuestions: this.booleanValue(value.shuffleQuestions, defaults.shuffleQuestions),
      shuffleAnswers: this.booleanValue(value.shuffleAnswers, defaults.shuffleAnswers),
      showScoreImmediately: this.booleanValue(
        value.showScoreImmediately,
        defaults.showScoreImmediately,
      ),
      showCorrectAnswers: this.booleanValue(value.showCorrectAnswers, defaults.showCorrectAnswers),
    };
  }

  private positiveInteger(value: Prisma.JsonValue | undefined, fallback: number, max: number) {
    return typeof value === 'number' && Number.isInteger(value) && value >= 1 && value <= max
      ? value
      : fallback;
  }

  private booleanValue(value: Prisma.JsonValue | undefined, fallback: boolean) {
    return typeof value === 'boolean' ? value : fallback;
  }
}

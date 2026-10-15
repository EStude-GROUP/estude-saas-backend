import {
  BadRequestException,
  ConflictException,
  Injectable,
  NotFoundException,
} from '@nestjs/common';
import {
  GeneratedQuestion,
  GeneratedQuestionStatus,
  Prisma,
  QuestionOrigin,
  QuestionType,
} from '@prisma/client';
import { ZodError } from 'zod';
import { PrismaService } from '../../../../database/prisma.service';
import { normalizeSearchKeyword } from '../../../../common/utils/search-keyword.util';
import {
  GenerateAiQuestionsDto,
  SaveAiQuestionDraftDto,
  UpdateGeneratedQuestionDto,
} from '../dto/ai-question.dto';
import {
  AiQuestion,
  storedGeneratedQuestionSchema,
} from '../validators/generated-question.validator';
import { GeminiQuestionService } from './gemini-question.service';
import { MaterialRagService } from './material-rag.service';
import { DifficultySettingsService } from './difficulty-settings.service';

type StoredOption = { id: string; label: string; text: string };

@Injectable()
export class AiQuestionGenerationService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly rag: MaterialRagService,
    private readonly gemini: GeminiQuestionService,
    private readonly difficultySettings: DifficultySettingsService,
  ) {}

  async getDraft(teacherId: string) {
    const draft = await this.prisma.aiQuestionDraft.findUnique({ where: { teacherId } });
    if (!draft) return null;
    const payload = draft.payload as unknown as Omit<SaveAiQuestionDraftDto, 'expectedVersion'>;
    const records = await this.prisma.generatedQuestion.findMany({
      where: { teacherId, id: { in: payload.questionIds } },
    });
    const questions = payload.questionIds.flatMap((id) => {
      const record = records.find((q) => q.id === id);
      return record ? [this.serialize(record)] : [];
    });
    return {
      ...payload,
      questions,
      version: draft.version,
      savedAt: draft.savedAt,
      missingQuestionIds: payload.questionIds.filter((id) => !records.some((q) => q.id === id)),
    };
  }

  async saveDraft(teacherId: string, dto: SaveAiQuestionDraftDto) {
    const records = await this.prisma.generatedQuestion.findMany({
      where: { teacherId, id: { in: dto.questionIds } },
      select: { id: true },
    });
    if (
      records.length !== dto.questionIds.length ||
      dto.edits.some((edit) => !dto.questionIds.includes(edit.questionId))
    ) {
      throw new BadRequestException(
        'Bản nháp chứa câu hỏi không thuộc giáo viên hoặc danh sách đang duyệt.',
      );
    }
    const payload = JSON.parse(
      JSON.stringify({ form: dto.form, questionIds: dto.questionIds, edits: dto.edits }),
    ) as Prisma.InputJsonValue;
    try {
      if (dto.expectedVersion === 0) {
        const saved = await this.prisma.aiQuestionDraft.create({ data: { teacherId, payload } });
        return { version: saved.version, savedAt: saved.savedAt };
      }
      const savedAt = new Date();
      const changed = await this.prisma.aiQuestionDraft.updateMany({
        where: { teacherId, version: dto.expectedVersion },
        data: { payload, version: { increment: 1 }, savedAt },
      });
      if (!changed.count)
        throw new ConflictException('Bản nháp đã thay đổi ở phiên khác. Tải lại trước khi ghi đè.');
      return { version: dto.expectedVersion + 1, savedAt };
    } catch (error) {
      if (error instanceof Prisma.PrismaClientKnownRequestError && error.code === 'P2002')
        throw new ConflictException('Đã có bản nháp ở phiên khác. Tải lại trước khi lưu.');
      throw error;
    }
  }

  async generate(dto: GenerateAiQuestionsDto, teacherId: string) {
    const topic = dto.topicId
      ? await this.prisma.topic.findFirst({
          where: {
            id: dto.topicId,
            isActive: true,
            ...(dto.subjectId ? { subjectId: dto.subjectId } : {}),
          },
        })
      : null;
    if (dto.topicId && !topic) {
      throw new NotFoundException('Không tìm thấy chủ đề phù hợp.');
    }

    const resolvedSubjectId = dto.subjectId ?? topic?.subjectId;
    const subject = resolvedSubjectId
      ? await this.prisma.subject.findFirst({
          where: {
            id: resolvedSubjectId,
            isActive: true,
            OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
          },
        })
      : null;
    if (resolvedSubjectId && !subject) {
      throw new NotFoundException('Không tìm thấy môn học.');
    }

    const teacherDifficultySettings = await this.difficultySettings.getTeacherSettings(teacherId);
    if (dto.quantity > teacherDifficultySettings.maxQuestionsPerGeneration) {
      throw new BadRequestException(
        `Mỗi lần chỉ được tạo tối đa ${teacherDifficultySettings.maxQuestionsPerGeneration} câu hỏi.`,
      );
    }
    const difficultyLevel = teacherDifficultySettings.effectiveLevels.find(
      (level) => level.code === dto.difficulty,
    );
    if (!difficultyLevel) {
      throw new BadRequestException('Mức độ khó đã chọn không có trong cấu hình của giáo viên.');
    }

    const sourceFocus = dto.sourceFocus?.trim() ?? '';
    const subjectName = subject?.vietnameseName || subject?.name || '';
    const retrievalTopic =
      sourceFocus || topic?.name || subjectName || 'nội dung trọng tâm của tài liệu';
    const [chunks, excludedQuestions] = await Promise.all([
      this.rag.retrieveContext(
        teacherId,
        dto.materialId,
        `${retrievalTopic} ${dto.learningObjective ?? ''}`.trim(),
      ),
      this.excludedQuestions(teacherId, dto.materialId),
    ]);
    const questions: AiQuestion[] = [];
    while (questions.length < dto.quantity) {
      const batchQuantity = Math.min(20, dto.quantity - questions.length);
      questions.push(
        ...(await this.gemini.generateQuestions(
          {
            topic: retrievalTopic,
            questionType: dto.questionType,
            difficulty: dto.difficulty,
            difficultyLabel: difficultyLevel.label,
            difficultyInstruction: difficultyLevel.description,
            quantity: batchQuantity,
            includeExplanation: dto.includeExplanation,
            learningObjective: dto.learningObjective,
            excludedQuestions: [
              ...excludedQuestions,
              ...questions.map((question) => question.content),
            ],
          },
          chunks,
        )),
      );
    }

    return Promise.all(
      questions.map((question) => {
        const mapped = this.mapAiQuestion(question);
        return this.prisma.generatedQuestion
          .create({
            data: {
              teacherId,
              materialId: dto.materialId,
              subjectId: subject?.id ?? '',
              subjectName,
              topicId: topic?.id ?? '',
              topicName: topic?.name ?? '',
              sourceFocus,
              content: mapped.content,
              type: mapped.type,
              difficulty: mapped.difficulty,
              options: mapped.options,
              correctOptionIds: mapped.correctOptionIds,
              defaultPoints: dto.defaultPoints ?? 1,
              explanation: mapped.explanation,
              source: mapped.source,
            },
          })
          .then((record) => this.serialize(record));
      }),
    );
  }

  async update(id: string, dto: UpdateGeneratedQuestionDto, teacherId: string) {
    const current = await this.requireGeneratedQuestion(id, teacherId);
    if (current.status !== GeneratedQuestionStatus.PENDING) {
      throw new ConflictException('Chỉ câu hỏi đang chờ duyệt mới có thể chỉnh sửa.');
    }

    const merged = {
      content: dto.content ?? current.content,
      type: current.type,
      difficulty: dto.difficulty ?? current.difficulty,
      options: dto.options ?? this.asArray<StoredOption>(current.options),
      correctOptionIds: dto.correctOptionIds ?? this.asArray<string>(current.correctOptionIds),
      explanation: dto.explanation ?? current.explanation,
    };
    this.validateStoredQuestion(merged);
    const updated = await this.updatePending(current, {
      content: dto.content,
      difficulty: dto.difficulty,
      options: dto.options as unknown as Prisma.InputJsonValue | undefined,
      correctOptionIds: dto.correctOptionIds,
      explanation: dto.explanation,
      source: {
        ...(current.source && typeof current.source === 'object' && !Array.isArray(current.source)
          ? current.source
          : {}),
        verification: 'TEACHER_EDITED',
      },
    });
    return this.serialize(updated);
  }

  async regenerate(id: string, teacherId: string) {
    const current = await this.requireGeneratedQuestion(id, teacherId);
    if (current.status !== GeneratedQuestionStatus.PENDING) {
      throw new ConflictException('Chỉ câu hỏi đang chờ duyệt mới có thể tạo lại.');
    }

    const teacherDifficultySettings = await this.difficultySettings.getTeacherSettings(teacherId);
    const difficultyLevel = teacherDifficultySettings.effectiveLevels.find(
      (level) => level.code === current.difficulty,
    );
    if (!difficultyLevel) {
      throw new BadRequestException('Mức độ khó của câu hỏi không còn trong cấu hình giáo viên.');
    }
    const retrievalTopic =
      current.sourceFocus ||
      current.topicName ||
      current.subjectName ||
      'nội dung trọng tâm của tài liệu';
    const chunks = await this.rag.retrieveContext(teacherId, current.materialId, retrievalTopic);
    const [fresh] = await this.gemini.generateQuestions(
      {
        topic: retrievalTopic,
        questionType: current.type,
        difficulty: current.difficulty,
        difficultyLabel: difficultyLevel.label,
        difficultyInstruction: difficultyLevel.description,
        quantity: 1,
        includeExplanation: Boolean(current.explanation),
        learningObjective:
          current.source &&
          typeof current.source === 'object' &&
          !Array.isArray(current.source) &&
          typeof current.source.learningObjective === 'string'
            ? current.source.learningObjective
            : undefined,
        excludedQuestions: [
          ...(await this.excludedQuestions(teacherId, current.materialId)),
          current.content,
        ],
      },
      chunks,
    );
    const mapped = this.mapAiQuestion(fresh);
    const updated = await this.updatePending(current, {
      content: mapped.content,
      difficulty: mapped.difficulty,
      options: mapped.options,
      correctOptionIds: mapped.correctOptionIds,
      explanation: mapped.explanation,
      source: mapped.source,
      status: GeneratedQuestionStatus.PENDING,
    });
    return this.serialize(updated);
  }

  async approve(id: string, teacherId: string, folderId?: string) {
    const [result] = await this.approveMany([id], teacherId, folderId);
    return result;
  }

  async approveMany(questionIds: string[], teacherId: string, folderId?: string) {
    if (
      !questionIds.length ||
      questionIds.length > 100 ||
      new Set(questionIds).size !== questionIds.length
    ) {
      throw new BadRequestException('Chọn từ 1 đến 100 câu hỏi khác nhau để duyệt.');
    }
    for (let attempt = 0; ; attempt++) {
      try {
        return await this.prisma.$transaction(
          async (tx) => {
            if (folderId) {
              const folder = await tx.questionFolder.findFirst({
                where: { id: folderId, teacherId },
                select: { id: true },
              });
              if (!folder) throw new NotFoundException('Không tìm thấy thư mục câu hỏi của giáo viên.');
            }
            const records = await tx.generatedQuestion.findMany({
              where: { teacherId, id: { in: questionIds } },
            });
            if (records.length !== questionIds.length)
              throw new NotFoundException('Không tìm thấy đầy đủ câu hỏi AI của giáo viên.');
            const recordsById = new Map(records.map((record) => [record.id, record]));
            const ordered = questionIds.map((id) => recordsById.get(id)!);
            for (const [index, record] of ordered.entries()) {
              if (record.status === GeneratedQuestionStatus.REJECTED)
                throw new ConflictException(
                  `Câu ${index + 1} đã bị từ chối. Hãy tải lại danh sách trước khi duyệt.`,
                );
              try {
                this.validateStoredQuestion(record);
              } catch (error) {
                if (error instanceof BadRequestException)
                  throw new BadRequestException(
                    `Câu ${index + 1} chưa hợp lệ. Hãy chỉnh sửa trước khi duyệt cả bộ.`,
                  );
                throw error;
              }
            }
            let bank = await tx.question.findMany({
              where: { teacherId, generatedQuestionId: { in: questionIds } },
            });
            const existing = new Set(bank.map((question) => question.generatedQuestionId));
            const missing = ordered.filter((record) => !existing.has(record.id));
            const changed = ordered.filter(
              (record) =>
                record.status !== GeneratedQuestionStatus.APPROVED || !existing.has(record.id),
            );
            const approvedAt = new Date(
              Math.max(Date.now(), ...changed.map((record) => record.updatedAt.getTime() + 1)),
            );
            if (changed.length) {
              // Write the source rows before inserting bank records. Competing approvals must retry the transaction.
              const claimed = await tx.generatedQuestion.updateMany({
                where: {
                  teacherId,
                  id: { in: changed.map((record) => record.id) },
                  status: {
                    in: [GeneratedQuestionStatus.PENDING, GeneratedQuestionStatus.APPROVED],
                  },
                },
                data: { status: GeneratedQuestionStatus.APPROVED, updatedAt: approvedAt },
              });
              if (claimed.count !== changed.length)
                throw new ConflictException(
                  'Danh sách câu hỏi đã thay đổi. Hãy tải lại trước khi duyệt.',
                );
            }
            if (missing.length) {
              await tx.question.createMany({
                data: missing.map((record) => this.bankQuestionData(record, teacherId, folderId)),
              });
              bank = await tx.question.findMany({
                where: { teacherId, generatedQuestionId: { in: questionIds } },
              });
            }
            const bankByGeneratedId = new Map(
              bank.map((question) => [question.generatedQuestionId, question]),
            );
            const changedIds = new Set(changed.map((record) => record.id));
            return ordered.map((record) => {
              const question = bankByGeneratedId.get(record.id);
              if (!question)
                throw new ConflictException('Chưa thể xác nhận câu hỏi trong ngân hàng.');
              return {
                generatedQuestion: this.serialize({
                  ...record,
                  status: GeneratedQuestionStatus.APPROVED,
                  updatedAt: changedIds.has(record.id) ? approvedAt : record.updatedAt,
                }),
                question: {
                  ...question,
                  options: this.asArray(question.options),
                  correctOptionIds: this.asArray<string>(question.correctOptionIds),
                },
              };
            });
          },
          { maxWait: 5000, timeout: 15000 },
        );
      } catch (error) {
        if (
          !(error instanceof Prisma.PrismaClientKnownRequestError) ||
          error.code !== 'P2034' ||
          attempt >= 4
        )
          throw error;
        await new Promise((resolve) => setTimeout(resolve, 25 * (attempt + 1)));
      }
    }
  }

  private bankQuestionData(
    current: GeneratedQuestion,
    teacherId: string,
    folderId?: string,
  ): Prisma.QuestionCreateManyInput {
    return {
      teacherId,
      folderId: folderId ?? null,
      origin: QuestionOrigin.TEACHER_AI,
      subjectId: current.subjectId,
      subjectName: current.subjectName,
      topicId: current.topicId || null,
      topicName: current.topicName,
      content: current.content,
      type: current.type,
      difficulty: current.difficulty,
      options: current.options as Prisma.InputJsonValue,
      correctOptionIds: current.correctOptionIds as Prisma.InputJsonValue,
      defaultPoints: current.defaultPoints,
      explanation: current.explanation,
      keyword: normalizeSearchKeyword(
        current.content,
        current.subjectName,
        current.topicName,
        current.explanation,
      ),
      generatedQuestionId: current.id,
      generatedByAi: true,
      sourceMaterialId: current.materialId,
      source: current.source,
      deletedAt: null,
    };
  }

  async reject(id: string, teacherId: string) {
    const current = await this.requireGeneratedQuestion(id, teacherId);
    if (current.status === GeneratedQuestionStatus.APPROVED) {
      throw new ConflictException('Câu hỏi đã được đưa vào ngân hàng và không thể từ chối.');
    }
    const updated =
      current.status === GeneratedQuestionStatus.REJECTED
        ? current
        : await this.updatePending(current, { status: GeneratedQuestionStatus.REJECTED });
    return this.serialize(updated);
  }

  private async updatePending(
    current: GeneratedQuestion,
    data: Prisma.GeneratedQuestionUpdateManyMutationInput,
  ) {
    const changed = await this.prisma.generatedQuestion.updateMany({
      where: {
        id: current.id,
        teacherId: current.teacherId,
        status: GeneratedQuestionStatus.PENDING,
        updatedAt: current.updatedAt,
      },
      data: { ...data, updatedAt: new Date(Math.max(Date.now(), current.updatedAt.getTime() + 1)) },
    });
    if (!changed.count)
      throw new ConflictException(
        'Câu hỏi đã thay đổi hoặc được duyệt ở phiên khác. Hãy tải lại trước khi sửa.',
      );
    return this.requireGeneratedQuestion(current.id, current.teacherId);
  }

  private async requireGeneratedQuestion(id: string, teacherId: string) {
    const question = await this.prisma.generatedQuestion.findFirst({
      where: { id, teacherId },
    });
    if (!question) throw new NotFoundException('Không tìm thấy câu hỏi AI.');
    return question;
  }

  private async excludedQuestions(teacherId: string, materialId: string): Promise<string[]> {
    const [drafts, bank] = await Promise.all([
      this.prisma.generatedQuestion.findMany({
        where: { teacherId, materialId, status: { not: GeneratedQuestionStatus.REJECTED } },
        select: { content: true },
        orderBy: { createdAt: 'desc' },
        take: 100,
      }),
      this.prisma.question.findMany({
        where: {
          teacherId,
          sourceMaterialId: materialId,
          OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
        },
        select: { content: true },
        orderBy: { createdAt: 'desc' },
        take: 100,
      }),
    ]);
    return [...new Set([...drafts, ...bank].map((question) => question.content))];
  }

  private mapAiQuestion(question: AiQuestion) {
    if (question.type === QuestionType.TRUE_FALSE) {
      const options = question.options.map((option, index) => ({
        id: index === 0 ? 'true' : 'false',
        label: index === 0 ? 'Đ' : 'S',
        text: option.text,
      }));
      const answerIndex = question.options.findIndex(
        (option) => option.key === question.correctAnswer,
      );
      return {
        ...question,
        options,
        correctOptionIds: [options[answerIndex]?.id ?? options[0].id],
      };
    }

    const options = question.options.map((option) => ({
      id: option.key.toLowerCase(),
      label: option.key,
      text: option.text,
    }));
    return {
      ...question,
      options,
      correctOptionIds: [question.correctAnswer.toLowerCase()],
    };
  }

  private validateStoredQuestion(question: unknown): void {
    try {
      storedGeneratedQuestionSchema.parse(question);
    } catch (error) {
      if (error instanceof ZodError) {
        throw new BadRequestException(error.issues.map((issue) => issue.message));
      }
      throw error;
    }
  }

  private asArray<T = unknown>(value: Prisma.JsonValue): T[] {
    return Array.isArray(value) ? (value as T[]) : [];
  }

  private serialize<
    T extends {
      options: Prisma.JsonValue;
      correctOptionIds: Prisma.JsonValue;
      source: Prisma.JsonValue;
    } & Record<string, unknown>,
  >(question: T) {
    return {
      ...question,
      options: this.asArray<StoredOption>(question.options),
      correctOptionIds: this.asArray<string>(question.correctOptionIds),
      source:
        question.source && typeof question.source === 'object' && !Array.isArray(question.source)
          ? question.source
          : {},
    };
  }
}

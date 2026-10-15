import {
  BadRequestException,
  Injectable,
  Logger,
  OnModuleDestroy,
  OnModuleInit,
} from '@nestjs/common';
import { ExamClassAnalysis, Prisma } from '@prisma/client';
import { randomUUID } from 'node:crypto';
import { PrismaService } from '../../../../database/prisma.service';
import { AssessmentService } from './assessment.service';
import {
  ClassReportAiInput,
  ClassReportAiService,
  makeTeacherFacingAnalysis,
} from './class-report-ai.service';

const LEASE_MS = 120_000;
const MAX_ATTEMPTS = 3;
type Prepared = Awaited<ReturnType<AssessmentService['prepareClassReportAnalysis']>>;
const json = (value: unknown): Prisma.InputJsonValue =>
  JSON.parse(JSON.stringify(value)) as Prisma.InputJsonValue;

@Injectable()
export class ExamClassAnalysisService implements OnModuleInit, OnModuleDestroy {
  private readonly logger = new Logger(ExamClassAnalysisService.name);
  private timer?: ReturnType<typeof setInterval>;
  private working = false;
  private stopped = false;

  constructor(
    private readonly prisma: PrismaService,
    private readonly assessment: AssessmentService,
    private readonly ai: ClassReportAiService,
  ) {}

  onModuleInit() {
    this.timer = setInterval(() => {
      void this.processNext();
    }, 3_000);
    this.timer.unref();
    void this.processNext();
  }

  onModuleDestroy() {
    this.stopped = true;
    if (this.timer) clearInterval(this.timer);
    // Any unfinished lease is recovered by another worker after it expires.
  }

  async getStatus(examId: string, teacherId: string, fresh = false) {
    const stored = await this.prisma.examClassAnalysis.findUnique({ where: { id: examId } });
    let current: Prepared;
    if (fresh || !stored) {
      current = await this.assessment.prepareClassReportAnalysis(examId, teacherId);
    } else {
      await this.assessment.assertTeacherExam(examId, teacherId);
      const input = stored.input as unknown as ClassReportAiInput;
      current = {
        input,
        version: stored.requestedVersion,
        canAnalyze: Number(input.summary?.submittedStudentCount ?? 0) > 0,
      };
    }
    return this.present(stored, current);
  }

  async request(examId: string, teacherId: string, refresh = false) {
    const current = await this.assessment.prepareClassReportAnalysis(examId, teacherId);
    let stored = await this.prisma.examClassAnalysis.findUnique({ where: { id: examId } });
    if (
      stored &&
      (['QUEUED', 'PROCESSING'].includes(stored.status) || (stored.result && !refresh))
    ) {
      return this.present(stored, current);
    }
    if (!current.canAnalyze)
      throw new BadRequestException('Cần ít nhất một bài đã nộp để phân tích.');
    const data = {
      teacherId,
      status: 'QUEUED',
      requestedVersion: current.version,
      input: json(current.input),
      requestedAt: new Date(),
      startedAt: null,
      leaseToken: null,
      leaseExpiresAt: null,
      attempts: 0,
      error: null,
    };
    if (!stored) {
      try {
        stored = await this.prisma.examClassAnalysis.create({ data: { id: examId, ...data } });
      } catch (error) {
        // Concurrent requests compete on the exam's primary key, not an in-memory flag.
        if (!(error instanceof Prisma.PrismaClientKnownRequestError) || error.code !== 'P2002')
          throw error;
        stored = await this.prisma.examClassAnalysis.findUniqueOrThrow({ where: { id: examId } });
      }
    } else {
      await this.prisma.examClassAnalysis.updateMany({
        where: { id: examId, status: stored.status, updatedAt: stored.updatedAt },
        data,
      });
      stored = await this.prisma.examClassAnalysis.findUniqueOrThrow({ where: { id: examId } });
    }
    // Only enqueue here. The timer processes the persisted snapshot independently of HTTP.
    return this.present(stored, current);
  }

  private present(stored: ExamClassAnalysis | null, current: Prepared) {
    return {
      status: stored?.status ?? 'NOT_STARTED',
      analysis: stored?.result ? makeTeacherFacingAnalysis(stored.result) : null,
      snapshot: stored?.resultSnapshot ?? null,
      hasNewData: Boolean(stored?.resultVersion && stored.resultVersion !== current.version),
      canAnalyze: current.canAnalyze,
      currentSubmittedStudentCount: current.input.summary.submittedStudentCount,
      requestedAt: stored?.requestedAt ?? null,
      startedAt: stored?.startedAt ?? null,
      completedAt: stored?.completedAt ?? null,
      error: stored?.error ?? null,
    };
  }

  async processNext(): Promise<void> {
    if (this.working || this.stopped) return;
    this.working = true;
    try {
      const now = new Date();
      await this.prisma.examClassAnalysis.updateMany({
        where: {
          status: 'PROCESSING',
          leaseExpiresAt: { lt: now },
          attempts: { gte: MAX_ATTEMPTS },
        },
        data: {
          status: 'FAILED',
          error: 'Phân tích bị gián đoạn. Vui lòng thử lại.',
          leaseToken: null,
          leaseExpiresAt: null,
        },
      });
      const eligible: Prisma.ExamClassAnalysisWhereInput = {
        OR: [
          { status: 'QUEUED' },
          { status: 'PROCESSING', leaseExpiresAt: { lt: now }, attempts: { lt: MAX_ATTEMPTS } },
        ],
      };
      const job = await this.prisma.examClassAnalysis.findFirst({
        where: eligible,
        orderBy: { requestedAt: 'asc' },
      });
      if (!job) return;
      const token = randomUUID();
      const claim = await this.prisma.examClassAnalysis.updateMany({
        where: { id: job.id, updatedAt: job.updatedAt, ...eligible },
        data: {
          status: 'PROCESSING',
          startedAt: now,
          leaseToken: token,
          leaseExpiresAt: new Date(now.getTime() + LEASE_MS),
          attempts: { increment: 1 },
        },
      });
      if (claim.count === 0) return;
      await this.run(job, token);
    } catch (error) {
      this.logger.error(
        `Không thể xử lý hàng đợi phân tích: ${error instanceof Error ? error.message : String(error)}`,
      );
    } finally {
      this.working = false;
    }
  }

  private async run(job: ExamClassAnalysis, token: string) {
    const owned = { id: job.id, status: 'PROCESSING', leaseToken: token };
    try {
      // Ownership is checked again before sending the queued snapshot to the provider.
      await this.assessment.assertTeacherExam(job.id, job.teacherId);
      const input = job.input as unknown as ClassReportAiInput;
      const result = await this.ai.analyze(input);
      await this.prisma.examClassAnalysis.updateMany({
        where: { ...owned, leaseExpiresAt: { gt: new Date() } },
        data: {
          status: 'READY',
          result: json(result),
          resultVersion: job.requestedVersion,
          resultSnapshot: json({ ...input.exam, ...input.summary, questions: input.questions }),
          completedAt: new Date(),
          error: null,
          leaseToken: null,
          leaseExpiresAt: null,
        },
      });
    } catch (error) {
      this.logger.warn(
        `Phân tích bài ${job.id} thất bại: ${error instanceof Error ? error.message : String(error)}`,
      );
      await this.prisma.examClassAnalysis.updateMany({
        where: { ...owned, leaseExpiresAt: { gt: new Date() } },
        data: {
          status: 'FAILED',
          error: 'Chưa thể hoàn tất phân tích AI. Vui lòng thử lại.',
          leaseToken: null,
          leaseExpiresAt: null,
        },
      });
    }
  }
}

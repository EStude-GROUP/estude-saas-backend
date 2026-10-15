import { summarizePublishedResults } from '../../domain/internal-results';
import {
  BadRequestException,
  ConflictException,
  ForbiddenException,
  Injectable,
  NotFoundException,
  Optional,
} from '@nestjs/common';
import { Gradebook, GradeEvaluationStatus, GradeItem, GradeItemStatus, Prisma } from '@prisma/client';
import { Workbook } from 'exceljs';
import { randomUUID } from 'node:crypto';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { PrismaService } from '../../../../database/prisma.service';
import { ReviewLegacyPurposeDto, BulkSaveGradeRecordsDto, ConfigureGradebookDto, CreateManualGradeItemDto, GradebookScopeDto, MapGradeSlotDto, SaveGradeRecordDto, SaveManualStudentGradeDto } from '../dto/gradebook.dto';
import { UnifiedGradebookService } from './unified-gradebook.service';
import { submissionWindow } from '../../../assignments/domain/assignment-rules';
import { officialSlotKeys, projectOfficialSlots } from '../../domain/unified-grade-projection';
import {
  annualOutcome,
  AssessmentMode,
  GradeMarks,
  GradePolicy,
  learningLevel,
  regularCount,
  semesterOutcome,
} from '../../domain/grade-calculation';

const alive = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
const policyOf = (book: Gradebook): GradePolicy => ({
  assessmentMode: book.assessmentMode as AssessmentMode,
  annualPeriods: book.annualPeriods,
  specialized: book.specialized,
});
const MAX_GRADE_IMPORT_ROWS = 500;

function gradeColumns(book: Gradebook): string[] {
  const regular = regularCount(policyOf(book));
  return [
    'Tài khoản',
    'Họ và tên',
    ...Array.from({ length: regular }, (_, index) =>
      book.specialized && index === regular - 1 ? 'Chuyên đề' : `TX ${index + 1}`,
    ),
    'Giữa kỳ',
    'Cuối kỳ',
    'Nhận xét',
  ];
}

function excelText(value: unknown): string {
  if (value === null || value === undefined) return '';
  if (typeof value === 'string' || typeof value === 'number') return String(value).trim();
  throw new Error('Không dùng công thức hoặc ô có định dạng phức tạp trong tệp điểm');
}

function excelMark(value: unknown, mode: AssessmentMode): GradeMarks['midterm'] {
  const text = excelText(value);
  if (!text) return null;
  if (mode === 'COMMENT') {
    if (['Đạt', 'Dat', 'PASS'].includes(text)) return 'PASS';
    if (['Chưa đạt', 'Chua dat', 'FAIL'].includes(text)) return 'FAIL';
    throw new Error('Chỉ nhập Đạt hoặc Chưa đạt');
  }
  const number = Number(text.replace(',', '.'));
  if (!Number.isFinite(number) || number < 0 || number > 10 || Math.abs(number * 10 - Math.round(number * 10)) > 1e-8) {
    throw new Error('Điểm phải từ 0 đến 10, tối đa một chữ số thập phân');
  }
  return number;
}

@Injectable()
export class GradebookService {
  constructor(private readonly prisma: PrismaService, @Optional() private readonly unified?: UnifiedGradebookService) {}

  private transaction<T>(work: (tx: Prisma.TransactionClient) => Promise<T>): Promise<T> {
    return this.prisma.$transaction(work).catch((error: unknown) => {
      if (
        error instanceof Prisma.PrismaClientKnownRequestError &&
        ['P2002', 'P2034'].includes(error.code)
      ) {
        throw new ConflictException(
          'Sổ điểm hoặc học kỳ vừa được người khác cập nhật. Vui lòng tải lại',
        );
      }
      throw error;
    });
  }

  private async scope(actor: AuthenticatedUser, scope: GradebookScopeDto & { courseOfferingId?: string | null }, write = false) {
    if (scope.courseOfferingId) throw new NotFoundException('Bảng kết quả lớp môn học chưa được chuyển đổi');
    const [schoolClass, term, subject] = await Promise.all([
      this.prisma.schoolClass.findFirst({ where: { id: scope.classId, ...alive } }),
      this.prisma.term.findFirst({ where: { id: scope.termId, ...alive } }),
      this.prisma.subject.findFirst({ where: { id: scope.subjectId, ...alive } }),
    ]);
    if (!schoolClass || !term || !subject)
      throw new NotFoundException('Không tìm thấy lớp, học kỳ hoặc môn học');
    if (schoolClass.academicYearId !== term.academicYearId)
      throw new BadRequestException('Lớp và học kỳ phải thuộc cùng năm học');
    const year = await this.prisma.academicYear.findFirst({
      where: { id: term.academicYearId, ...alive },
    });
    if (!year) throw new NotFoundException('Không tìm thấy năm học');
    if (
      write &&
      (!schoolClass.isActive ||
        year.status === 'COMPLETED' ||
        term.status === 'LOCKED')
    ) {
      throw new BadRequestException('Lớp, năm học hoặc học kỳ đã kết thúc/khóa');
    }
    if (actor.role !== UserRole.ADMIN) {
      const assignment =
        actor.role === UserRole.TEACHER &&
        (await this.prisma.subjectTeacherAssignment.findFirst({
          where: {
            classId: scope.classId,
            subjectId: scope.subjectId,
            teacherId: actor.id,
            isActive: true,
            ...alive,
          },
        }));
      if (!assignment) throw new ForbiddenException('Bạn không được phân công môn học của lớp này');
    }
    return { schoolClass, term, subject, year };
  }

  // Touch the same term document as the lock operation: Mongo transactions detect
  // concurrent closure, preventing an in-flight edit from committing after a lock.
  private async touchTerm(tx: Prisma.TransactionClient, termId: string, plan = false) {
    const result = await tx.term.updateMany({
      where: { id: termId, status: { in: plan ? ['ACTIVE', 'UPCOMING'] : ['ACTIVE', 'COMPLETED'] }, ...alive },
      data: { gradeRevision: { increment: 1 } },
    });
    if (result.count !== 1)
      throw new ConflictException('Học kỳ đã khóa hoặc kết thúc. Vui lòng tải lại');
  }

  async getBook(actor: AuthenticatedUser, scope: GradebookScopeDto) {
    const context = await this.scope(actor, scope);
    const book = await this.prisma.gradebook.findUnique({
      where: { classId_subjectId_termId: scope },
    });
    if (book?.courseOfferingId) throw new NotFoundException('Bảng kết quả lớp môn học chưa được chuyển đổi');
    const [enrollments, records, items, mappings, comments, pendingItems] = await Promise.all([
      this.prisma.classStudentEnrollment.findMany({
        where: { classId: scope.classId, ...alive },
        include: { student: { select: { id: true, fullName: true, accountName: true } } },
      }),
      book ? this.prisma.studentGradeRecord.findMany({ where: { gradebookId: book.id } }) : [],
      book ? this.prisma.gradeItem.findMany({ where: { gradebookId: book.id }, orderBy: { createdAt: 'asc' } }) : [],
      book ? this.prisma.gradeSlotMapping.findMany({ where: { gradebookId: book.id } }) : [],
      book ? this.prisma.gradebookStudentComment.findMany({ where: { gradebookId: book.id } }) : [],
      this.prisma.gradeItem.findMany({ where: {
        classId: scope.classId, subjectId: scope.subjectId, termId: scope.termId,
        gradebookId: null, status: GradeItemStatus.PENDING_GRADEBOOK_CONFIGURATION,
      }, select: { id: true } }),
    ]);
    const grades = items.length ? await this.prisma.studentGrade.findMany({
      where: { gradeItemId: { in: items.map((item) => item.id) } },
    }) : [];
    const assignmentIds = items.filter((item) => item.sourceType === 'ASSIGNMENT' && item.sourceId)
      .map((item) => item.sourceId!);
    const [assignmentSources, assignmentRecipients, assignmentSubmissions] = assignmentIds.length
      ? await Promise.all([
        this.prisma.assignment.findMany({ where: { id: { in: assignmentIds } },
          select: { id: true, availableFrom: true, dueAt: true, cutoffAt: true, allowLateSubmission: true } }),
        this.prisma.assignmentRecipient.findMany({ where: { assignmentId: { in: assignmentIds } },
          select: { assignmentId: true, studentId: true, excusedAt: true } }),
        this.prisma.submission.findMany({ where: { assignmentId: { in: assignmentIds } },
          select: { assignmentId: true, studentId: true } }),
      ]) : [[], [], []];
    const now = new Date();
    return {
      ...context,
      book,
      pendingGradeItemCount: pendingItems.length,
      requiredRegular: book && book.resultMode !== 'INTERNAL' ? regularCount(policyOf(book)) : null,
      items: items.map((item) => ({ ...item, officialSlot: mappings.find((mapping) => mapping.gradeItemId === item.id)?.slotKey ?? null })),
      students: enrollments
        .map(({ student, isActive }) => {
          const legacy = records.find((item) => item.studentId === student.id) ?? null;
          const projection = book ? projectOfficialSlots(policyOf(book), mappings, items, grades, student.id) : null;
          const comment = comments.find((item) => item.studentId === student.id);
          const record = projection && (mappings.length > 0 || comment) ? {
            marks: projection.marks, comment: comment?.comment ?? '',
            updatedAt: comment?.updatedAt ?? new Date(0),
          } : legacy;
          return {
            ...student,
            isActive,
            record,
            internalGroups: summarizePublishedResults(items.map((item) => {
              const grade = grades.find((g) => g.studentId === student.id && g.gradeItemId === item.id);
              return { id: item.id, assessmentPurpose: item.assessmentPurpose, evaluationStatus: grade?.publishedEvaluationStatus ?? 'NOT_GRADED',
                score: book?.assessmentMode === 'COMMENT' ? null : grade?.publishedRawScore ?? null, maxScore: grade?.maxScoreSnapshot ?? item.maxScore,
                assessment: grade?.publishedAssessmentValue ?? null, publishedAt: grade?.publishedAt ?? null };
            })),
            itemGrades: [
              ...grades.filter((grade) => grade.studentId === student.id),
              ...items.flatMap((item) => {
                if (item.sourceType !== 'ASSIGNMENT' || !item.sourceId ||
                  grades.some((grade) => grade.gradeItemId === item.id && grade.studentId === student.id)) return [];
                const recipient = assignmentRecipients.find((row) => row.assignmentId === item.sourceId && row.studentId === student.id);
                const source = assignmentSources.find((row) => row.id === item.sourceId);
                if (!recipient || !source) return [];
                const submitted = assignmentSubmissions.some((row) => row.assignmentId === item.sourceId && row.studentId === student.id);
                const evaluationStatus = recipient.excusedAt ? 'EXCUSED' : !submitted &&
                  submissionWindow(source, now) === 'CLOSED' ? 'MISSING' : 'NOT_GRADED';
                return [{ id: `derived:${item.id}:${student.id}`, gradeItemId: item.id,
                  studentId: student.id, evaluationStatus, publicationStatus: 'DRAFT' as const,
                  rawScore: null, assessmentValue: null, maxScoreSnapshot: item.maxScore,
                  sourceAttemptId: null, publishedRawScore: null, publishedAssessmentValue: null,
                  publishedEvaluationStatus: null, publishedSourceAttemptId: null,
                  publishedAt: null, derived: true }];
              }),
            ],
            outcome: book
              ? semesterOutcome(policyOf(book), (record?.marks as unknown as GradeMarks) ?? null)
              : null,
          };
        })
        .sort((a, b) => a.fullName.localeCompare(b.fullName, 'vi')),
    };
  }

  async exportImportTemplate(actor: AuthenticatedUser, id: string): Promise<Buffer> {
    const book = await this.prisma.gradebook.findUnique({ where: { id } });
    if (!book) throw new NotFoundException('Chưa cấu hình sổ điểm');
    if (book.resultMode === 'INTERNAL') throw new BadRequestException('Bảng kết quả nội bộ sử dụng điểm từng hoạt động; không dùng cột TX/GK/CK');
    const view = await this.getBook(actor, book);
    const workbook = new Workbook();
    const worksheet = workbook.addWorksheet('Bảng điểm');
    const columns = gradeColumns(book);
    worksheet.addRow(columns);
    worksheet.getRow(1).font = { bold: true, color: { argb: 'FFFFFFFF' } };
    worksheet.getRow(1).fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: 'FF2269EF' } };
    worksheet.views = [{ state: 'frozen', xSplit: 2, ySplit: 1 }];
    worksheet.autoFilter = { from: { row: 1, column: 1 }, to: { row: 1, column: columns.length } };
    worksheet.getColumn(1).width = 20;
    worksheet.getColumn(1).numFmt = '@';
    worksheet.getColumn(2).width = 30;
    for (let column = 3; column < columns.length; column += 1) worksheet.getColumn(column).width = 14;
    worksheet.getColumn(columns.length).width = 36;
    for (const student of view.students) {
      const marks = (student.record?.marks as unknown as GradeMarks | undefined) ?? null;
      const format = (value: GradeMarks['midterm']): string | number | null =>
        value === 'PASS' ? 'Đạt' : value === 'FAIL' ? 'Chưa đạt' : value;
      worksheet.addRow([
        student.accountName,
        student.fullName,
        ...Array.from({ length: regularCount(policyOf(book)) }, (_, index) => format(marks?.regular[index] ?? null)),
        format(marks?.midterm ?? null),
        format(marks?.final ?? null),
        student.record?.comment ?? '',
      ]);
    }
    const metadata = workbook.addWorksheet('Thông tin sổ điểm');
    metadata.addRow(['ESTUDE_GRADEBOOK_V1']);
    metadata.addRow([book.id]);
    metadata.addRow([book.revision]);
    metadata.addRow([book.classId]);
    metadata.addRow([book.subjectId]);
    metadata.addRow([book.termId]);
    metadata.state = 'veryHidden';
    return Buffer.from(await workbook.xlsx.writeBuffer());
  }

  async previewImport(actor: AuthenticatedUser, id: string, file: Express.Multer.File | undefined) {
    if (!file || !file.originalname.toLowerCase().endsWith('.xlsx')) {
      throw new BadRequestException('Vui lòng chọn tệp Excel .xlsx');
    }
    if (!file.buffer || file.buffer.length > 5 * 1024 * 1024) {
      throw new BadRequestException('Tệp Excel không hợp lệ hoặc vượt quá 5 MB');
    }
    const book = await this.prisma.gradebook.findUnique({ where: { id } });
    if (!book) throw new NotFoundException('Chưa cấu hình sổ điểm');
    if (book.resultMode === 'INTERNAL') throw new BadRequestException('Bảng kết quả nội bộ sử dụng điểm từng hoạt động; không dùng cột TX/GK/CK');
    await this.scope(actor, book, true);
    const view = await this.getBook(actor, book);
    const workbook = new Workbook();
    try {
      await workbook.xlsx.load(file.buffer as unknown as ArrayBuffer);
    } catch {
      throw new BadRequestException('Không thể đọc tệp Excel. Hãy dùng tệp mẫu .xlsx');
    }
    const worksheet = workbook.getWorksheet('Bảng điểm');
    const metadata = workbook.getWorksheet('Thông tin sổ điểm');
    if (!worksheet || !metadata) throw new BadRequestException('Tệp Excel không đúng mẫu sổ điểm');
    const identity = [
      'ESTUDE_GRADEBOOK_V1', book.id, String(book.revision), book.classId, book.subjectId, book.termId,
    ];
    if (identity.some((value, index) => {
      const cell = metadata.getCell(index + 1, 1).value;
      return (typeof cell === 'string' || typeof cell === 'number' ? String(cell) : '') !== value;
    })) {
      throw new ConflictException('Tệp mẫu không còn khớp với sổ điểm hiện tại. Hãy tải lại tệp mẫu');
    }
    const columns = gradeColumns(book);
    if (columns.some((value, index) => worksheet.getCell(1, index + 1).value !== value)) {
      throw new BadRequestException('Các cột Excel đã thay đổi. Hãy dùng đúng tệp mẫu');
    }
    if (worksheet.rowCount - 1 > MAX_GRADE_IMPORT_ROWS) {
      throw new BadRequestException(`Chỉ import tối đa ${MAX_GRADE_IMPORT_ROWS} học sinh mỗi lần`);
    }
    const students = new Map(view.students.map((student) => [student.accountName, student]));
    const seen = new Set<string>();
    const errors: Array<{ row: number; message: string }> = [];
    const rows: Array<{ row: number; studentId: string; fullName: string; accountName: string; marks: GradeMarks; comment: string }> = [];
    for (let rowNumber = 2; rowNumber <= worksheet.rowCount; rowNumber += 1) {
      const row = worksheet.getRow(rowNumber);
      try {
        const accountName = excelText(row.getCell(1).value);
        if (!accountName) {
          if (Array.from({ length: columns.length - 1 }, (_, index) => row.getCell(index + 2).value)
            .some((value) => value !== null && value !== undefined && value !== '')) {
            throw new Error('Thiếu tài khoản học sinh');
          }
          continue;
        }
        if (seen.has(accountName)) throw new Error('Tài khoản học sinh bị lặp trong tệp');
        seen.add(accountName);
        const student = students.get(accountName);
        if (!student) throw new Error('Học sinh không thuộc lớp đang học');
        if (excelText(row.getCell(2).value) !== student.fullName) {
          throw new Error('Họ tên không khớp với tài khoản học sinh');
        }
        const count = regularCount(policyOf(book));
        const mode = book.assessmentMode as AssessmentMode;
        const marks: GradeMarks = {
          regular: Array.from({ length: count }, (_, index) => excelMark(row.getCell(index + 3).value, mode)),
          midterm: excelMark(row.getCell(count + 3).value, mode),
          final: excelMark(row.getCell(count + 4).value, mode),
        };
        const comment = excelText(row.getCell(count + 5).value);
        if (comment.length > 2000) throw new Error('Nhận xét tối đa 2000 ký tự');
        semesterOutcome(policyOf(book), marks);
        const existingMarks = (student.record?.marks as unknown as GradeMarks | undefined) ?? null;
        if (JSON.stringify(existingMarks) !== JSON.stringify(marks) || (student.record?.comment ?? '') !== comment) {
          if ([...marks.regular, marks.midterm, marks.final].every((mark) => mark === null) && !comment && !student.record) continue;
          rows.push({ row: rowNumber, studentId: student.id, fullName: student.fullName, accountName, marks, comment });
        }
      } catch (error) {
        errors.push({ row: rowNumber, message: error instanceof Error ? error.message : 'Dữ liệu không hợp lệ' });
      }
    }
    return { revision: book.revision, totalRows: seen.size, changedRows: rows.length, rows, errors };
  }

  private async ensureCompatibilitySlots(
    tx: Prisma.TransactionClient, book: Gradebook, actor: AuthenticatedUser, rows: GradeMarks[],
  ): Promise<Map<string, GradeItem>> {
    if (!this.unified) throw new ConflictException('Unified Gradebook chưa sẵn sàng');
    const keys = officialSlotKeys(policyOf(book));
    const mappings = await tx.gradeSlotMapping.findMany({ where: { gradebookId: book.id } });
    const items = mappings.length ? await tx.gradeItem.findMany({
      where: { id: { in: mappings.map((mapping) => mapping.gradeItemId) } },
    }) : [];
    const result = new Map<string, GradeItem>();
    for (const slotKey of keys) {
      const mapping = mappings.find((row) => row.slotKey === slotKey);
      const item = items.find((row) => row.id === mapping?.gradeItemId);
      if (mapping && (!item || item.sourceType !== 'MANUAL'))
        throw new ConflictException('Điểm có nguồn Assignment/Exam chỉ được sửa tại hoạt động gốc');
      if (item) { result.set(slotKey, item); continue; }
      const index = keys.indexOf(slotKey);
      const hasMark = rows.some((row) => [...row.regular, row.midterm, row.final][index] !== null);
      if (!hasMark) continue;
      const schoolClass = await tx.schoolClass.findUniqueOrThrow({ where: { id: book.classId } });
      const created = await tx.gradeItem.create({ data: {
        gradebookId: book.id, classId: book.classId, subjectId: book.subjectId,
        academicYearId: schoolClass.academicYearId, termId: book.termId,
        sourceType: 'MANUAL', sourceKey: `MANUAL:${book.id}:${slotKey}`,
        title: slotKey, maxScore: 10, status: GradeItemStatus.ACTIVE,
        createdById: actor.id,
      } });
      await tx.gradeSlotMapping.create({ data: {
        gradebookId: book.id, gradeItemId: created.id, slotKey, mappedById: actor.id,
      } });
      await tx.gradeRecordAudit.create({ data: {
        gradebookId: book.id, gradeItemId: created.id, sourceType: 'MANUAL',
        action: 'MANUAL_SLOT_CREATED', actorId: actor.id,
        before: {}, after: { slotKey, maxScore: 10 },
      } });
      result.set(slotKey, created);
    }
    return result;
  }

  private async writeCompatibilityRow(
    tx: Prisma.TransactionClient, book: Gradebook, actor: AuthenticatedUser,
    slotItems: Map<string, GradeItem>, studentId: string, marks: GradeMarks, comment: string,
  ) {
    if (!this.unified) throw new ConflictException('Unified Gradebook chưa sẵn sàng');
    const keys = officialSlotKeys(policyOf(book));
    const values = [...marks.regular, marks.midterm, marks.final];
    const oldGrades = slotItems.size ? await tx.studentGrade.findMany({ where: {
      studentId, gradeItemId: { in: [...slotItems.values()].map((item) => item.id) },
    } }) : [];
    for (const [index, slotKey] of keys.entries()) {
      const item = slotItems.get(slotKey);
      if (!item) continue;
      const value = values[index];
      if (value === null && !oldGrades.some((grade) => grade.gradeItemId === item.id)) continue;
      await this.unified.setGrade(tx, {
        item, studentId,
        evaluationStatus: value === null ? GradeEvaluationStatus.NOT_GRADED : GradeEvaluationStatus.GRADED,
        rawScore: typeof value === 'number' ? value : null,
        assessmentValue: value === 'PASS' || value === 'FAIL' ? value : null,
        actorId: actor.id, publish: true, reason: 'LEGACY_WEB_COMPATIBILITY_INPUT',
      });
    }
    const key = { gradebookId_studentId: { gradebookId: book.id, studentId } };
    const previous = await tx.gradebookStudentComment.findUnique({ where: key });
    const normalized = comment.trim();
    if (previous?.comment !== normalized && (normalized || previous)) {
      await tx.gradebookStudentComment.upsert({ where: key,
        create: { gradebookId: book.id, studentId, comment: normalized, updatedById: actor.id },
        update: { comment: normalized, updatedById: actor.id },
      });
      await tx.gradeRecordAudit.create({ data: {
        gradebookId: book.id, studentId, actorId: actor.id, action: 'GRADEBOOK_COMMENT_CHANGED',
        before: { comment: previous?.comment ?? '' }, after: { comment: normalized },
      } });
    }
    return { marks, comment: normalized, updatedAt: new Date() };
  }

  async saveBulkRecords(actor: AuthenticatedUser, id: string, dto: BulkSaveGradeRecordsDto) {
    if (!Array.isArray(dto.records) || dto.records.length === 0 || dto.records.length > MAX_GRADE_IMPORT_ROWS) {
      throw new BadRequestException(`Mỗi lần nhập từ 1 đến ${MAX_GRADE_IMPORT_ROWS} học sinh`);
    }
    const book = await this.prisma.gradebook.findUnique({ where: { id } });
    if (!book) throw new NotFoundException('Chưa cấu hình sổ điểm');
    if (book.resultMode === 'INTERNAL') throw new BadRequestException('Bảng kết quả nội bộ sử dụng điểm từng hoạt động; không dùng cột TX/GK/CK');
    if (book.revision !== dto.revision) throw new ConflictException('Sổ điểm đã thay đổi. Hãy tải lại trước khi nhập');
    await this.scope(actor, book, true);
    const studentIds = dto.records.map((record) => record.studentId);
    if (new Set(studentIds).size !== studentIds.length) throw new BadRequestException('Danh sách học sinh bị lặp');
    const enrolledCount = await this.prisma.classStudentEnrollment.count({
      where: { classId: book.classId, studentId: { in: studentIds }, isActive: true, ...alive },
    });
    if (enrolledCount !== studentIds.length) throw new BadRequestException('Có học sinh không thuộc lớp đang học');
    for (const record of dto.records) {
      try {
        semesterOutcome(policyOf(book), record.marks);
      } catch (error) {
        throw new BadRequestException((error as Error).message);
      }
      if (typeof record.comment !== 'string' || record.comment.length > 2000) {
        throw new BadRequestException('Nhận xét tối đa 2000 ký tự');
      }
    }
    return this.transaction(async (tx) => {
      await this.touchTerm(tx, book.termId);
      const changed = await tx.gradebook.updateMany({
        where: { id, revision: dto.revision },
        data: { revision: { increment: 1 }, updatedById: actor.id },
      });
      if (changed.count !== 1) throw new ConflictException('Sổ điểm đã thay đổi. Hãy tải lại trước khi nhập');
      const slotItems = await this.ensureCompatibilitySlots(tx, book, actor,
        dto.records.map((record) => record.marks));
      for (const item of dto.records)
        await this.writeCompatibilityRow(tx, book, actor, slotItems, item.studentId, item.marks, item.comment);
      return { count: dto.records.length, revision: dto.revision + 1 };
    });
  }

  async configure(actor: AuthenticatedUser, dto: ConfigureGradebookDto) {
    if (actor.role !== UserRole.ADMIN)
      throw new ForbiddenException('Chỉ quản trị viên được cấu hình sổ điểm');
    const scope = { classId: dto.classId, subjectId: dto.subjectId, termId: dto.termId };
    await this.scope(actor, scope, true);
    if (dto.assessmentMode === 'COMMENT' && dto.specialized)
      throw new BadRequestException('Môn nhận xét không có cột điểm chuyên đề');
    return this.transaction(async (tx) => {
      const existing = await tx.gradebook.findUnique({
        where: { classId_subjectId_termId: scope },
      });
      if ((existing?.revision ?? 0) !== dto.revision)
        throw new ConflictException('Sổ điểm đã thay đổi. Vui lòng tải lại');
      if (existing?.courseOfferingId) throw new ConflictException('Bảng kết quả lớp môn học chưa được chuyển đổi');
      const resultMode = dto.resultMode ?? (existing ? existing.resultMode ?? 'LEGACY' : 'INTERNAL');
      const annualPeriods = dto.annualPeriods ?? 35, specialized = dto.specialized ?? false;
      if (existing && (existing.resultMode ?? 'LEGACY') === resultMode && existing.assessmentMode === dto.assessmentMode &&
        existing.annualPeriods === annualPeriods && existing.specialized === specialized) return existing;
      await this.touchTerm(tx, dto.termId, true);
      const otherTermBooks = await tx.gradebook.findMany({
        where: { classId: dto.classId, subjectId: dto.subjectId, termId: { not: dto.termId } },
      });
      if (
        resultMode === 'LEGACY' && otherTermBooks.some(
          (book) =>
            book.assessmentMode !== dto.assessmentMode || book.annualPeriods !== dto.annualPeriods,
        )
      )
        throw new BadRequestException(
          'Hai học kỳ của môn học phải thống nhất hình thức đánh giá và số tiết/năm',
        );
      const data = {
        assessmentMode: dto.assessmentMode,
        annualPeriods, specialized, resultMode, policyVersion: 1,
        updatedById: actor.id,
      };
      if (existing) {
        if ((await tx.studentGradeRecord.count({ where: { gradebookId: existing.id } })) ||
          (await tx.gradeItem.count({ where: { gradebookId: existing.id } })) ||
          (await tx.gradeSlotMapping.count({ where: { gradebookId: existing.id } })))
          throw new ConflictException('Đã nhập điểm; không được thay đổi kế hoạch đánh giá');
        const updated = await tx.gradebook.update({
          where: { id: existing.id },
          data: { ...data, revision: { increment: 1 } },
        });
        if (this.unified) await this.unified.reconcileConfiguredBook(tx, updated);
        return updated;
      }
      const created = await tx.gradebook.create({ data: { ...scope, ...data } });
      if (this.unified) await this.unified.reconcileConfiguredBook(tx, created);
      return created;
    });
  }

  async saveRecord(actor: AuthenticatedUser, id: string, dto: SaveGradeRecordDto) {
    const book = await this.prisma.gradebook.findUnique({ where: { id } });
    if (!book) throw new NotFoundException('Chưa cấu hình sổ điểm');
    if (book.resultMode === 'INTERNAL') throw new BadRequestException('Bảng kết quả nội bộ sử dụng điểm từng hoạt động; không dùng cột TX/GK/CK');
    if (book.revision !== dto.revision)
      throw new ConflictException('Sổ điểm đã thay đổi. Vui lòng tải lại');
    await this.scope(actor, book, true);
    try {
      semesterOutcome(policyOf(book), dto.marks);
    } catch (error) {
      throw new BadRequestException((error as Error).message);
    }
    const enrollment = await this.prisma.classStudentEnrollment.findFirst({
      where: { classId: book.classId, studentId: dto.studentId, isActive: true, ...alive },
    });
    if (!enrollment) throw new BadRequestException('Học sinh không thuộc danh sách lớp đang học');
    return this.transaction(async (tx) => {
      await this.touchTerm(tx, book.termId);
      const changed = await tx.gradebook.updateMany({
        where: { id, revision: dto.revision },
        data: { revision: { increment: 1 }, updatedById: actor.id },
      });
      if (changed.count !== 1)
        throw new ConflictException('Sổ điểm đã thay đổi. Tải lại trước khi lưu để tránh ghi đè');
      const slotItems = await this.ensureCompatibilitySlots(tx, book, actor, [dto.marks]);
      const record = await this.writeCompatibilityRow(tx, book, actor, slotItems,
        dto.studentId, dto.marks, dto.comment);
      return {
        record,
        revision: dto.revision + 1,
        outcome: semesterOutcome(policyOf(book), dto.marks),
      };
    });
  }

  async createManualItem(actor: AuthenticatedUser, id: string, dto: CreateManualGradeItemDto) {
    const book = await this.prisma.gradebook.findUnique({ where: { id } });
    if (!book) throw new NotFoundException('Chưa cấu hình sổ điểm');
    const context = await this.scope(actor, book, true);
    if (!['ACTIVE', 'UPCOMING'].includes(context.term.status)) throw new ConflictException('Học kỳ đã kết thúc; không tạo hoạt động đánh giá mới');
    const title = dto.title?.trim();
    if (!title || title.length < 2 || !Number.isFinite(dto.maxScore) || dto.maxScore <= 0 || dto.maxScore > 1000)
      throw new BadRequestException('Tên hoặc thang điểm hoạt động không hợp lệ');
    return this.transaction(async (tx) => {
      await this.touchTerm(tx, book.termId, true);
      const item = await tx.gradeItem.create({ data: {
        gradebookId: id, classId: book.classId, subjectId: book.subjectId,
        academicYearId: context.year.id, termId: book.termId,
        sourceType: 'MANUAL', sourceKey: `MANUAL:${randomUUID()}`,
        assessmentPurpose: dto.assessmentPurpose ?? 'REGULAR', attemptPolicy: 'HIGHEST_FINALIZED', policyVersion: 1,
        title, maxScore: dto.maxScore, status: GradeItemStatus.ACTIVE, createdById: actor.id,
      } });
      await tx.gradebook.update({ where: { id }, data: { revision: { increment: 1 }, updatedById: actor.id } });
      await tx.gradeRecordAudit.create({ data: {
        gradebookId: id, gradeItemId: item.id, sourceType: 'MANUAL', action: 'MANUAL_ITEM_CREATED',
        actorId: actor.id, before: {}, after: { title, maxScore: item.maxScore },
      } });
      return item;
    });
  }

  async saveManualGrade(actor: AuthenticatedUser, id: string, itemId: string, dto: SaveManualStudentGradeDto) {
    if (!this.unified) throw new ConflictException('Unified Gradebook chưa sẵn sàng');
    const book = await this.prisma.gradebook.findUnique({ where: { id } });
    if (!book) throw new NotFoundException('Chưa cấu hình sổ điểm');
    const context = await this.scope(actor, book, true);
    const item = await this.prisma.gradeItem.findUnique({ where: { id: itemId } });
    if (!item || item.gradebookId !== id) throw new NotFoundException('Không tìm thấy GradeItem');
    if (context.term.status === 'COMPLETED' && item.createdAt > context.term.endsAt) throw new ConflictException('Chỉ chấm các hoạt động đã phát sinh trong học kỳ');
    if (item.sourceType !== 'MANUAL') throw new ForbiddenException('Điểm nguồn phải sửa tại Assignment hoặc Exam');
    const reason = dto.reason?.trim();
    if (!reason) throw new BadRequestException('Cần lý do thay đổi điểm');
    if (dto.evaluationStatus === GradeEvaluationStatus.GRADED) {
      if (book.assessmentMode === 'NUMERIC' && (dto.score === null || dto.score === undefined || dto.assessment))
        throw new BadRequestException('Môn điểm số cần điểm số và không nhận đánh giá chữ');
      if (book.assessmentMode === 'COMMENT' &&
        ((dto.score !== null && dto.score !== undefined) || !dto.assessment))
        throw new BadRequestException('Môn nhận xét cần Đạt/Chưa đạt và không nhận điểm số');
    }
    const enrollment = await this.prisma.classStudentEnrollment.findFirst({
      where: { classId: book.classId, studentId: dto.studentId, ...alive },
    });
    if (!enrollment) throw new BadRequestException('Học sinh không thuộc lịch sử lớp này');
    return this.transaction(async (tx) => {
      await this.touchTerm(tx, book.termId);
      const grade = await this.unified!.setGrade(tx, {
        item, studentId: dto.studentId, evaluationStatus: dto.evaluationStatus,
        rawScore: dto.score ?? null, assessmentValue: dto.assessment ?? null,
        actorId: actor.id, publish: dto.publish, feedback: dto.feedback, reason,
      });
      await tx.gradebook.update({ where: { id }, data: { revision: { increment: 1 }, updatedById: actor.id } });
      return grade;
    });
  }

  async reviewLegacyPurpose(actor: AuthenticatedUser, id: string, itemId: string, dto: ReviewLegacyPurposeDto) {
    if (actor.role !== UserRole.ADMIN) throw new ForbiddenException('Chỉ quản trị viên được xác nhận mục đích dữ liệu cũ');
    const book = await this.prisma.gradebook.findUnique({ where: { id } });
    if (!book) throw new NotFoundException('Không tìm thấy bảng kết quả');
    await this.scope(actor, book, true);
    const reason = dto.reason.trim();
    if (reason.length < 3) throw new BadRequestException('Cần nhập lý do xác nhận dữ liệu cũ');
    return this.transaction(async (tx) => {
      await this.touchTerm(tx, book.termId);
      const item = await tx.gradeItem.findUnique({ where: { id: itemId } });
      if (!item || item.gradebookId !== id || item.courseOfferingId) throw new NotFoundException('Không tìm thấy hoạt động thuộc bảng kết quả');
      if (item.revision !== dto.revision) throw new ConflictException('Hoạt động vừa thay đổi; hãy tải lại');
      if (item.assessmentPurpose && item.assessmentPurpose !== 'LEGACY_REVIEW') throw new ConflictException('Mục đích đã được xác định; không thay đổi âm thầm sau khi giao bài');
      if (item.sourceType === 'EXAM' && item.sourceId) {
        const source = await tx.exam.findUnique({ where: { id: item.sourceId } });
        if (!source || source.courseOfferingId || source.classId !== item.classId || source.subjectId !== item.subjectId || source.termId !== item.termId)
          throw new ConflictException('Nguồn bài kiểm tra không khớp ngữ cảnh; cần rà soát riêng');
        await tx.exam.update({ where: { id: source.id }, data: { assessmentPurpose: dto.assessmentPurpose } });
      } else if (item.sourceType === 'ASSIGNMENT' && item.sourceId) {
        const source = await tx.assignment.findUnique({ where: { id: item.sourceId }, include: { lesson: { select: { topic: { select: { classId: true, subjectId: true } } } } } });
        if (!source || source.courseOfferingId || source.termId !== item.termId || source.lesson.topic.classId !== item.classId || source.lesson.topic.subjectId !== item.subjectId)
          throw new ConflictException('Nguồn bài tập không khớp ngữ cảnh; cần rà soát riêng');
        await tx.assignment.update({ where: { id: source.id }, data: { assessmentPurpose: dto.assessmentPurpose } });
      } else if (item.sourceType === 'LEGACY') throw new ConflictException('Cột điểm tổng hợp cũ không đủ bằng chứng để chuyển thành điểm một hoạt động');
      const updated = await tx.gradeItem.update({ where: { id: itemId }, data: {
        assessmentPurpose: dto.assessmentPurpose, attemptPolicy: 'HIGHEST_FINALIZED', policyVersion: 1, revision: { increment: 1 },
      } });
      await tx.gradeRecordAudit.create({ data: { gradebookId: id, gradeItemId: itemId, actorId: actor.id,
        sourceType: item.sourceType, action: 'LEGACY_PURPOSE_REVIEWED', reason,
        before: { assessmentPurpose: item.assessmentPurpose ?? 'LEGACY_REVIEW' }, after: { assessmentPurpose: dto.assessmentPurpose } } });
      return updated;
    });
  }

  async mapOfficialSlot(actor: AuthenticatedUser, id: string, itemId: string, dto: MapGradeSlotDto) {
    const book = await this.prisma.gradebook.findUnique({ where: { id } });
    if (!book) throw new NotFoundException('Chưa cấu hình sổ điểm');
    if (book.resultMode === 'INTERNAL') throw new BadRequestException('Bảng kết quả nội bộ sử dụng điểm từng hoạt động; không dùng cột TX/GK/CK');
    await this.scope(actor, book, true);
    const item = await this.prisma.gradeItem.findUnique({ where: { id: itemId } });
    if (!item || item.gradebookId !== id) throw new NotFoundException('Không tìm thấy GradeItem');
    const slotKey = dto.slotKey?.trim() || null;
    if (slotKey && !officialSlotKeys(policyOf(book)).includes(slotKey))
      throw new BadRequestException('Cột điểm chính thức không hợp lệ');
    if (slotKey && book.assessmentMode === 'COMMENT' && item.sourceType !== 'MANUAL')
      throw new BadRequestException('Môn nhận xét không thể tự chuyển điểm số nguồn thành Đạt/Chưa đạt');
    if (!dto.reason?.trim()) throw new BadRequestException('Cần lý do thay đổi cột điểm chính thức');
    return this.transaction(async (tx) => {
      const current = await tx.gradeSlotMapping.findUnique({ where: { gradeItemId: itemId } });
      if (current?.slotKey === slotKey) return current;
      await this.touchTerm(tx, book.termId);
      if (slotKey) {
        const occupied = await tx.gradeSlotMapping.findUnique({ where: {
          gradebookId_slotKey: { gradebookId: id, slotKey },
        } });
        if (occupied && occupied.gradeItemId !== itemId)
          throw new ConflictException('Cột điểm đã được ánh xạ với GradeItem khác');
      }
      if (current) await tx.gradeSlotMapping.delete({ where: { id: current.id } });
      const mapped = slotKey ? await tx.gradeSlotMapping.create({ data: {
        gradebookId: id, gradeItemId: itemId, slotKey, mappedById: actor.id,
      } }) : null;
      await tx.gradeRecordAudit.create({ data: {
        gradebookId: id, gradeItemId: itemId, sourceType: item.sourceType,
        actorId: actor.id, action: 'OFFICIAL_SLOT_CHANGED', reason: dto.reason.trim(),
        before: { slotKey: current?.slotKey ?? null }, after: { slotKey },
      } });
      await tx.gradebook.update({ where: { id }, data: { revision: { increment: 1 }, updatedById: actor.id } });
      return mapped;
    });
  }

  private async assertStudentAccess(actor: AuthenticatedUser, studentId: string) {
    if (
      actor.role === UserRole.ADMIN ||
      (actor.role === UserRole.STUDENT && actor.id === studentId)
    )
      return;
    if (actor.role === UserRole.PARENT) {
      const link = await this.prisma.parentStudentLink.findFirst({
        where: {
          parentId: actor.id,
          studentId,
          status: 'ACTIVE',
        },
      });
      if (link) return;
    }
    if (actor.role === UserRole.TEACHER) {
      const assignment = await this.prisma.subjectTeacherAssignment.findFirst({
        where: {
          teacherId: actor.id,
          isActive: true,
          ...alive,
          schoolClass: { studentEnrollments: { some: { studentId, ...alive } } },
        },
      });
      if (assignment) return;
      const homeroomAssignment = await this.prisma.classTeacherAssignment.findFirst({
        where: {
          teacherId: actor.id,
          isActive: true,
          ...alive,
          schoolClass: { studentEnrollments: { some: { studentId, ...alive } } },
        },
      });
      if (homeroomAssignment) return;
    }
    throw new ForbiddenException('Bạn không được xem sổ điểm học sinh này');
  }

  async studentReport(actor: AuthenticatedUser, studentId: string) {
    await this.assertStudentAccess(actor, studentId);
    // Keep former enrollments so transfers never erase previously recorded marks.
    const enrollments = await this.prisma.classStudentEnrollment.findMany({
      where: { studentId },
      include: { schoolClass: true },
      orderBy: { joinedAt: 'desc' },
    });
    const classIds = enrollments.map((item) => item.classId);
    const yearIds = [...new Set(enrollments.map((item) => item.schoolClass.academicYearId))];
    const [books, records, terms, years, assignments] = await Promise.all([
      this.prisma.gradebook.findMany({ where: { classId: { in: classIds } } }),
      this.prisma.studentGradeRecord.findMany({ where: { studentId } }),
      this.prisma.term.findMany({
        where: { academicYearId: { in: yearIds }, ...alive },
        orderBy: { displayOrder: 'asc' },
      }),
      this.prisma.academicYear.findMany({
        where: { id: { in: yearIds }, ...alive },
        orderBy: { startsAt: 'desc' },
      }),
      this.prisma.subjectTeacherAssignment.findMany({
        where: { classId: { in: classIds }, ...alive },
      }),
    ]);
    const items = await this.prisma.gradeItem.findMany({ where: { classId: { in: classIds } } });
    const [mappings, grades, comments] = await Promise.all([
      this.prisma.gradeSlotMapping.findMany({ where: { gradebookId: { in: books.map((book) => book.id) } } }),
      this.prisma.studentGrade.findMany({ where: { studentId, gradeItemId: { in: items.map((item) => item.id) } } }),
      this.prisma.gradebookStudentComment.findMany({ where: { studentId, gradebookId: { in: books.map((book) => book.id) } } }),
    ]);
    const subjects = await this.prisma.subject.findMany({
      where: { id: { in: [...new Set([...books, ...assignments, ...items].map((item) => item.subjectId))] } },
    });
    return {
      years,
      terms,
      classes: enrollments.map((item) => item.schoolClass),
      results: enrollments.map(({ schoolClass }) => {
        const subjectIds = [
          ...new Set(
            [...books, ...assignments, ...items]
              .filter((item) => item.classId === schoolClass.id)
              .map((item) => item.subjectId),
          ),
        ];
        const rows = subjectIds.map((subjectId) => {
          const subject = subjects.find((item) => item.id === subjectId);
          const semesters = terms
            .filter((term) => term.academicYearId === schoolClass.academicYearId)
            .map((term) => {
              const book = books.find(
                (item) =>
                  item.classId === schoolClass.id &&
                  item.subjectId === subjectId &&
                  item.termId === term.id,
              );
              const legacy = records.find((item) => item.gradebookId === book?.id);
              const scopeItems = items.filter((item) => item.classId === schoolClass.id &&
                item.subjectId === subjectId && item.termId === term.id);
              const projection = book ? projectOfficialSlots(policyOf(book),
                mappings.filter((mapping) => mapping.gradebookId === book.id), scopeItems, grades, studentId) : null;
              const comment = comments.find((item) => item.gradebookId === book?.id);
              const record = projection && (mappings.some((mapping) => mapping.gradebookId === book?.id) || comment) ? {
                marks: projection.marks, comment: comment?.comment ?? '',
                updatedAt: comment?.updatedAt ?? new Date(0),
              } : legacy;
              return {
                termId: term.id,
                displayOrder: term.displayOrder,
                policy: book ? policyOf(book) : null,
                marks: record?.marks ?? null,
                comment: record?.comment ?? '',
                updatedAt: record?.updatedAt ?? null,
                items: scopeItems.filter((item) => grades.some((grade) =>
                  grade.gradeItemId === item.id && !!grade.publishedAt && !!grade.publishedEvaluationStatus)).map((item) => {
                  const grade = grades.find((value) => value.gradeItemId === item.id)!;
                  return {
                    id: item.id, title: item.title, sourceType: item.sourceType,
                    sourceId: item.sourceId, maxScore: item.maxScore, status: item.status,
                    officialSlot: mappings.find((mapping) => mapping.gradeItemId === item.id)?.slotKey ?? null,
                    evaluationStatus: grade.publishedEvaluationStatus,
                    publicationStatus: 'PUBLISHED',
                    score: grade.publishedRawScore,
                    assessment: grade.publishedAssessmentValue,
                    sourceAttemptId: grade.publishedSourceAttemptId,
                    publishedAt: grade.publishedAt,
                  };
                }),
                outcome: book
                  ? semesterOutcome(
                      policyOf(book),
                      (record?.marks as unknown as GradeMarks) ?? null,
                    )
                  : semesterOutcome(
                      { assessmentMode: 'NUMERIC', annualPeriods: 35, specialized: false },
                      null,
                    ),
              };
            });
          const first = semesters.find((item) => item.displayOrder === 1);
          const second = semesters.find((item) => item.displayOrder === 2);
          const pending = { average: null, assessment: null, complete: false } as const;
          const mode = second?.policy?.assessmentMode ?? first?.policy?.assessmentMode;
          const compatible = first?.policy?.assessmentMode === second?.policy?.assessmentMode;
          return {
            subjectId,
            subjectName: subject?.vietnameseName || subject?.name || 'Môn học',
            subjectCode: subject?.code ?? '',
            semesters,
            annual:
              mode && (mode === 'COMMENT' || compatible)
                ? annualOutcome(mode, first?.outcome ?? pending, second?.outcome ?? pending)
                : pending,
          };
        });
        return {
          classId: schoolClass.id,
          academicYearId: schoolClass.academicYearId,
          subjects: rows,
          annualLevel: learningLevel(rows.map((row) => row.annual)),
          semesterLevels: terms
            .filter((term) => term.academicYearId === schoolClass.academicYearId)
            .map((term) => ({
              termId: term.id,
              ...learningLevel(
                rows.map((row) => row.semesters.find((item) => item.termId === term.id)!.outcome),
              ),
            })),
        };
      }),
    };
  }
}

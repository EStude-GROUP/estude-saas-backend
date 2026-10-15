import { academicClosureChecklist } from '../../domain/academic-closure-checklist';
import { AcademicYearStatus, Prisma, TermStatus } from '@prisma/client';
import { BadRequestException, ConflictException, Injectable, NotFoundException } from '@nestjs/common';
import { Workbook, type Cell } from 'exceljs';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { normalizeSearchKeyword } from '../../../../common/utils/search-keyword.util';
import { PrismaService } from '../../../../database/prisma.service';
import {
  AcademicYearStatusDto,
  BulkAssignMaterialsDto,
  CreateAcademicYearDto,
  AssignClassMemberDto,
  CreateClassTopicDto,
  CreateClassDto,
  CreateGradeComponentDto,
  CreateSubjectTeacherAssignmentDto,
  CreateSubjectDto,
  CreateTermDto,
  CreateTopicDto,
  CreateMaterialUploadDto,
  TermStatusDto,
  UpdateAcademicYearDto,
  UpdateClassDto,
  UpdateClassTopicDto,
  UpdateGradeComponentDto,
  UpdateSubjectTeacherAssignmentDto,
  UpdateSubjectDto,
  UpdateTermDto,
} from '../dto/academic-data.dto';
import { S3StorageService } from '../../infrastructure/s3-storage.service';
import { ContentService, type ContentActor } from './content.service';
import { academicDate, exclusiveEnd } from '../../domain/academic-dates';
import { assertAcademicWorkSettled } from '../../domain/academic-work-boundary';

const MAX_SUBJECT_IMPORT_ROWS = 1_000;

interface SubjectImportCandidate {
  row: number;
  code: string;
  name: string;
  vietnameseName: string;
  description: string;
  isActive: boolean;
}

export interface SubjectImportResult {
  totalRows: number;
  createdCount: number;
  failedCount: number;
  errors: Array<{ row: number; code?: string; message: string }>;
}

function normalizeSubjectHeader(value: string): string {
  return value
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[đĐ]/g, 'd')
    .toLowerCase()
    .replace(/[^a-z0-9]/g, '');
}

function subjectCellText(cell: Cell): string {
  return cell.text.trim();
}

@Injectable()
export class AcademicDataService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly s3Storage: S3StorageService,
    private readonly content: ContentService = new ContentService(prisma, s3Storage),
  ) {}

  listAcademicYears(includeInactive = false) {
    void includeInactive;
    return this.prisma.academicYear.findMany({ where: { deletedAt: null }, orderBy: [{ status: 'asc' }, { startsAt: 'desc' }] });
  }

  async createAcademicYear(dto: CreateAcademicYearDto) {
    const startsAt = academicDate(dto.startsAt), endsAt = academicDate(dto.endsAt, true);
    this.validateDateRange(startsAt.toISOString(), endsAt.toISOString());
    if (!Array.isArray(dto.terms) || dto.terms.length !== 2)
      throw new BadRequestException('Hãy nhập lịch Học kỳ 1 và Học kỳ 2');
    const terms = dto.terms.map((row, index) => {
      const start = academicDate(row.startsAt), end = academicDate(row.endsAt, true);
      this.validateDateRange(start.toISOString(), end.toISOString());
      this.validateWithinParent(start.toISOString(), end.toISOString(), startsAt, endsAt);
      return { name: `Học kỳ ${index + 1}`, startsAt: start, endsAt: end,
        displayOrder: index + 1, status: TermStatus.UPCOMING, isActive: false, dateBoundaryMode: 'EXCLUSIVE' };
    });
    if (terms[0].endsAt > terms[1].startsAt)
      throw new BadRequestException('Học kỳ 1 phải kết thúc trước Học kỳ 2, không chồng lấn');
    const status = this.resolveYearStatus(dto.status, dto.isActive);
    if (status === AcademicYearStatus.COMPLETED) throw new BadRequestException('Năm học mới phải sắp diễn ra hoặc đang hoạt động');
    return this.academicTransaction(async (tx) => {
      if (status === AcademicYearStatus.ACTIVE) await this.assertNoOtherActiveYear(tx);
      const year = await tx.academicYear.create({ data: { name: dto.name.trim(), startsAt, endsAt,
        status, isActive: status === AcademicYearStatus.ACTIVE, dateBoundaryMode: 'EXCLUSIVE' } });
      await tx.term.createMany({ data: terms.map((term) => ({ ...term, academicYearId: year.id })) });
      return year;
    });
  }

  async updateAcademicYear(id: string, dto: UpdateAcademicYearDto) {
    return this.academicTransaction(async (tx) => {
      const current = await tx.academicYear.findFirst({ where: { id, deletedAt: null } });
      if (!current) throw new NotFoundException('Không tìm thấy năm học');
      if (current.status === 'COMPLETED') throw new ConflictException('Năm học đã kết thúc; chỉ được xem lịch sử');
      const startsAt = dto.startsAt ? academicDate(dto.startsAt) : current.startsAt;
      const endsAt = dto.endsAt ? academicDate(dto.endsAt, true) : exclusiveEnd(current);
      this.validateDateRange(startsAt.toISOString(), endsAt.toISOString());
      const terms = await tx.term.findMany({ where: { academicYearId: id, deletedAt: null } });
      for (const term of terms) this.validateWithinParent(term.startsAt.toISOString(), exclusiveEnd(term).toISOString(), startsAt, endsAt);
      const status = (dto.status ?? (dto.isActive === undefined ? current.status : dto.isActive ? 'ACTIVE' : 'UPCOMING')) as AcademicYearStatus;
      if (current.status === 'ACTIVE' && status === 'UPCOMING') throw new ConflictException('Không đưa năm đang hoạt động về sắp diễn ra');
      if (status === 'ACTIVE') await this.assertNoOtherActiveYear(tx, id);
      if (status === 'COMPLETED') await this.assertYearCanClose(tx, id);
      return tx.academicYear.update({ where: { id }, data: {
        ...(dto.name === undefined ? {} : { name: dto.name.trim() }), startsAt, endsAt,
        dateBoundaryMode: 'EXCLUSIVE', status, isActive: status === 'ACTIVE',
      } });
    });
  }

  async deleteAcademicYear(id: string) {
    await this.requireAcademicYear(id);
    if (await this.prisma.schoolClass.count({ where: { academicYearId: id } })) throw new ConflictException('Năm học đã có lớp; hãy kết thúc năm học thay vì xóa lịch sử');
    const deletedAt = new Date();
    await this.prisma.$transaction([
      this.prisma.academicYear.update({ where: { id }, data: { isActive: false, deletedAt } }),
      this.prisma.term.updateMany({ where: { academicYearId: id, deletedAt: null }, data: { isActive: false, deletedAt } }),
    ]);
    return { id, deletedAt };
  }

  listTerms(academicYearId?: string, includeInactive = false) {
    void includeInactive;
    return this.prisma.term.findMany({ where: { ...(academicYearId ? { academicYearId } : {}), deletedAt: null }, orderBy: [{ displayOrder: 'asc' }, { startsAt: 'asc' }] });
  }

  async createTerm(dto: CreateTermDto) {
    return this.academicTransaction(async (tx) => {
      const year = await tx.academicYear.findFirst({ where: { id: dto.academicYearId, deletedAt: null } });
      if (!year || year.status === 'COMPLETED') throw new BadRequestException('Năm học không còn cho phép thêm học kỳ');
      const start = academicDate(dto.startsAt), end = academicDate(dto.endsAt, true);
      this.validateDateRange(start.toISOString(), end.toISOString());
      this.validateWithinParent(start.toISOString(), end.toISOString(), year.startsAt, exclusiveEnd(year));
      const status = this.resolveTermStatus(dto.status, dto.isActive);
      if (!['UPCOMING', 'ACTIVE'].includes(status)) throw new BadRequestException('Học kỳ mới chưa thể kết thúc hoặc khóa');
      if (status === 'ACTIVE' && year.status !== 'ACTIVE') throw new BadRequestException('Chỉ kích hoạt học kỳ trong năm đang hoạt động');
      await this.validateTermContext(tx, year.id, dto.displayOrder ?? 1, status, start, end);
      return tx.term.create({ data: { academicYearId: year.id, name: dto.name.trim(), startsAt: start,
        endsAt: end, displayOrder: dto.displayOrder ?? 1, status, isActive: status === 'ACTIVE', dateBoundaryMode: 'EXCLUSIVE' } });
    });
  }

  async updateTerm(id: string, dto: UpdateTermDto) {
    return this.academicTransaction(async (tx) => {
      const current = await tx.term.findFirst({ where: { id, deletedAt: null } });
      if (!current) throw new NotFoundException('Không tìm thấy học kỳ');
      if (current.status === 'LOCKED') throw new BadRequestException('Học kỳ đã khóa, không được chỉnh sửa');
      if (dto.academicYearId && dto.academicYearId !== current.academicYearId)
        throw new BadRequestException('Không được chuyển học kỳ sang năm học khác');
      const year = await tx.academicYear.findFirst({ where: { id: current.academicYearId, deletedAt: null } });
      if (!year || year.status === 'COMPLETED') throw new ConflictException('Năm học đã kết thúc');
      const startsAt = dto.startsAt ? academicDate(dto.startsAt) : current.startsAt;
      const endsAt = dto.endsAt ? academicDate(dto.endsAt, true) : exclusiveEnd(current);
      this.validateDateRange(startsAt.toISOString(), endsAt.toISOString());
      this.validateWithinParent(startsAt.toISOString(), endsAt.toISOString(), year.startsAt, exclusiveEnd(year));
      const status = (dto.status ?? (dto.isActive === undefined ? current.status : dto.isActive ? 'ACTIVE' : 'COMPLETED')) as TermStatus;
      const transitions: Record<string, string[]> = { UPCOMING: ['UPCOMING', 'ACTIVE'], ACTIVE: ['ACTIVE', 'COMPLETED'], COMPLETED: ['COMPLETED', 'LOCKED'] };
      if (!transitions[current.status]?.includes(status)) throw new ConflictException('Hãy chuyển lần lượt: sắp diễn ra, đang diễn ra, đã kết thúc, đã khóa');
      if (status === 'ACTIVE' && year.status !== 'ACTIVE') throw new BadRequestException('Chỉ kích hoạt học kỳ trong năm đang hoạt động');
      const order = dto.displayOrder ?? current.displayOrder;
      const changedDates = startsAt.getTime() !== current.startsAt.getTime() || endsAt.getTime() !== exclusiveEnd(current).getTime() || order !== current.displayOrder;
      if (changedDates && (await tx.gradeItem.count({ where: { termId: id } }) ||
        await tx.exam.count({ where: { termId: id, published: true } }) ||
        await tx.assignment.count({ where: { termId: id, status: { not: 'DRAFT' } } })))
        throw new ConflictException('Học kỳ đã có hoạt động công bố; không đổi lịch hoặc thứ tự làm sai lịch sử');
      await this.validateTermContext(tx, year.id, order, status, startsAt, endsAt, id);
      await tx.academicYear.update({ where: { id: year.id }, data: { updatedAt: new Date() } });
      await tx.term.update({ where: { id }, data: { gradeRevision: { increment: 1 } } });
      if (status !== current.status && status !== 'ACTIVE' && await tx.courseOffering.count({ where: { termId: id, status: 'OPEN' } }))
        throw new ConflictException('Hãy đóng lớp môn học đang mở trước khi kết thúc học kỳ');
      if (status !== current.status && ['COMPLETED', 'LOCKED'].includes(status))
        await assertAcademicWorkSettled(tx, [id], [year.id], false, status === 'LOCKED');
      return tx.term.update({ where: { id }, data: { name: dto.name?.trim() ?? current.name, startsAt,
        endsAt, displayOrder: order, status, isActive: status === 'ACTIVE', dateBoundaryMode: 'EXCLUSIVE' } });
    });
  }

  private async validateTermContext(tx: Prisma.TransactionClient, yearId: string, order: number,
    status: TermStatus, start: Date, end: Date, excludedId?: string) {
    if (![1, 2].includes(order)) throw new BadRequestException('Chỉ có Học kỳ 1 và Học kỳ 2');
    const others = await tx.term.findMany({ where: { academicYearId: yearId, deletedAt: null,
      ...(excludedId ? { id: { not: excludedId } } : {}) } });
    if (others.some((row) => row.displayOrder === order)) throw new ConflictException('Đã có học kỳ ở thứ tự này');
    if (status === 'ACTIVE' && others.some((row) => row.status === 'ACTIVE')) throw new ConflictException('Hãy kết thúc học kỳ đang diễn ra trước khi bắt đầu học kỳ khác');
    if (others.some((row) => start < exclusiveEnd(row) && end > row.startsAt)) throw new BadRequestException('Khoảng thời gian học kỳ bị chồng lấn');
    if (others.some((row) => order < row.displayOrder ? end > row.startsAt : start < exclusiveEnd(row)))
      throw new BadRequestException('Học kỳ 1 phải diễn ra trước Học kỳ 2');
  }

  async termClosureChecklist(id: string, target: string) {
    const term = await this.requireTerm(id);
    if (!['COMPLETED', 'LOCKED'].includes(target)) throw new BadRequestException('Trạng thái đích không hợp lệ');
    return academicClosureChecklist(this.prisma, id, term.academicYearId, target === 'LOCKED');
  }

  async deleteTerm(id: string) {
    const term = await this.requireTerm(id);
    if (await this.prisma.courseOffering.count({ where: { termId: id } }))
      throw new ConflictException('Học kỳ đã có Course; không được xóa');
    if (term.status === TermStatus.LOCKED) throw new BadRequestException('Học kỳ đã khóa, không được xóa');
    if (await this.prisma.gradebook.count({ where: { termId: id } })) throw new ConflictException('Học kỳ đã có sổ điểm; không được xóa');
    const deletedAt = new Date();
    return this.academicTransaction(async (tx) => {
      await tx.term.update({ where: { id }, data: { gradeRevision: { increment: 1 } } });
      await assertAcademicWorkSettled(tx, [id], [term.academicYearId]);
      return tx.term.update({ where: { id }, data: { isActive: false, deletedAt } });
    });
  }

  listSubjects(includeInactive = false, search?: string, limit?: number) {
    const keyword = normalizeSearchKeyword(search);
    const take = Number.isFinite(limit) ? Math.min(Math.max(Math.trunc(limit!), 1), 100) : undefined;
    return this.prisma.subject.findMany({
      where: {
        ...(includeInactive ? {} : { isActive: true, OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] }),
        ...(keyword ? { keyword: { contains: keyword } } : {}),
      },
      orderBy: { name: 'asc' },
      take,
    });
  }

  createSubject(dto: CreateSubjectDto) {
    const code = dto.code.trim();
    const name = dto.name.trim();
    const vietnameseName = dto.vietnameseName?.trim() || name;
    const description = dto.description?.trim() ?? '';
    return this.prisma.subject.create({
      data: {
        code,
        name,
        vietnameseName,
        description,
        keyword: normalizeSearchKeyword(code, name, vietnameseName, description),
      },
    });
  }

  async importSubjects(
    file: Express.Multer.File | undefined,
    createdById: string,
  ): Promise<SubjectImportResult> {
    if (!file) throw new BadRequestException('Vui lòng chọn tệp Excel để import');
    if (!file.originalname.toLowerCase().endsWith('.xlsx')) {
      throw new BadRequestException('Chỉ hỗ trợ tệp Excel định dạng .xlsx');
    }

    const workbook = new Workbook();
    try {
      await workbook.xlsx.load(file.buffer as unknown as ArrayBuffer);
    } catch {
      throw new BadRequestException('Không thể đọc tệp Excel. Vui lòng dùng đúng định dạng .xlsx');
    }

    const worksheet = workbook.worksheets[0];
    if (!worksheet || worksheet.rowCount < 2) {
      throw new BadRequestException('Tệp Excel không có dữ liệu môn học');
    }

    const headerColumns = new Map<string, number>();
    worksheet.getRow(1).eachCell((cell, column) => {
      headerColumns.set(normalizeSubjectHeader(subjectCellText(cell)), column);
    });
    const findColumn = (aliases: string[]) =>
      aliases.map((alias) => headerColumns.get(alias)).find(Boolean);
    const codeColumn = findColumn(['subjectcode', 'mamonhoc', 'mamon', 'code']);
    const nameColumn = findColumn(['subjectname', 'tenmonhoc', 'tenmon', 'name']);
    const vietnameseNameColumn = findColumn([
      'vietnamesename',
      'subjectnamevi',
      'tenmonhoctiengviet',
      'tenmonhocvi',
      'tentiengviet',
    ]);
    const descriptionColumn = findColumn(['description', 'mota']);
    const statusColumn = findColumn(['status', 'trangthai']);
    if (!codeColumn || !nameColumn) {
      throw new BadRequestException(
        'Thiếu cột SUBJECT_CODE hoặc SUBJECT_NAME. Hãy tải và sử dụng tệp mẫu',
      );
    }

    const candidates: SubjectImportCandidate[] = [];
    const errors: SubjectImportResult['errors'] = [];
    const codesInFile = new Set<string>();
    let totalRows = 0;
    for (let rowNumber = 2; rowNumber <= worksheet.rowCount; rowNumber += 1) {
      const row = worksheet.getRow(rowNumber);
      const code = subjectCellText(row.getCell(codeColumn));
      const name = subjectCellText(row.getCell(nameColumn));
      const vietnameseName = vietnameseNameColumn
        ? subjectCellText(row.getCell(vietnameseNameColumn))
        : name;
      const description = descriptionColumn
        ? subjectCellText(row.getCell(descriptionColumn))
        : '';
      const rawStatus = statusColumn ? subjectCellText(row.getCell(statusColumn)) : '';
      if (!code && !name && !vietnameseName && !description && !rawStatus) continue;

      totalRows += 1;
      if (totalRows > MAX_SUBJECT_IMPORT_ROWS) {
        throw new BadRequestException(
          `Mỗi lần chỉ được import tối đa ${MAX_SUBJECT_IMPORT_ROWS} môn học`,
        );
      }
      if (code.length < 2) {
        errors.push({ row: rowNumber, code: code || undefined, message: 'Mã môn học phải có ít nhất 2 ký tự' });
        continue;
      }
      if (name.length < 2) {
        errors.push({ row: rowNumber, code, message: 'Tên môn học phải có ít nhất 2 ký tự' });
        continue;
      }
      if (vietnameseName.length < 2) {
        errors.push({ row: rowNumber, code, message: 'Tên môn học tiếng Việt phải có ít nhất 2 ký tự' });
        continue;
      }

      const normalizedCode = code.toLowerCase();
      if (codesInFile.has(normalizedCode)) {
        errors.push({ row: rowNumber, code, message: 'Mã môn học bị trùng trong tệp Excel' });
        continue;
      }
      codesInFile.add(normalizedCode);

      const normalizedStatus = normalizeSubjectHeader(rawStatus);
      const activeStatuses = new Set(['', 'active', 'danghoatdong', 'true', '1', 'co']);
      const inactiveStatuses = new Set(['inactive', 'ngunghoatdong', 'false', '0', 'khong']);
      if (!activeStatuses.has(normalizedStatus) && !inactiveStatuses.has(normalizedStatus)) {
        errors.push({
          row: rowNumber,
          code,
          message: 'Trạng thái chỉ nhận ACTIVE hoặc INACTIVE',
        });
        continue;
      }
      candidates.push({
        row: rowNumber,
        code,
        name,
        vietnameseName,
        description,
        isActive: activeStatuses.has(normalizedStatus),
      });
    }
    if (totalRows === 0) throw new BadRequestException('Tệp Excel không có dữ liệu môn học');

    const existingCodes = new Set(
      (await this.prisma.subject.findMany({ select: { code: true } })).map((subject) =>
        subject.code.toLowerCase(),
      ),
    );
    let createdCount = 0;
    for (const candidate of candidates) {
      if (existingCodes.has(candidate.code.toLowerCase())) {
        errors.push({
          row: candidate.row,
          code: candidate.code,
          message: 'Mã môn học đã tồn tại',
        });
        continue;
      }
      try {
        await this.prisma.subject.create({
          data: {
            code: candidate.code,
            name: candidate.name,
            vietnameseName: candidate.vietnameseName,
            description: candidate.description,
            keyword: normalizeSearchKeyword(
              candidate.code,
              candidate.name,
              candidate.vietnameseName,
              candidate.description,
            ),
            isActive: candidate.isActive,
            createdById,
          },
        });
        existingCodes.add(candidate.code.toLowerCase());
        createdCount += 1;
      } catch {
        errors.push({
          row: candidate.row,
          code: candidate.code,
          message: 'Không thể tạo môn học hoặc mã môn học đã tồn tại',
        });
      }
    }

    errors.sort((left, right) => left.row - right.row);
    return { totalRows, createdCount, failedCount: errors.length, errors };
  }

  async createSubjectImportTemplate(): Promise<Buffer> {
    const workbook = new Workbook();
    const worksheet = workbook.addWorksheet('Môn học');
    worksheet.columns = [
      { header: 'SUBJECT_CODE', key: 'code', width: 20 },
      { header: 'SUBJECT_NAME', key: 'name', width: 32 },
      { header: 'VIETNAMESE_NAME', key: 'vietnameseName', width: 32 },
      { header: 'DESCRIPTION', key: 'description', width: 48 },
      { header: 'STATUS', key: 'status', width: 18 },
    ];
    worksheet.addRow({
      code: 'TOAN',
      name: 'Mathematics',
      vietnameseName: 'Toán học',
      description: 'Môn Toán học',
      status: 'ACTIVE',
    });
    worksheet.getRow(1).font = { bold: true, color: { argb: 'FFFFFFFF' } };
    worksheet.getRow(1).fill = {
      type: 'pattern',
      pattern: 'solid',
      fgColor: { argb: 'FF2269EF' },
    };
    worksheet.views = [{ state: 'frozen', ySplit: 1 }];
    worksheet.autoFilter = {
      from: { row: 1, column: 1 },
      to: { row: 1, column: worksheet.columnCount },
    };
    worksheet.getColumn('status').eachCell((cell, rowNumber) => {
      if (rowNumber === 1) return;
      cell.dataValidation = {
        type: 'list',
        allowBlank: true,
        formulae: ['"ACTIVE,INACTIVE"'],
      };
    });
    const buffer = await workbook.xlsx.writeBuffer();
    return Buffer.from(buffer);
  }

  async updateSubject(id: string, dto: UpdateSubjectDto) {
    const current = await this.requireSubject(id);
    if (dto.isActive === false && await this.prisma.courseOffering.count({ where: { subjectId: id } }))
      throw new ConflictException('Môn danh mục đã có Course; không được ngừng hoạt động');
    const code = dto.code?.trim() ?? current.code;
    const name = dto.name?.trim() ?? current.name;
    const vietnameseName =
      dto.vietnameseName?.trim() ?? current.vietnameseName ?? name;
    const description = dto.description?.trim() ?? current.description;
    const subject = await this.prisma.subject.update({ where: { id }, data: { ...(dto.code === undefined ? {} : { code }), ...(dto.name === undefined ? {} : { name }), ...(dto.vietnameseName === undefined ? {} : { vietnameseName }), ...(dto.description === undefined ? {} : { description }), ...(dto.isActive === undefined ? {} : { isActive: dto.isActive }), keyword: normalizeSearchKeyword(code, name, vietnameseName, description) } });
    await this.refreshSubjectTeacherAssignmentKeywords({ subjectId: id });
    await this.refreshLearningMaterialKeywordsForSubject(id);
    return subject;
  }

  async deleteSubject(id: string) {
    await this.requireSubject(id);
    if (await this.prisma.courseOffering.count({ where: { subjectId: id } }))
      throw new ConflictException('Môn danh mục đã có Course; không được xóa');
    const deletedAt = new Date();
    await this.prisma.$transaction([
      this.prisma.subject.update({ where: { id }, data: { isActive: false, deletedAt } }),
      this.prisma.gradeComponent.updateMany({ where: { subjectId: id, deletedAt: null }, data: { isActive: false, deletedAt } }),
    ]);
    return { id, deletedAt };
  }

  listGradeComponents(filters: { subjectId?: string; includeInactive?: boolean }) {
    return this.prisma.gradeComponent.findMany({ where: { ...(filters.subjectId ? { subjectId: filters.subjectId } : {}), ...(filters.includeInactive ? { deletedAt: null } : { isActive: true, deletedAt: null }) }, orderBy: [{ sortOrder: 'asc' }, { createdAt: 'asc' }] });
  }

  async createGradeComponent(dto: CreateGradeComponentDto) {
    await this.requireSubject(dto.subjectId);
    this.validateThptComponent(dto);
    return this.prisma.gradeComponent.create({ data: { subjectId: dto.subjectId, code: dto.code.trim(), name: dto.name.trim(), requiredColumns: dto.requiredColumns, weight: dto.weight, teacherCanConfigureCalculation: dto.teacherCanConfigureCalculation ?? false, sortOrder: dto.sortOrder ?? 0 } });
  }

  async updateGradeComponent(id: string, dto: UpdateGradeComponentDto) {
    const current = await this.requireGradeComponent(id);
    this.validateThptComponent({ ...current, ...dto });
    return this.prisma.gradeComponent.update({ where: { id }, data: { ...(dto.code === undefined ? {} : { code: dto.code.trim() }), ...(dto.name === undefined ? {} : { name: dto.name.trim() }), ...(dto.requiredColumns === undefined ? {} : { requiredColumns: dto.requiredColumns }), ...(dto.weight === undefined ? {} : { weight: dto.weight }), ...(dto.teacherCanConfigureCalculation === undefined ? {} : { teacherCanConfigureCalculation: dto.teacherCanConfigureCalculation }), ...(dto.sortOrder === undefined ? {} : { sortOrder: dto.sortOrder }), ...(dto.isActive === undefined ? {} : { isActive: dto.isActive }) } });
  }

  async deleteGradeComponent(id: string) {
    await this.requireGradeComponent(id);
    return this.prisma.gradeComponent.update({ where: { id }, data: { isActive: false, deletedAt: new Date() } });
  }

  async validateGradeConfiguration(subjectId: string) {
    await this.requireSubject(subjectId);
    const components = await this.prisma.gradeComponent.findMany({ where: { subjectId, isActive: true, deletedAt: null } });
    if (components.length !== 3 || !['TX', 'GK', 'CK'].every((code) => components.some((item) => item.code === code))) throw new BadRequestException('Cần đủ ba thành phần TX, GK, CK');
    components.forEach((component) => this.validateThptComponent(component));
    const totalWeight = components.reduce((sum, component) => sum + component.weight, 0);
    return { subjectId, totalWeight, valid: true };
  }

  listClasses(academicYearId?: string, includeInactive = false, search?: string, limit?: number) {
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const keyword = normalizeSearchKeyword(search);
    const take = Number.isFinite(limit) ? Math.min(Math.max(Math.trunc(limit!), 1), 100) : undefined;
    return this.prisma.schoolClass.findMany({
      where: {
        ...(academicYearId ? { academicYearId } : {}),
        ...(includeInactive ? notDeleted : { isActive: true, ...notDeleted }),
        ...(keyword ? { keyword: { contains: keyword } } : {}),
      },
      orderBy: { code: 'asc' },
      take,
    });
  }

  async createClass(dto: CreateClassDto) {
    await this.requireAcademicYear(dto.academicYearId);
    const code = dto.code.trim();
    const name = dto.name.trim();
    return this.prisma.schoolClass.create({ data: { academicYearId: dto.academicYearId, code, name, keyword: normalizeSearchKeyword(code, name), isActive: dto.isActive ?? true, deletedAt: null } });
  }

  async updateClass(id: string, dto: UpdateClassDto) {
    const current = await this.requireClass(id);
    if (dto.isActive === false && await this.prisma.courseOffering.count({ where: { primaryClassId: id } }))
      throw new ConflictException('Lớp đã có Course; không được ngừng hoạt động');
    if (dto.academicYearId && dto.academicYearId !== current.academicYearId) throw new BadRequestException('Lớp gắn với một năm học; hãy tạo lớp mới cho năm học tiếp theo');
    if (dto.academicYearId) await this.requireAcademicYear(dto.academicYearId);
    const code = dto.code?.trim() ?? current.code;
    const name = dto.name?.trim() ?? current.name;
    const schoolClass = await this.prisma.schoolClass.update({ where: { id }, data: { ...(dto.academicYearId === undefined ? {} : { academicYearId: dto.academicYearId }), ...(dto.code === undefined ? {} : { code }), ...(dto.name === undefined ? {} : { name }), keyword: normalizeSearchKeyword(code, name), ...(dto.isActive === undefined ? {} : { isActive: dto.isActive }), ...(dto.isActive ? { deletedAt: null } : {}) } });
    await this.refreshSubjectTeacherAssignmentKeywords({ classId: id });
    await this.refreshLearningMaterialKeywordsForClass(id);
    return schoolClass;
  }

  async deleteClass(id: string) {
    await this.requireClass(id);
    if (await this.prisma.courseOffering.count({ where: { primaryClassId: id } }))
      throw new ConflictException('Lớp đã có Course; không được xóa');
    if (await this.prisma.gradebook.count({ where: { classId: id } })) throw new ConflictException('Lớp đã có sổ điểm; hãy ngừng hoạt động thay vì xóa');
    return this.prisma.schoolClass.update({ where: { id }, data: { isActive: false, deletedAt: new Date() } });
  }

  async getClassRoster(classId: string) {
    await this.requireClass(classId);
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const [teacherAssignments, studentEnrollments] = await Promise.all([
      this.prisma.classTeacherAssignment.findMany({
        where: { classId, isActive: true, ...notDeleted },
        include: { teacher: { select: { id: true, fullName: true, accountName: true, keyword: true, role: true, status: true, avatarUrl: true } } },
        orderBy: { updatedAt: 'desc' },
        take: 1,
      }),
      this.prisma.classStudentEnrollment.findMany({
        where: { classId, isActive: true, ...notDeleted },
        include: { student: { select: { id: true, fullName: true, accountName: true, keyword: true, role: true, status: true, avatarUrl: true } } },
        orderBy: { joinedAt: 'asc' },
      }),
    ]);
    return {
      classId,
      teachers: teacherAssignments.map(({ id, teacher, createdAt }) => ({ assignmentId: id, assignedAt: createdAt, ...teacher })),
      students: studentEnrollments.map(({ id, student, joinedAt }) => ({ enrollmentId: id, joinedAt, ...student })),
    };
  }

  async listAvailableStudents(
    classId: string,
    filters: { offset?: number; limit?: number; search?: string } = {},
  ) {
    const schoolClass = await this.requireClass(classId);
    const offset = Number.isFinite(filters.offset)
      ? Math.max(Math.trunc(filters.offset!), 0)
      : 0;
    const limit = Number.isFinite(filters.limit)
      ? Math.min(Math.max(Math.trunc(filters.limit!), 1), 100)
      : 20;
    const keyword = normalizeSearchKeyword(filters.search);
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const where = {
      role: UserRole.STUDENT,
      status: UserStatus.ACTIVE,
      ...notDeleted,
      ...(keyword ? { keyword: { contains: keyword } } : {}),
      classStudentEnrollments: {
        none: {
          isActive: true,
          ...notDeleted,
          schoolClass: { academicYearId: schoolClass.academicYearId },
        },
      },
    };

    const [items, total] = await Promise.all([
      this.prisma.user.findMany({
        where,
        select: {
          id: true,
          fullName: true,
          accountName: true,
          keyword: true,
          role: true,
          status: true,
          avatarUrl: true,
        },
        orderBy: [{ fullName: 'asc' }, { accountName: 'asc' }],
        skip: offset,
        take: limit,
      }),
      this.prisma.user.count({ where }),
    ]);

    return {
      items,
      total,
      offset,
      limit,
      hasMore: offset + items.length < total,
    };
  }

  async listTeacherAssignedClasses(teacherId: string) {
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const [assignments, homeroomAssignments] = await Promise.all([
      this.listSubjectTeacherAssignments({ teacherId }),
      this.prisma.classTeacherAssignment.findMany({
        where: { teacherId, isActive: true, ...notDeleted, schoolClass: { isActive: true, ...notDeleted } },
        include: { schoolClass: { select: { id: true, code: true, name: true, academicYearId: true } } },
      }),
    ]);
    const classes = new Map<string, {
      id: string;
      code: string;
      name: string;
      academicYearId: string;
      keyword: string;
      isHomeroomTeacher: boolean;
      subjects: Array<{
        id: string;
        code: string;
        name: string;
        vietnameseName: string | null;
      }>;
    }>();

    for (const assignment of assignments) {
      const current = classes.get(assignment.schoolClass.id);
      if (current) {
        current.subjects.push(assignment.subject);
        current.keyword = normalizeSearchKeyword(current.keyword, assignment.keyword);
      } else {
        classes.set(assignment.schoolClass.id, {
          ...assignment.schoolClass,
          keyword: assignment.keyword ?? '',
          isHomeroomTeacher: false,
          subjects: [assignment.subject],
        });
      }
    }

    for (const assignment of homeroomAssignments) {
      const current = classes.get(assignment.classId);
      if (current) {
        current.isHomeroomTeacher = true;
      } else {
        const schoolClass = assignment.schoolClass;
        classes.set(schoolClass.id, {
          ...schoolClass,
          keyword: normalizeSearchKeyword(schoolClass.code, schoolClass.name),
          isHomeroomTeacher: true,
          subjects: [],
        });
      }
    }

    return Promise.all(
      [...classes.values()].map(async (schoolClass) => {
        const studentCount = await this.prisma.classStudentEnrollment.count({
          where: { classId: schoolClass.id, isActive: true, deletedAt: null },
        });
        return { ...schoolClass, studentCount };
      }),
    );
  }

  async listTeacherManagedStudents(teacherId: string) {
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const [assignments, homeroomAssignments] = await Promise.all([
      this.prisma.subjectTeacherAssignment.findMany({
        where: {
          teacherId,
          isActive: true,
          ...notDeleted,
          subject: { isActive: true },
          schoolClass: { isActive: true },
        },
        select: { classId: true },
      }),
      this.prisma.classTeacherAssignment.findMany({
        where: { teacherId, isActive: true, ...notDeleted, schoolClass: { isActive: true } },
        select: { classId: true },
      }),
    ]);
    const classIds = [...new Set([...assignments, ...homeroomAssignments].map((assignment) => assignment.classId))];
    if (classIds.length === 0) return [];

    const students = await this.prisma.user.findMany({
      where: {
        role: UserRole.STUDENT,
        ...notDeleted,
        classStudentEnrollments: {
          some: {
            classId: { in: classIds },
            isActive: true,
            ...notDeleted,
          },
        },
      },
      select: {
        id: true,
        fullName: true,
        accountName: true,
        email: true,
        avatarUrl: true,
        status: true,
        keyword: true,
        classStudentEnrollments: {
          where: {
            classId: { in: classIds },
            isActive: true,
            ...notDeleted,
          },
          select: {
            schoolClass: { select: { id: true, code: true, name: true } },
          },
        },
      },
      orderBy: [{ fullName: 'asc' }, { accountName: 'asc' }],
    });

    return students.map(({ classStudentEnrollments, keyword, ...student }) => {
      const classes = [
        ...new Map(
          classStudentEnrollments.map(({ schoolClass }) => [schoolClass.id, schoolClass]),
        ).values(),
      ];
      return {
        ...student,
        keyword: normalizeSearchKeyword(
          keyword,
          student.fullName,
          student.accountName,
          student.email,
          classes.flatMap((schoolClass) => [schoolClass.code, schoolClass.name]),
        ),
        classes,
      };
    });
  }

  async listStudentCourses(studentId: string) {
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const enrollments = await this.prisma.classStudentEnrollment.findMany({
      where: {
        studentId,
        isActive: true,
        ...notDeleted,
        schoolClass: { isActive: true },
      },
      select: { classId: true },
    });

    if (enrollments.length === 0) return [];

    return this.prisma.subjectTeacherAssignment.findMany({
      where: {
        classId: { in: enrollments.map((enrollment) => enrollment.classId) },
        isActive: true,
        ...notDeleted,
        subject: { isActive: true },
        schoolClass: { isActive: true },
      },
      include: {
        teacher: {
          select: {
            id: true,
            fullName: true,
            accountName: true,
            email: true,
            avatarUrl: true,
            status: true,
          },
        },
        subject: { select: { id: true, code: true, name: true, vietnameseName: true, description: true } },
        schoolClass: {
          select: { id: true, code: true, name: true, academicYearId: true },
        },
      },
      orderBy: { createdAt: 'desc' },
    });
  }

  async getTeacherClassRoster(teacherId: string, classId: string) {
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const [subjectAssignment, homeroomAssignment] = await Promise.all([
      this.prisma.subjectTeacherAssignment.findFirst({
        where: { teacherId, classId, isActive: true, ...notDeleted },
        select: { id: true },
      }),
      this.prisma.classTeacherAssignment.findFirst({
        where: { teacherId, classId, isActive: true, ...notDeleted },
        select: { id: true },
      }),
    ]);
    if (!subjectAssignment && !homeroomAssignment) throw new NotFoundException('Không tìm thấy lớp học được phân công');
    return this.getClassRoster(classId);
  }

  async getTeacherAssignedClass(teacherId: string, classId: string) {
    const classes = await this.listTeacherAssignedClasses(teacherId);
    const schoolClass = classes.find((item) => item.id === classId);
    if (!schoolClass) throw new NotFoundException('Không tìm thấy lớp học được phân công');
    return schoolClass;
  }

  listClassTopics(teacherId: string | ContentActor, classId: string) { return this.content.listTopics(teacherId, classId); }
  createClassTopic(teacherId: string | ContentActor, classId: string, dto: CreateClassTopicDto) { return this.content.createTopic(teacherId, classId, dto); }
  updateClassTopic(teacherId: string | ContentActor, topicId: string, dto: UpdateClassTopicDto) { return this.content.updateTopic(teacherId, topicId, dto); }
  deleteClassTopic(teacherId: string | ContentActor, topicId: string) { return this.content.deleteTopic(teacherId, topicId); }
  listMaterialLibrary(teacherId: string | ContentActor) { return this.content.library(teacherId); }
  getStudentCourse(studentId: string, classId: string, subjectId: string) { return this.content.studentCourse(studentId, classId, subjectId); }
  getStudentMaterialDownloadUrl(studentId: string, id: string) { return this.content.studentMaterialAccess(studentId, id, false); }
  getStudentMaterialPreviewUrl(studentId: string, id: string) { return this.content.studentMaterialAccess(studentId, id, true); }
  createLibraryMaterialUpload(teacherId: string | ContentActor, dto: CreateMaterialUploadDto) { return this.content.uploadLibrary(teacherId, dto); }
  bulkAssignMaterials(teacherId: string | ContentActor, dto: BulkAssignMaterialsDto) { return this.content.bulkAssign(teacherId, dto); }
  removeMaterialFromTopic(teacherId: string | ContentActor, topicId: string, materialId: string) { return this.content.removeFromTopic(teacherId, topicId, materialId); }
  createMaterialUpload(teacherId: string | ContentActor, topicId: string, dto: CreateMaterialUploadDto) { return this.content.uploadTopic(teacherId, topicId, dto); }
  confirmMaterialUpload(teacherId: string | ContentActor, id: string) { return this.content.confirmUpload(teacherId, id); }
  getMaterialDownloadUrl(teacherId: string | ContentActor, id: string) { return this.content.materialAccess(teacherId, id, false); }
  getMaterialPreviewUrl(teacherId: string | ContentActor, id: string) { return this.content.materialAccess(teacherId, id, true); }
  deleteLearningMaterial(teacherId: string | ContentActor, id: string) { return this.content.deleteMaterial(teacherId, id); }

  async assignTeacher(classId: string, dto: AssignClassMemberDto) {
    await this.requireClass(classId);
    await this.requireAssignableUser(dto.userId, UserRole.TEACHER);
    return this.prisma.$transaction(async (tx) => {
      await tx.classTeacherAssignment.updateMany({
        where: { classId, teacherId: { not: dto.userId }, isActive: true },
        data: { isActive: false, deletedAt: new Date() },
      });
      const existing = await tx.classTeacherAssignment.findUnique({ where: { classId_teacherId: { classId, teacherId: dto.userId } } });
      if (existing) return tx.classTeacherAssignment.update({ where: { id: existing.id }, data: { isActive: true, deletedAt: null } });
      return tx.classTeacherAssignment.create({ data: { classId, teacherId: dto.userId, isActive: true, deletedAt: null } });
    });
  }

  async removeTeacher(classId: string, teacherId: string) {
    const assignment = await this.prisma.classTeacherAssignment.findUnique({ where: { classId_teacherId: { classId, teacherId } } });
    if (!assignment) throw new NotFoundException('Không tìm thấy phân công giáo viên');
    return this.prisma.classTeacherAssignment.update({ where: { id: assignment.id }, data: { isActive: false, deletedAt: new Date() } });
  }

  async assignStudent(classId: string, dto: AssignClassMemberDto, actorId?: string) {
    const schoolClass = await this.requireClass(classId);
    await this.requireAssignableUser(dto.userId, UserRole.STUDENT);
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    return this.prisma.$transaction(async (db) => {
      if (process.env.COURSE_OFFERING_DB_PREPARED === 'true')
        await db.schoolClass.update({ where: { id: classId }, data: { courseRosterRevision: { increment: 1 } } });
      const otherClassEnrollment = await db.classStudentEnrollment.findFirst({
        where: { studentId: dto.userId, classId: { not: classId }, isActive: true, ...notDeleted,
          schoolClass: { academicYearId: schoolClass.academicYearId } },
      });
      if (otherClassEnrollment) throw new ConflictException('Học sinh đã thuộc một lớp khác trong cùng năm học');
      const existing = await db.classStudentEnrollment.findUnique({
        where: { classId_studentId: { classId, studentId: dto.userId } },
      });
      const source = existing
        ? await db.classStudentEnrollment.update({ where: { id: existing.id },
          data: { isActive: true, deletedAt: null, ...(!existing.isActive ? { joinedAt: new Date() } : {}) } })
        : await db.classStudentEnrollment.create({ data: {
          classId, studentId: dto.userId, isActive: true, deletedAt: null,
        } });
      const courses = process.env.COURSE_OFFERING_DB_PREPARED === 'true' ? await db.courseOffering.findMany({ where: {
        primaryClassId: classId, status: 'OPEN', enrollmentMode: 'CLASS_ROSTER',
      } }) : [];
      for (const course of courses) {
        await db.courseOffering.update({ where: { id: course.id }, data: { revision: { increment: 1 } } });
        const enrolled = await db.courseEnrollment.findFirst({ where: {
          courseOfferingId: course.id, studentId: dto.userId, status: 'ACTIVE',
        } });
        if (enrolled) continue;
        const row = await db.courseEnrollment.create({ data: {
          courseOfferingId: course.id, studentId: dto.userId, status: 'ACTIVE',
          enrollmentSource: 'CLASS_ROSTER', sourceClassEnrollmentId: source.id,
          assignedById: actorId,
        } });
        if (actorId) await db.courseOfferingAudit.create({ data: {
          courseOfferingId: course.id, actorId, action: 'STUDENT_ENROLLED_FROM_CLASS',
          after: { studentId: dto.userId, enrollmentId: row.id },
        } });
      }
      return source;
    });
  }

  async removeStudent(classId: string, studentId: string, actorId?: string) {
    return this.prisma.$transaction(async (db) => {
      if (process.env.COURSE_OFFERING_DB_PREPARED === 'true')
        await db.schoolClass.update({ where: { id: classId }, data: { courseRosterRevision: { increment: 1 } } });
      const enrollment = await db.classStudentEnrollment.findUnique({
        where: { classId_studentId: { classId, studentId } },
      });
      if (!enrollment) throw new NotFoundException('Không tìm thấy học sinh trong lớp');
      const removed = await db.classStudentEnrollment.update({ where: { id: enrollment.id },
        data: { isActive: false, deletedAt: new Date() } });
      const courses = process.env.COURSE_OFFERING_DB_PREPARED === 'true' ? await db.courseOffering.findMany({ where: {
        primaryClassId: classId, status: { in: ['DRAFT', 'OPEN', 'CLOSED'] },
      } }) : [];
      for (const course of courses) {
        await db.courseOffering.update({ where: { id: course.id }, data: { revision: { increment: 1 } } });
        const active = await db.courseEnrollment.findFirst({ where: {
          courseOfferingId: course.id, studentId, status: 'ACTIVE',
        } });
        if (!active) continue;
        await db.courseEnrollment.update({ where: { id: active.id }, data: {
          status: 'WITHDRAWN', withdrawnAt: new Date(), withdrawnById: actorId,
        } });
        if (actorId) await db.courseOfferingAudit.create({ data: {
          courseOfferingId: course.id, actorId, action: 'STUDENT_WITHDRAWN_FROM_CLASS',
          before: { studentId, enrollmentId: active.id },
        } });
      }
      return removed;
    });
  }

  async listSubjectTeacherAssignments(filters: { classId?: string; subjectId?: string; teacherId?: string; search?: string } = {}) {
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const keyword = normalizeSearchKeyword(filters.search);
    const assignments = await this.prisma.subjectTeacherAssignment.findMany({
      where: {
        ...notDeleted,
        isActive: true,
        ...(filters.classId ? { classId: filters.classId } : {}),
        ...(filters.subjectId ? { subjectId: filters.subjectId } : {}),
        ...(filters.teacherId ? { teacherId: filters.teacherId } : {}),
        ...(keyword ? { keyword: { contains: keyword } } : {}),
      },
      orderBy: { createdAt: 'desc' },
    });

    if (assignments.length === 0) return [];

    const [teachers, subjects, schoolClasses] = await Promise.all([
      this.prisma.user.findMany({
        where: { id: { in: [...new Set(assignments.map((assignment) => assignment.teacherId))] } },
        select: { id: true, fullName: true, accountName: true, avatarUrl: true, status: true },
      }),
      this.prisma.subject.findMany({
        where: { id: { in: [...new Set(assignments.map((assignment) => assignment.subjectId))] } },
        select: { id: true, code: true, name: true, vietnameseName: true },
      }),
      this.prisma.schoolClass.findMany({
        where: { id: { in: [...new Set(assignments.map((assignment) => assignment.classId))] } },
        select: { id: true, code: true, name: true, academicYearId: true },
      }),
    ]);
    const teachersById = new Map(teachers.map((teacher) => [teacher.id, teacher]));
    const subjectsById = new Map(subjects.map((subject) => [subject.id, subject]));
    const classesById = new Map(schoolClasses.map((schoolClass) => [schoolClass.id, schoolClass]));

    return assignments.flatMap((assignment) => {
      const teacher = teachersById.get(assignment.teacherId);
      const subject = subjectsById.get(assignment.subjectId);
      const schoolClass = classesById.get(assignment.classId);
      if (!teacher || !subject || !schoolClass) return [];
      return [{ ...assignment, teacher, subject, schoolClass }];
    });
  }

  async createSubjectTeacherAssignment(dto: CreateSubjectTeacherAssignmentDto) {
    const [schoolClass, subject, teacher] = await Promise.all([
      this.requireClass(dto.classId),
      this.requireSubject(dto.subjectId),
      this.requireAssignableUser(dto.teacherId, UserRole.TEACHER),
    ]);
    const keyword = normalizeSearchKeyword(
      teacher.fullName,
      teacher.accountName,
      subject.code,
      subject.name,
      subject.vietnameseName,
      schoolClass.code,
      schoolClass.name,
    );
    const existing = await this.prisma.subjectTeacherAssignment.findUnique({
      where: { classId_subjectId: { classId: dto.classId, subjectId: dto.subjectId } },
    });
    if (existing) {
      return this.prisma.subjectTeacherAssignment.update({
        where: { id: existing.id },
        data: { teacherId: dto.teacherId, keyword, isActive: true, deletedAt: null },
      });
    }
    return this.prisma.subjectTeacherAssignment.create({
      data: { ...dto, keyword, isActive: true, deletedAt: null },
    });
  }

  async updateSubjectTeacherAssignment(id: string, dto: UpdateSubjectTeacherAssignmentDto) {
    const current = await this.prisma.subjectTeacherAssignment.findFirst({
      where: { id, OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] },
    });
    if (!current) throw new NotFoundException('Không tìm thấy phân công bộ môn');

    const classId = dto.classId ?? current.classId;
    const subjectId = dto.subjectId ?? current.subjectId;
    const teacherId = dto.teacherId ?? current.teacherId;
    const [schoolClass, subject, teacher] = await Promise.all([
      this.requireClass(classId),
      this.requireSubject(subjectId),
      this.requireAssignableUser(teacherId, UserRole.TEACHER),
    ]);
    const duplicate = await this.prisma.subjectTeacherAssignment.findUnique({
      where: { classId_subjectId: { classId, subjectId } },
    });
    if (duplicate && duplicate.id !== id) {
      throw new ConflictException('Lớp học đã có giáo viên được phân công cho môn học này');
    }
    return this.prisma.subjectTeacherAssignment.update({
      where: { id },
      data: {
        classId,
        subjectId,
        teacherId,
        keyword: normalizeSearchKeyword(
          teacher.fullName,
          teacher.accountName,
          subject.code,
          subject.name,
          subject.vietnameseName,
          schoolClass.code,
          schoolClass.name,
        ),
        ...(dto.isActive === undefined ? {} : { isActive: dto.isActive }),
        ...(dto.isActive === true ? { deletedAt: null } : {}),
      },
    });
  }

  async deleteSubjectTeacherAssignment(id: string) {
    const assignment = await this.prisma.subjectTeacherAssignment.findFirst({
      where: { id, OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] },
    });
    if (!assignment) throw new NotFoundException('Không tìm thấy phân công bộ môn');
    return this.prisma.subjectTeacherAssignment.update({
      where: { id },
      data: { isActive: false, deletedAt: new Date() },
    });
  }

  listTopics(subjectId?: string) {
    return this.prisma.topic.findMany({ where: { ...(subjectId ? { subjectId } : {}), isActive: true }, orderBy: { name: 'asc' } });
  }

  async createTopic(dto: CreateTopicDto) {
    await this.requireSubject(dto.subjectId);
    const name = dto.name.trim();
    const description = dto.description?.trim() ?? '';
    return this.prisma.topic.create({ data: { ...dto, name, description, keyword: normalizeSearchKeyword(name, description) } });
  }

  private async requireAcademicYear(id: string) {
    const academicYear = await this.prisma.academicYear.findFirst({ where: { id, deletedAt: null } });
    if (!academicYear) throw new NotFoundException('Không tìm thấy năm học');
    return academicYear;
  }

  private async requireTerm(id: string) {
    const term = await this.prisma.term.findFirst({ where: { id, deletedAt: null } });
    if (!term) throw new NotFoundException('Không tìm thấy học kỳ');
    return term;
  }

  private async requireSubject(id: string) {
    const subject = await this.prisma.subject.findFirst({
      where: { id, OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] },
    });
    if (!subject) throw new NotFoundException('Không tìm thấy môn học');
    return subject;
  }

  private async requireClass(id: string) {
    const schoolClass = await this.prisma.schoolClass.findFirst({ where: { id, OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] } });
    if (!schoolClass) throw new NotFoundException('Không tìm thấy lớp học');
    return schoolClass;
  }

  private async requireAssignableUser(id: string, role: UserRole) {
    const user = await this.prisma.user.findFirst({ where: { id, role, status: UserStatus.ACTIVE, OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] }, select: { id: true, fullName: true, accountName: true } });
    if (!user) throw new NotFoundException(role === UserRole.TEACHER ? 'Không tìm thấy giáo viên đang hoạt động' : 'Không tìm thấy học sinh đang hoạt động');
    return user;
  }

  private async requireTeacherSubjectAssignment(
    teacherId: string,
    classId: string,
    subjectId?: string,
  ) {
    const assignment = await this.prisma.subjectTeacherAssignment.findFirst({
      where: {
        teacherId,
        classId,
        ...(subjectId ? { subjectId } : {}),
        isActive: true,
        deletedAt: null,
      },
      select: { id: true },
    });
    if (!assignment) throw new NotFoundException('Không tìm thấy phân công bộ môn phù hợp');
    return assignment;
  }


  private async refreshSubjectTeacherAssignmentKeywords(filters: {
    classId?: string;
    subjectId?: string;
    teacherId?: string;
  }): Promise<void> {
    const assignments = await this.prisma.subjectTeacherAssignment.findMany({
      where: filters,
      select: { id: true, teacherId: true, subjectId: true, classId: true },
    });
    const [teachers, subjects, classes] = await Promise.all([
      this.prisma.user.findMany({
        where: { id: { in: [...new Set(assignments.map((item) => item.teacherId))] } },
        select: { id: true, fullName: true, accountName: true },
      }),
      this.prisma.subject.findMany({
        where: { id: { in: [...new Set(assignments.map((item) => item.subjectId))] } },
        select: { id: true, code: true, name: true, vietnameseName: true },
      }),
      this.prisma.schoolClass.findMany({
        where: { id: { in: [...new Set(assignments.map((item) => item.classId))] } },
        select: { id: true, code: true, name: true },
      }),
    ]);
    const teachersById = new Map(teachers.map((teacher) => [teacher.id, teacher]));
    const subjectsById = new Map(subjects.map((subject) => [subject.id, subject]));
    const classesById = new Map(classes.map((schoolClass) => [schoolClass.id, schoolClass]));
    await Promise.all(
      assignments.map((assignment) => {
        const teacher = teachersById.get(assignment.teacherId);
        const subject = subjectsById.get(assignment.subjectId);
        const schoolClass = classesById.get(assignment.classId);
        return this.prisma.subjectTeacherAssignment.update({
          where: { id: assignment.id },
          data: {
            keyword: normalizeSearchKeyword(
              teacher?.fullName,
              teacher?.accountName,
              subject?.code,
              subject?.name,
              subject?.vietnameseName,
              schoolClass?.code,
              schoolClass?.name,
            ),
          },
        });
      }),
    );
  }

  private async refreshLearningMaterialKeywordsForSubject(subjectId: string): Promise<void> {
    const topics = await this.prisma.classTopic.findMany({
      where: { subjectId },
      select: { id: true },
    });
    await this.refreshLearningMaterialKeywordsForTopics(topics.map((topic) => topic.id));
  }

  private async refreshLearningMaterialKeywordsForClass(classId: string): Promise<void> {
    const topics = await this.prisma.classTopic.findMany({
      where: { classId },
      select: { id: true },
    });
    await this.refreshLearningMaterialKeywordsForTopics(topics.map((topic) => topic.id));
  }

  private async refreshLearningMaterialKeywordsForTopic(topicId: string): Promise<void> {
    await this.refreshLearningMaterialKeywordsForTopics([topicId]);
  }

  private async refreshLearningMaterialKeywordsForTopics(topicIds: string[]): Promise<void> {
    if (topicIds.length === 0) return;
    const materials = await this.prisma.learningMaterial.findMany({
      where: {
        OR: [
          { topicId: { in: topicIds } },
          { assignments: { some: { topicId: { in: topicIds } } } },
        ],
      },
      select: { id: true },
    });
    await this.refreshLearningMaterialKeywords(materials.map((material) => material.id));
  }

  private async refreshLearningMaterialKeywords(materialIds: string[]): Promise<void> {
    const uniqueIds = [...new Set(materialIds)];
    if (uniqueIds.length === 0) return;
    const materials = await this.prisma.learningMaterial.findMany({
      where: { id: { in: uniqueIds } },
      select: {
        id: true,
        originalName: true,
        mimeType: true,
        topicId: true,
        assignments: { select: { topicId: true } },
      },
    });
    const topicIds = [
      ...new Set(
        materials.flatMap((material) => [
          material.topicId,
          ...material.assignments.map((assignment) => assignment.topicId),
        ]).filter((topicId): topicId is string => Boolean(topicId)),
      ),
    ];
    const topics = topicIds.length > 0
      ? await this.prisma.classTopic.findMany({
          where: { id: { in: topicIds } },
          select: {
            id: true,
            classId: true,
            subjectId: true,
            name: true,
            description: true,
          },
        })
      : [];
    const [schoolClasses, subjects] = await Promise.all([
      this.prisma.schoolClass.findMany({
        where: { id: { in: [...new Set(topics.map((topic) => topic.classId))] } },
        select: { id: true, code: true, name: true },
      }),
      this.prisma.subject.findMany({
        where: { id: { in: [...new Set(topics.map((topic) => topic.subjectId))] } },
        select: { id: true, code: true, name: true, vietnameseName: true },
      }),
    ]);
    const topicsById = new Map(topics.map((topic) => [topic.id, topic]));
    const classesById = new Map(schoolClasses.map((schoolClass) => [schoolClass.id, schoolClass]));
    const subjectsById = new Map(subjects.map((subject) => [subject.id, subject]));

    await Promise.all(
      materials.map((material) => {
        const materialTopicIds = [
          ...new Set([
            material.topicId,
            ...material.assignments.map((assignment) => assignment.topicId),
          ].filter((topicId): topicId is string => Boolean(topicId))),
        ];
        return this.prisma.learningMaterial.update({
          where: { id: material.id },
          data: {
            keyword: normalizeSearchKeyword(
              material.originalName,
              material.mimeType,
              materialTopicIds.flatMap((topicId) => {
                const topic = topicsById.get(topicId);
                if (!topic) return [];
                const schoolClass = classesById.get(topic.classId);
                const subject = subjectsById.get(topic.subjectId);
                return [
                  topic.name,
                  topic.description,
                  schoolClass?.code,
                  schoolClass?.name,
                  subject?.code,
                  subject?.name,
                  subject?.vietnameseName,
                ];
              }),
            ),
          },
        });
      }),
    );
  }

  private validateMaterial(contentType: string, fileSize: number): void {
    const allowedTypes = new Set([
      'application/pdf',
      'application/msword',
      'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
      'application/vnd.ms-excel',
      'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      'application/vnd.ms-powerpoint',
      'application/vnd.openxmlformats-officedocument.presentationml.presentation',
      'application/zip',
      'application/x-zip-compressed',
      'application/octet-stream',
      'text/plain',
      'text/csv',
      'image/jpeg',
      'image/png',
      'image/webp',
    ]);
    if (!allowedTypes.has(contentType)) throw new BadRequestException('Loại tệp chưa được hỗ trợ');
    if (fileSize > 50 * 1024 * 1024) throw new BadRequestException('Dung lượng tệp tối đa là 50MB');
  }

  private async requireGradeComponent(id: string) {
    const component = await this.prisma.gradeComponent.findFirst({ where: { id, deletedAt: null } });
    if (!component) throw new NotFoundException('Không tìm thấy thành phần điểm');
    return component;
  }

  private async assertNoOtherActiveYear(tx: Prisma.TransactionClient, excludedId?: string) {
    const previous = await tx.academicYear.findMany({ where: { ...(excludedId ? { id: { not: excludedId } } : {}),
      status: AcademicYearStatus.ACTIVE, deletedAt: null }, select: { id: true } });
    if (previous.length) throw new ConflictException('Hãy kết thúc năm học đang hoạt động trước khi kích hoạt năm học mới');
  }

  private async assertYearCanClose(tx: Prisma.TransactionClient, id: string) {
    await tx.academicYear.update({ where: { id }, data: { updatedAt: new Date() } });
    const terms = await tx.term.findMany({ where: { academicYearId: id }, select: { id: true, status: true, displayOrder: true } });
    if (terms.length !== 2 || terms.some((term) => term.status !== 'LOCKED') || !terms.some((t) => t.displayOrder === 1) || !terms.some((t) => t.displayOrder === 2))
      throw new ConflictException('Hãy khóa cả Học kỳ 1 và Học kỳ 2 trước khi kết thúc năm học');
    await tx.term.updateMany({ where: { academicYearId: id }, data: { gradeRevision: { increment: 1 } } });
    if (await tx.courseOffering.count({ where: { academicYearId: id, status: 'OPEN' } }))
      throw new ConflictException('Hãy đóng các Course đang OPEN trước khi hoàn thành năm học');
    await assertAcademicWorkSettled(tx, terms.map((term) => term.id), [id], true);
  }

  private async academicTransaction<T>(work: (tx: Prisma.TransactionClient) => Promise<T>): Promise<T> {
    try {
      return await this.prisma.$transaction(async (tx) => {
        await tx.academicCalendarState.upsert({ where: { id: 'school-calendar' },
          create: { id: 'school-calendar', revision: 1 }, update: { revision: { increment: 1 } } });
        return work(tx);
      });
    } catch (error) {
      if (error instanceof Prisma.PrismaClientKnownRequestError && ['P2034', 'P2002'].includes(error.code))
        throw new ConflictException('Học kỳ hoặc bài kiểm tra vừa thay đổi; vui lòng tải lại và thử lại');
      throw error;
    }
  }

  private validateThptComponent(component: { code: string; weight: number; requiredColumns: number; teacherCanConfigureCalculation?: boolean }) {
    const weights: Record<string, number> = { TX: 1, GK: 2, CK: 3 };
    if (weights[component.code] !== component.weight || component.teacherCanConfigureCalculation) throw new BadRequestException('THPT dùng mã TX/GK/CK với hệ số cố định 1/2/3; không thay đổi cách tính');
    if (component.code === 'TX' ? ![2, 3, 4].includes(component.requiredColumns) : component.requiredColumns !== 1) throw new BadRequestException('TX có 2–4 cột theo số tiết/năm; GK và CK mỗi loại một cột. Cột chuyên đề được khai báo ở sổ điểm lớp');
  }

  private validateDateRange(startsAt: string, endsAt: string) {
    if (new Date(startsAt).getTime() >= new Date(endsAt).getTime()) throw new BadRequestException('Ngày bắt đầu phải trước ngày kết thúc');
  }

  private validateWithinParent(startsAt: string, endsAt: string, parentStartsAt: Date, parentEndsAt: Date) {
    if (new Date(startsAt) < parentStartsAt || new Date(endsAt) > parentEndsAt) throw new BadRequestException('Ngày học kỳ phải nằm trong khoảng thời gian của năm học');
  }

  private resolveYearStatus(status?: AcademicYearStatusDto, isActive?: boolean): AcademicYearStatus {
    return status ?? (isActive ? AcademicYearStatusDto.ACTIVE : AcademicYearStatusDto.UPCOMING);
  }

  private resolveTermStatus(status?: TermStatusDto, isActive?: boolean): TermStatus {
    return status ?? (isActive === true ? TermStatusDto.ACTIVE : TermStatusDto.UPCOMING);
  }
}

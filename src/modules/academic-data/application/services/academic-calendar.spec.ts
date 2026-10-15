import { BadRequestException } from '@nestjs/common';
import { AcademicDataService } from './academic-data.service';
import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../infrastructure/s3-storage.service';
import { AcademicYearStatusDto, TermStatusDto } from '../dto/academic-data.dto';

function setup() {
  const year = { id: 'year', startsAt: new Date('2026-08-01T00:00:00+07:00'), endsAt: new Date('2027-08-01T00:00:00+07:00'), status: 'ACTIVE', dateBoundaryMode: 'EXCLUSIVE' };
  const term = { id: 'term', academicYearId: 'year', startsAt: new Date('2026-09-01T00:00:00+07:00'), endsAt: new Date('2027-01-16T00:00:00+07:00'), displayOrder: 1, status: 'ACTIVE', dateBoundaryMode: 'EXCLUSIVE' };
  const db = {
    academicCalendarState: { upsert: jest.fn().mockResolvedValue({ revision: 1 }) },
    academicYear: { findFirst: jest.fn().mockResolvedValue(year), findMany: jest.fn().mockResolvedValue([]), create: jest.fn().mockResolvedValue({ id: 'new-year' }), update: jest.fn().mockResolvedValue(year), updateMany: jest.fn() },
    term: { findFirst: jest.fn().mockResolvedValue(term), findMany: jest.fn().mockResolvedValue([]), create: jest.fn(), createMany: jest.fn(), update: jest.fn().mockResolvedValue(term), updateMany: jest.fn() },
    schoolClass: { findMany: jest.fn().mockResolvedValue([]), findFirst: jest.fn().mockResolvedValue({ id: 'class', academicYearId: 'year' }) },
    gradeItem: { count: jest.fn().mockResolvedValue(0), findMany: jest.fn().mockResolvedValue([]) },
    exam: { count: jest.fn().mockResolvedValue(0), findMany: jest.fn().mockResolvedValue([]) },
    examAttempt: { count: jest.fn().mockResolvedValue(0) }, examStudentTeacherReview: { count: jest.fn().mockResolvedValue(0) },
    assignment: { count: jest.fn().mockResolvedValue(0), findMany: jest.fn().mockResolvedValue([]) },
    submission: { count: jest.fn().mockResolvedValue(0) }, classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([]) },
    attendanceSession: { count: jest.fn().mockResolvedValue(0) }, studentGrade: { count: jest.fn().mockResolvedValue(0) },
    courseOffering: { count: jest.fn().mockResolvedValue(0) }, gradebook: { count: jest.fn().mockResolvedValue(1) },
    subject: { findFirst: jest.fn().mockResolvedValue({ id: 'subject' }) }, gradeComponent: { create: jest.fn().mockResolvedValue({ id: 'component' }) },
    $transaction: jest.fn(),
  };
  db.$transaction.mockImplementation((work: (tx: typeof db) => unknown) => work(db));
  return { db, year, term, service: new AcademicDataService(db as unknown as PrismaService, {} as S3StorageService) };
}
const yearInput = { name: '2026-2027', startsAt: '2026-08-01', endsAt: '2027-07-31', status: AcademicYearStatusDto.UPCOMING,
  terms: [{ startsAt: '2026-09-01', endsAt: '2027-01-15' }, { startsAt: '2027-01-18', endsAt: '2027-05-31' }] };
describe('School-year and internal semester lifecycle', () => {
  it('requires explicit term calendars and creates both atomically with inactive flags', async () => {
    const { db, service } = setup();
    await service.createAcademicYear(yearInput);
    expect(db.academicCalendarState.upsert).toHaveBeenCalled();
    expect(db.term.createMany).toHaveBeenCalledWith({ data: expect.arrayContaining([
      expect.objectContaining({ displayOrder: 1, status: 'UPCOMING', isActive: false, endsAt: new Date('2027-01-16T00:00:00+07:00') }),
      expect.objectContaining({ displayOrder: 2, startsAt: new Date('2027-01-18T00:00:00+07:00') }),
    ]) as unknown });
    await expect(service.createAcademicYear({ ...yearInput, terms: [] })).rejects.toBeInstanceOf(BadRequestException);
  });
  it('rejects overlap and calendars outside their year', async () => {
    const { service } = setup();
    await expect(service.createAcademicYear({ ...yearInput, terms: [yearInput.terms[0], { startsAt: '2027-01-15', endsAt: '2027-05-31' }] })).rejects.toThrow('chồng lấn');
    await expect(service.createAcademicYear({ ...yearInput, terms: [{ startsAt: '2026-07-01', endsAt: '2027-01-15' }, yearInput.terms[1]] })).rejects.toThrow('nằm trong');
  });
  it('never implicitly closes an existing active year', async () => {
    const { db, service } = setup(); db.academicYear.findMany.mockResolvedValue([{ id: 'old-year' }] as never);
    await expect(service.createAcademicYear({ ...yearInput, status: AcademicYearStatusDto.ACTIVE })).rejects.toThrow('kết thúc năm học đang hoạt động');
    expect(db.academicYear.create).not.toHaveBeenCalled(); expect(db.academicYear.updateMany).not.toHaveBeenCalled();
  });
  it('permits completion with ungraded submissions but blocks locking', async () => {
    const { db, service, term } = setup();
    db.assignment.findMany.mockResolvedValue([{ id: 'assignment', status: 'ARCHIVED', lesson: { topic: { classId: 'class' } }, recipients: [] }] as never);
    db.submission.count.mockResolvedValue(1);
    await service.updateTerm('term', { status: TermStatusDto.COMPLETED });
    expect(db.term.update).toHaveBeenLastCalledWith(expect.objectContaining({ data: expect.objectContaining({ status: 'COMPLETED', isActive: false }) as unknown }));
    db.term.findFirst.mockResolvedValue({ ...term, status: 'COMPLETED' });
    await expect(service.updateTerm('term', { status: TermStatusDto.LOCKED })).rejects.toThrow('chưa chấm hoặc chưa trả');
  });
  it('blocks completion with running or future exam work', async () => {
    const { db, service } = setup();
    db.exam.findMany.mockResolvedValue([{ id: 'exam', status: 'SCHEDULED', published: true, settings: { endsAt: '2099-01-01' }, recipients: [] }] as never);
    await expect(service.updateTerm('term', { status: TermStatusDto.COMPLETED })).rejects.toThrow('lịch kiểm tra');
    db.examAttempt.count.mockResolvedValue(1);
    await expect(service.updateTerm('term', { status: TermStatusDto.COMPLETED })).rejects.toThrow('chưa nộp');
  });
  it('rejects reopening, skipping states and changing year identity', async () => {
    const { db, service, term } = setup();
    await expect(service.updateTerm('term', { status: TermStatusDto.LOCKED })).rejects.toThrow('lần lượt');
    await expect(service.updateTerm('term', { academicYearId: 'other' })).rejects.toThrow('chuyển học kỳ');
    db.term.findFirst.mockResolvedValue({ ...term, status: 'COMPLETED' });
    await expect(service.updateTerm('term', { status: TermStatusDto.ACTIVE })).rejects.toThrow('lần lượt');
  });
  it('rejects two active terms and dates changed after publication', async () => {
    const { db, service, term } = setup();
    db.term.findMany.mockResolvedValue([{ ...term, id: 'other', displayOrder: 2, startsAt: new Date('2027-01-18'), endsAt: new Date('2027-06-01') }]);
    await expect(service.updateTerm('term', { status: TermStatusDto.ACTIVE })).rejects.toThrow('kết thúc học kỳ');
    db.term.findMany.mockResolvedValue([]); db.gradeItem.count.mockResolvedValue(1);
    await expect(service.updateTerm('term', { endsAt: '2027-01-14' })).rejects.toThrow('đã có hoạt động');
  });
  it('requires two locked terms for year completion, then preserves term histories', async () => {
    const { db, service, term } = setup();
    db.term.findMany.mockResolvedValue([{ ...term, status: 'COMPLETED' }, { ...term, id: 't2', displayOrder: 2, status: 'LOCKED' }]);
    await expect(service.updateAcademicYear('year', { status: AcademicYearStatusDto.COMPLETED })).rejects.toThrow('khóa cả');
    db.term.findMany.mockResolvedValue([{ ...term, status: 'LOCKED' }, { ...term, id: 't2', displayOrder: 2, status: 'LOCKED' }]);
    await service.updateAcademicYear('year', { status: AcademicYearStatusDto.COMPLETED });
    expect(db.term.updateMany).toHaveBeenCalledWith(expect.objectContaining({ data: { gradeRevision: { increment: 1 } } }));
  });
  it('does not alter the legacy assessment component coefficients', async () => {
    const { service } = setup();
    await expect(service.createGradeComponent({ subjectId: 'subject', code: 'TX', name: 'TX', weight: 40, requiredColumns: 3 })).rejects.toThrow('hệ số cố định');
  });
});

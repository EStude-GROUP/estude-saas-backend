import { PrismaClient } from '@prisma/client';
import { mkdirSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { exclusiveEnd } from '../src/modules/academic-data/domain/academic-dates';

async function main() {
  const db = new PrismaClient();
  try {
    const [years, terms, classes, books, items, unverifiedLinks] = await Promise.all([
      db.academicYear.findMany(),
      db.term.findMany(),
      db.schoolClass.findMany({ select: { id: true, academicYearId: true } }),
      db.gradebook.findMany({ select: { id: true, resultMode: true, policyVersion: true } }),
      db.gradeItem.findMany({
        select: {
          id: true,
          classId: true,
          subjectId: true,
          academicYearId: true,
          termId: true,
          assessmentPurpose: true,
          attemptPolicy: true,
          policyVersion: true,
        },
      }),
      db.parentStudentLink.count({
        where: { OR: [{ status: null }, { status: { isSet: false } }] },
      }),
    ]);
    const liveYears = years.filter((y) => !y.deletedAt),
      liveTerms = terms.filter((t) => !t.deletedAt);
    const conflicts: string[] = [];
    if (liveYears.filter((y) => y.status === 'ACTIVE').length > 1)
      conflicts.push('Nhiều năm đang ACTIVE');
    for (const year of liveYears) {
      const scoped = liveTerms.filter((t) => t.academicYearId === year.id);
      if (scoped.filter((t) => t.status === 'ACTIVE').length > 1)
        conflicts.push('Một năm có nhiều kỳ ACTIVE');
      if (scoped.some((t) => t.status === 'ACTIVE') && year.status !== 'ACTIVE')
        conflicts.push('Kỳ ACTIVE ngoài năm ACTIVE');
      if (
        new Set(scoped.map((t) => t.displayOrder)).size !== scoped.length ||
        scoped.some((t) => ![1, 2].includes(t.displayOrder))
      )
        conflicts.push('Thứ tự học kỳ trùng hoặc không hợp lệ');
      for (const term of scoped) {
        if (
          term.startsAt >= exclusiveEnd(term) ||
          term.startsAt < year.startsAt ||
          exclusiveEnd(term) > exclusiveEnd(year)
        )
          conflicts.push('Ngày học kỳ không khớp năm');
      }
      const ordered = [...scoped].sort((a, b) => a.displayOrder - b.displayOrder);
      if (ordered.length === 2 && exclusiveEnd(ordered[0]) > ordered[1].startsAt)
        conflicts.push('Hai học kỳ chồng lấn hoặc sai thứ tự');
    }
    const contextIssues = items.filter(
      (i) =>
        !classes.some((c) => c.id === i.classId && c.academicYearId === i.academicYearId) ||
        !terms.some((t) => t.id === i.termId && t.academicYearId === i.academicYearId),
    ).length;
    const report = {
      years: years.length,
      terms: terms.length,
      gradebooks: books.length,
      gradeItems: items.length,
      calendarConflicts: conflicts.length,
      contextIssues,
      yearFlagsToNormalize: years.filter(
        (y) => y.isActive !== (!y.deletedAt && y.status === 'ACTIVE'),
      ).length,
      termFlagsToNormalize: terms.filter(
        (t) => t.isActive !== (!t.deletedAt && t.status === 'ACTIVE'),
      ).length,
      legacyBooksToMark: books.filter((b) => !b.resultMode).length,
      legacyPurposesToReview: items.filter(
        (i) => !i.assessmentPurpose || i.assessmentPurpose === 'LEGACY_REVIEW',
      ).length,
      parentLinksToReview: unverifiedLinks,
    };
    console.log(JSON.stringify(report, null, 2));
    if (!process.argv.includes('--apply')) {
      console.log('Audit chỉ đọc. Điểm, ngày lịch sử và quyền phụ huynh chưa bị thay đổi.');
      return;
    }
    if (conflicts.length || contextIssues)
      throw new Error('Cần xử lý các xung đột ngữ cảnh trước khi chuẩn bị dữ liệu.');
    const dir = resolve('backups/internal-results');
    mkdirSync(dir, { recursive: true, mode: 0o700 });
    const backup = resolve(
      dir,
      `calendar-metadata-${new Date().toISOString().replace(/[:.]/g, '-')}.json`,
    );
    writeFileSync(backup, JSON.stringify({ years, terms, books, items }, null, 2), { mode: 0o600 });
    for (const year of years) {
      const active = !year.deletedAt && year.status === 'ACTIVE';
      if (year.isActive !== active)
        await db.academicYear.update({ where: { id: year.id }, data: { isActive: active } });
    }
    for (const term of terms) {
      const active = !term.deletedAt && term.status === 'ACTIVE';
      if (term.isActive !== active)
        await db.term.update({ where: { id: term.id }, data: { isActive: active } });
    }
    for (const book of books.filter((b) => !b.resultMode))
      await db.gradebook.update({
        where: { id: book.id },
        data: { resultMode: 'LEGACY', policyVersion: 1 },
      });
    // Unknown historical purpose is explicitly quarantined, never inferred as REGULAR.
    for (const item of items.filter((i) => !i.assessmentPurpose))
      await db.gradeItem.update({
        where: { id: item.id },
        data: { assessmentPurpose: 'LEGACY_REVIEW' },
      });
    await db.academicCalendarState.upsert({
      where: { id: 'school-calendar' },
      create: { id: 'school-calendar', revision: 0 },
      update: {},
    });
    for (const [collection, indexes] of [
      [
        'academic_years',
        [
          {
            key: { status: 1 },
            name: 'single_active_academic_year',
            unique: true,
            partialFilterExpression: { status: 'ACTIVE', deleted_at: null },
          },
        ],
      ],
      [
        'terms',
        [
          {
            key: { academic_year_id: 1, status: 1 },
            name: 'single_active_term_per_year',
            unique: true,
            partialFilterExpression: { status: 'ACTIVE', deleted_at: null },
          },
          {
            key: { academic_year_id: 1, display_order: 1 },
            name: 'live_term_order_per_year',
            unique: true,
            partialFilterExpression: { deleted_at: null },
          },
        ],
      ],
    ] as const)
      await db.$runCommandRaw({ createIndexes: collection, indexes: [...indexes] });
    console.log(`Đã chuẩn bị metadata và index. Backup: ${backup}`);
    console.log(
      'Không đổi ngày lịch sử, điểm nguồn, snapshot công bố hoặc trạng thái liên kết phụ huynh. Chạy lại audit để xác minh.',
    );
  } finally {
    await db.$disconnect();
  }
}
main().catch(() => {
  console.error(
    'Không hoàn thành chuẩn bị dữ liệu. Kiểm tra kết nối và các xung đột trong báo cáo; không tự đổi ngữ cảnh hoặc quyền truy cập.',
  );
  process.exitCode = 1;
});

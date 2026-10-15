import { PrismaClient } from '@prisma/client';

// Additive and scoped to gradebooks; never use db push against shared MongoDB.
// Default is read-only. Apply explicitly with --apply after reviewing the audit.
async function main() {
  const prisma = new PrismaClient();
  try {
    const invalidTerms = await prisma.term.findMany({
      where: { deletedAt: null },
      select: { id: true, academicYearId: true, name: true, displayOrder: true, status: true },
    });
    const seen = new Set<string>();
    const activeYears = new Set<string>();
    let issues = 0;
    for (const term of invalidTerms) {
      const key = `${term.academicYearId}:${term.displayOrder}`;
      if (
        ![1, 2].includes(term.displayOrder) ||
        seen.has(key) ||
        (term.status === 'ACTIVE' && activeYears.has(term.academicYearId))
      ) {
        console.error(
          `Review term ${term.id}: ${term.name} (order ${term.displayOrder}, ${term.status})`,
        );
        issues++;
      }
      seen.add(key);
      if (term.status === 'ACTIVE') activeYears.add(term.academicYearId);
    }
    const legacyComponents = await prisma.gradeComponent.count({
      where: {
        isActive: true,
        OR: [
          { weight: { gt: 3 } },
          { teacherCanConfigureCalculation: true },
          { code: { notIn: ['TX', 'GK', 'CK'] } },
        ],
      },
    });
    console.log(
      `Term conflicts: ${issues}. Legacy percentage components to review: ${legacyComponents}.`,
    );
    if (!process.argv.includes('--apply')) {
      console.log(
        'Read-only audit. No records or indexes changed. Use --apply to prepare the new gradebook collections.',
      );
      return;
    }
    if (issues) throw new Error('Resolve term conflicts before preparing gradebooks.');
    for (const [collection, indexes] of [
      [
        'gradebooks',
        [
          {
            key: { class_id: 1, subject_id: 1, term_id: 1 },
            name: 'gradebooks_class_id_subject_id_term_id_key',
            unique: true,
          },
          { key: { term_id: 1 }, name: 'gradebooks_term_id_idx' },
        ],
      ],
      [
        'student_grade_records',
        [
          {
            key: { gradebook_id: 1, student_id: 1 },
            name: 'student_grade_records_gradebook_id_student_id_key',
            unique: true,
          },
          { key: { student_id: 1 }, name: 'student_grade_records_student_id_idx' },
        ],
      ],
      [
        'grade_record_audits',
        [
          {
            key: { gradebook_id: 1, student_id: 1, created_at: 1 },
            name: 'grade_record_audits_gradebook_id_student_id_created_at_idx',
          },
        ],
      ],
    ] as const) {
      await prisma.$runCommandRaw({ createIndexes: collection, indexes: [...indexes] });
    }
    await prisma.$runCommandRaw({
      update: 'terms',
      updates: [
        {
          q: { grade_revision: { $exists: false } },
          u: { $set: { grade_revision: 0 } },
          multi: true,
        },
      ],
    });
    console.log(
      'Gradebook indexes and term revisions are ready. Existing exam scores and grade components were preserved.',
    );
  } finally {
    await prisma.$disconnect();
  }
}
void main().catch((error: unknown) => {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
});

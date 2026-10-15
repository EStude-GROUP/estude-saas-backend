import { PrismaClient } from '@prisma/client';

// Only attribute old alerts whose exact generated student identity line can be
// verified against a student enrolled in that notification's class. Never guess
// from a name or a parent's first child. Read-only unless --apply is supplied.
async function main() {
  const prisma = new PrismaClient();
  try {
    const rows = await prisma.notification.findMany({
      where: {
        actionUrl: '/parent#learning-alerts',
        OR: [{ studentId: null }, { studentId: { isSet: false } }],
      },
      select: { id: true, classId: true, message: true },
    });
    let matched = 0;
    let unresolved = 0;
    for (const row of rows) {
      const identityLine = row.message.split(/\r?\n/).find((line) => line.startsWith('Học sinh: '));
      const accountName = identityLine?.match(/\(([^()]+)\)$/)?.[1];
      const student =
        accountName && row.classId
          ? await prisma.user.findUnique({
              where: { accountName },
              select: {
                id: true,
                fullName: true,
                accountName: true,
                role: true,
                classStudentEnrollments: { where: { classId: row.classId }, select: { id: true } },
              },
            })
          : null;
      if (
        !student ||
        student.role !== 'STUDENT' ||
        !student.classStudentEnrollments.length ||
        identityLine !== `Học sinh: ${student.fullName} (${student.accountName})`
      ) {
        unresolved++;
        continue;
      }
      matched++;
      if (process.argv.includes('--apply'))
        await prisma.notification.updateMany({
          where: { id: row.id, OR: [{ studentId: null }, { studentId: { isSet: false } }] },
          data: {
            studentId: student.id,
            actionUrl: `/parent/dashboard/${student.id}#learning-alerts`,
          },
        });
    }
    console.log(
      JSON.stringify({
        mode: process.argv.includes('--apply') ? 'apply' : 'audit',
        scanned: rows.length,
        matched,
        unresolved,
      }),
    );
  } finally {
    await prisma.$disconnect();
  }
}
void main().catch((error: unknown) => {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
});

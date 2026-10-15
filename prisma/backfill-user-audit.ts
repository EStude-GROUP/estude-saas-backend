import { PrismaClient, UserRole } from '@prisma/client';

const prisma = new PrismaClient();

function readRole(): UserRole | undefined {
  const role = process.env.USER_AUDIT_BACKFILL_ROLE?.trim().toUpperCase();
  if (!role) return undefined;
  if (role !== UserRole.TEACHER && role !== UserRole.STUDENT) {
    throw new Error('USER_AUDIT_BACKFILL_ROLE chỉ nhận TEACHER hoặc STUDENT');
  }
  return role;
}

async function main(): Promise<void> {
  const role = readRole();
  const adminAccountName = (
    process.env.USER_AUDIT_ADMIN_ACCOUNT_NAME ||
    process.env.ADMIN_ACCOUNT_NAME ||
    'adminestude'
  )
    .trim()
    .toLowerCase();

  const admin = await prisma.user.findUnique({
    where: { accountName: adminAccountName },
    select: { id: true, accountName: true, fullName: true, role: true },
  });
  if (!admin || admin.role !== UserRole.ADMIN) {
    throw new Error(`Không tìm thấy tài khoản ADMIN "${adminAccountName}"`);
  }

  const targets = await prisma.user.findMany({
    where: {
      role: role ?? { in: [UserRole.TEACHER, UserRole.STUDENT] },
      OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
    },
    orderBy: [{ createdAt: 'asc' }, { id: 'asc' }],
    select: { id: true },
  });

  if (targets.length === 0) {
    console.log('Không có tài khoản giáo viên hoặc học sinh nào để cập nhật.');
    return;
  }

  const updatedByAt = new Date();
  const result = await prisma.user.updateMany({
    where: { id: { in: targets.map((user) => user.id) } },
    data: {
      updatedById: admin.id,
      updatedByAccountName: admin.accountName,
      updatedByAt,
    },
  });

  console.log(
    `Đã backfill ${result.count}/${targets.length} tài khoản với người cập nhật ${admin.fullName} (${admin.accountName}) lúc ${updatedByAt.toISOString()}.`,
  );
}

main()
  .catch((error: unknown) => {
    console.error('Không thể backfill người cập nhật cho tài khoản', error);
    process.exitCode = 1;
  })
  .finally(async () => {
    await prisma.$disconnect();
  });

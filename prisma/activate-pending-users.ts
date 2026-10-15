import { Prisma, PrismaClient, UserStatus } from '@prisma/client';

const prisma = new PrismaClient();

async function main(): Promise<void> {
  const where: Prisma.UserWhereInput = {
    status: UserStatus.PENDING,
    OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
  };

  const pendingCount = await prisma.user.count({ where });
  if (pendingCount === 0) {
    console.log('Không có tài khoản đang chờ nào cần chuyển sang trạng thái hoạt động.');
    return;
  }

  const result = await prisma.user.updateMany({
    where,
    data: { status: UserStatus.ACTIVE },
  });

  console.log(
    `Đã chuyển ${result.count}/${pendingCount} tài khoản từ PENDING sang ACTIVE.`,
  );
}

main()
  .catch((error: unknown) => {
    console.error('Không thể cập nhật trạng thái tài khoản', error);
    process.exitCode = 1;
  })
  .finally(async () => {
    await prisma.$disconnect();
  });

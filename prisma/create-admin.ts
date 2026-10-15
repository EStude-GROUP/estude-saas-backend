import { PrismaClient, UserRole, UserStatus } from '@prisma/client';
import argon2 from 'argon2';
import { ACCOUNT_NAME_REGEX } from '../src/common/constants/security.constants';
import { normalizeSearchKeyword } from '../src/common/utils/search-keyword.util';

const prisma = new PrismaClient();

const STRONG_PASSWORD_REGEX = /^(?=.*[a-z])(?=.*[A-Z])(?=.*\d)(?=.*[^A-Za-z\d])[^\s]{8,128}$/;

function requireEnvironmentVariable(name: string): string {
  const value = process.env[name]?.trim();

  if (!value) {
    throw new Error(`Thiếu biến môi trường ${name}`);
  }

  return value;
}

async function main(): Promise<void> {
  const accountName = requireEnvironmentVariable('ADMIN_ACCOUNT_NAME').toLowerCase();
  const password = requireEnvironmentVariable('ADMIN_PASSWORD');
  const fullName = process.env.ADMIN_FULL_NAME?.trim() || 'EStude Administrator';

  if (!ACCOUNT_NAME_REGEX.test(accountName)) {
    throw new Error(
      'ADMIN_ACCOUNT_NAME phải dài từ 3 đến 50 ký tự và chỉ gồm chữ cái, chữ số, dấu chấm, gạch dưới hoặc gạch ngang',
    );
  }

  if (fullName.length < 2 || fullName.length > 150) {
    throw new Error('ADMIN_FULL_NAME phải dài từ 2 đến 150 ký tự');
  }

  if (!STRONG_PASSWORD_REGEX.test(password)) {
    throw new Error(
      'ADMIN_PASSWORD phải dài từ 8 đến 128 ký tự, gồm chữ hoa, chữ thường, chữ số và ký tự đặc biệt',
    );
  }

  const passwordHash = await argon2.hash(password, {
    type: argon2.argon2id,
    memoryCost: 65536,
    timeCost: 3,
    parallelism: 1,
  });

  const admin = await prisma.user.upsert({
    where: { accountName },
    update: {
      fullName,
      keyword: normalizeSearchKeyword(fullName, accountName),
      passwordHash,
      role: UserRole.ADMIN,
      status: UserStatus.ACTIVE,
      deletedAt: null,
    },
    create: {
      accountName,
      fullName,
      keyword: normalizeSearchKeyword(fullName, accountName),
      passwordHash,
      role: UserRole.ADMIN,
      status: UserStatus.ACTIVE,
      avatarUrl: null,
      lastLoginAt: null,
      deletedAt: null,
    },
    select: {
      id: true,
      accountName: true,
      fullName: true,
      role: true,
      status: true,
    },
  });

  console.log('Đã tạo/cập nhật tài khoản admin:', admin);
}

main()
  .catch((error: unknown) => {
    console.error('Không thể tạo tài khoản admin', error);
    process.exitCode = 1;
  })
  .finally(async () => {
    await prisma.$disconnect();
  });

import { PrismaService } from '../../../../database/prisma.service';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { PrismaAuthRepository } from './prisma-auth.repository';
import { UserResponseDto } from '../../application/dto/user-response.dto';
import type { UserRecord } from '../../../../common/interfaces/user-record.interface';

describe('Persistent student setup flag', () => {
  it('sets the missing first-login flag before updating lastLoginAt, within the session transaction', async () => {
    const order: string[] = [];
    const tx = {
      user: {
        updateMany: jest.fn((input: { where: { role: UserRole; AND: unknown[] } }) => {
          expect(input.where.role).toBe(UserRole.STUDENT);
          order.push('mark-required');
          return Promise.resolve({ count: 1 });
        }),
        update: jest.fn(() => {
          order.push('login-date');
          return Promise.resolve({ role: UserRole.STUDENT, mustChangePassword: true });
        }),
      },
      refreshSession: {
        create: jest.fn(() => {
          order.push('session');
          return Promise.resolve();
        }),
      },
    };
    const prisma = {
      $transaction: jest.fn((work: (db: typeof tx) => Promise<unknown>) => work(tx)),
    };
    const repo = new PrismaAuthRepository(prisma as unknown as PrismaService);
    const user = await repo.createLoginSession(
      {
        id: 's',
        userId: 'u',
        refreshTokenHash: 'h',
        userAgent: null,
        ipAddress: null,
        expiresAt: new Date(),
      },
      new Date(),
      true,
    );
    expect(order).toEqual(['mark-required', 'login-date', 'session']);
    expect(user.mustChangePassword).toBe(true);
    expect(tx.user.updateMany).toHaveBeenCalledTimes(1);
    const marked = tx.user.updateMany.mock.calls[0][0];
    expect(marked.where.role).toBe(UserRole.STUDENT);
    expect(marked.where.AND).toHaveLength(2);
  });
  it('keeps configured/returning accounts unlocked and legacy first-time students required', () => {
    const record = { role: UserRole.STUDENT, lastLoginAt: null } as UserRecord;
    expect(UserResponseDto.fromRecord(record).requiresFirstLoginSetup).toBe(true);
    expect(
      UserResponseDto.fromRecord({ ...record, lastLoginAt: new Date() }).requiresFirstLoginSetup,
    ).toBe(false);
    expect(
      UserResponseDto.fromRecord({ ...record, mustChangePassword: true, lastLoginAt: new Date() })
        .requiresFirstLoginSetup,
    ).toBe(true);
    expect(
      UserResponseDto.fromRecord({ ...record, mustChangePassword: false }).requiresFirstLoginSetup,
    ).toBe(false);
    expect(
      UserResponseDto.fromRecord({ ...record, role: UserRole.TEACHER }).requiresFirstLoginSetup,
    ).toBe(false);
  });
});

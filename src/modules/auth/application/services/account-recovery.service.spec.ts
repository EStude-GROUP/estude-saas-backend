import { ConfigService } from '@nestjs/config';
import { AuthOtpChallenge } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { UserRecord } from '../../../../common/interfaces/user-record.interface';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { AuthPortal } from '../../../../common/enums/auth-portal.enum';
import { AuthRepository } from '../../domain/repositories/auth.repository';
import { GmailOtpMailer } from '../../infrastructure/services/gmail-otp-mailer';
import { AccountRecoveryService } from './account-recovery.service';

function fixture() {
  const user: UserRecord = {
    id: '507f1f77bcf86cd799439011',
    accountName: 'student.test',
    fullName: 'Student',
    passwordHash: 'old-hash',
    role: UserRole.STUDENT,
    status: UserStatus.ACTIVE,
    avatarUrl: null,
    email: 'student@example.test',
    mustChangePassword: false,
    lastLoginAt: new Date(),
    createdAt: new Date(),
    updatedAt: new Date(),
    deletedAt: null,
  };
  const rows = new Map<string, AuthOtpChallenge>();
  const mailer = {
    assertConfigured: jest.fn(),
    send: jest
      .fn<Promise<void>, [string, string, 'RESET_PASSWORD' | 'FIRST_LOGIN']>()
      .mockResolvedValue(undefined),
  };
  const users = {
    findUserByAccountName: jest.fn<Promise<UserRecord | null>, [string]>().mockResolvedValue(user),
    findUserById: jest.fn<Promise<UserRecord | null>, [string]>().mockResolvedValue(user),
  };
  const tx = {
    authOtpChallenge: {
      findUnique: jest.fn(({ where }: { where: { id: string } }) =>
        Promise.resolve(rows.get(where.id) ?? null),
      ),
      upsert: jest.fn(({ create }: { create: AuthOtpChallenge }) => {
        rows.set(create.id, { ...create });
        return Promise.resolve();
      }),
      updateMany: jest.fn(
        ({
          where,
          data,
        }: {
          where: {
            id: string;
            codeHash: string;
            expiresAt: { gt: Date };
            attempts?: { lt: number };
          };
          data: { attempts?: { increment: number }; consumedAt?: Date };
        }) => {
          const row = rows.get(where.id);
          if (
            !row ||
            row.codeHash !== where.codeHash ||
            row.consumedAt ||
            row.expiresAt <= where.expiresAt.gt ||
            (where.attempts && row.attempts >= where.attempts.lt)
          )
            return Promise.resolve({ count: 0 });
          if (data.attempts) row.attempts += data.attempts.increment;
          if (data.consumedAt) row.consumedAt = data.consumedAt;
          return Promise.resolve({ count: 1 });
        },
      ),
      deleteMany: jest.fn(({ where }: { where: { id: string; codeHash: string } }) => {
        if (rows.get(where.id)?.codeHash === where.codeHash) rows.delete(where.id);
        return Promise.resolve({ count: 1 });
      }),
    },
    user: {
      findUnique: jest.fn(() => Promise.resolve(user)),
      updateMany: jest.fn(({ data }: { data: Partial<UserRecord> }) => {
        Object.assign(user, data);
        return Promise.resolve({ count: 1 });
      }),
    },
    refreshSession: {
      updateMany: jest
        .fn<
          Promise<{ count: number }>,
          [{ where: { userId: string }; data: { revokedAt: Date } }]
        >()
        .mockResolvedValue({ count: 2 }),
    },
  };
  const prisma = {
    ...tx,
    $transaction: jest.fn((work: (client: typeof tx) => Promise<void>) => work(tx)),
  };
  const hasher = {
    verify: jest.fn((_hash: string, password: string) => Promise.resolve(password === 'Old@12345')),
    hash: jest.fn().mockResolvedValue('new-hash'),
  };
  const service = new AccountRecoveryService(
    prisma as unknown as PrismaService,
    users as unknown as AuthRepository,
    hasher,
    mailer as unknown as GmailOtpMailer,
    new ConfigService({
      jwt: { refreshSecret: 'test-only-secret-for-otp-hmac-with-32-characters' },
    }),
  );
  const payload = (id: string, code = mailer.send.mock.calls.at(-1)?.[1] ?? '') => ({
    challengeId: id,
    code,
    newPassword: 'New@12345',
    confirmNewPassword: 'New@12345',
  });
  return { service, user, rows, mailer, users, tx, hasher, payload };
}

describe('AccountRecoveryService', () => {
  beforeEach(() => {
    jest.useFakeTimers();
    jest.setSystemTime(new Date('2026-10-06T08:00:00Z'));
  });
  afterEach(() => jest.useRealTimers());

  it('stores only a keyed OTP hash, returns no email/code, and revokes every session atomically', async () => {
    const f = fixture();
    const challenge = await f.service.requestPasswordReset(AuthPortal.STUDENT, ' STUDENT.TEST ');
    const code = f.mailer.send.mock.calls[0][1];
    expect(code).toMatch(/^\d{6}$/);
    expect(Object.keys(challenge).sort()).toEqual(['challengeId', 'expiresIn', 'retryAfter']);
    expect(f.rows.get(challenge.challengeId)?.codeHash).not.toBe(code);
    expect(f.users.findUserByAccountName).toHaveBeenCalledWith('student.test');
    await f.service.resetPassword(AuthPortal.STUDENT, f.payload(challenge.challengeId));
    expect(f.user.passwordHash).toBe('new-hash');
    expect(f.user.emailVerifiedAt).toBeInstanceOf(Date);
    expect(f.tx.refreshSession.updateMany).toHaveBeenCalledTimes(1);
    const revoked = f.tx.refreshSession.updateMany.mock.calls[0][0];
    expect(revoked.where.userId).toBe(f.user.id);
    expect(revoked.data.revokedAt).toBeInstanceOf(Date);
    await expect(
      f.service.resetPassword(AuthPortal.STUDENT, f.payload(challenge.challengeId)),
    ).rejects.toMatchObject({ status: 400 });
  });

  it('returns the same response and cooldown for unknown, wrong-portal and locked accounts', async () => {
    for (const kind of ['unknown', 'wrong-portal', 'locked', 'no-email']) {
      const f = fixture();
      if (kind === 'unknown') f.users.findUserByAccountName.mockResolvedValue(null);
      if (kind === 'wrong-portal') f.user.role = UserRole.TEACHER;
      if (kind === 'locked') f.user.status = UserStatus.LOCKED;
      if (kind === 'no-email') f.user.email = null;
      const challenge = await f.service.requestPasswordReset(AuthPortal.STUDENT, 'student.test');
      expect(challenge.challengeId).toMatch(/^[a-f0-9]{24}$/);
      expect(challenge.expiresIn).toBe(600);
      expect(challenge.retryAfter).toBe(60);
      expect(f.mailer.send).not.toHaveBeenCalled();
      await expect(
        f.service.requestPasswordReset(AuthPortal.STUDENT, 'student.test'),
      ).rejects.toMatchObject({ status: 429 });
    }
  });

  it('rejects expired and wrong-purpose OTPs without changing credentials', async () => {
    const f = fixture();
    const challenge = await f.service.requestPasswordReset(AuthPortal.STUDENT, 'student.test');
    await expect(
      f.service.resetPassword(AuthPortal.TEACHER, f.payload(challenge.challengeId)),
    ).rejects.toMatchObject({ status: 400 });
    jest.advanceTimersByTime(600_001);
    await expect(
      f.service.resetPassword(AuthPortal.STUDENT, f.payload(challenge.challengeId)),
    ).rejects.toMatchObject({ status: 400 });
    expect(f.tx.user.updateMany).not.toHaveBeenCalled();
  });

  it('limits wrong guesses to five including concurrent requests', async () => {
    const f = fixture();
    const challenge = await f.service.requestPasswordReset(AuthPortal.STUDENT, 'student.test');
    const correct = f.mailer.send.mock.calls[0][1];
    const wrong = correct === '000000' ? '000001' : '000000';
    const results = await Promise.allSettled(
      Array.from({ length: 8 }, () =>
        f.service.resetPassword(AuthPortal.STUDENT, f.payload(challenge.challengeId, wrong)),
      ),
    );
    expect(results.every((result) => result.status === 'rejected')).toBe(true);
    expect(f.rows.get(challenge.challengeId)?.attempts).toBe(5);
    await expect(
      f.service.resetPassword(AuthPortal.STUDENT, f.payload(challenge.challengeId, correct)),
    ).rejects.toMatchObject({ status: 400 });
  });

  it('invalidates the previous OTP on resend and caps mail sends per account', async () => {
    const f = fixture();
    const first = await f.service.requestPasswordReset(AuthPortal.STUDENT, 'student.test');
    const oldHash = f.rows.get(first.challengeId)?.codeHash;
    const oldCode = f.mailer.send.mock.calls[0][1];
    jest.advanceTimersByTime(60_000);
    await f.service.requestPasswordReset(AuthPortal.STUDENT, 'student.test');
    expect(f.rows.get(first.challengeId)?.codeHash).not.toBe(oldHash);
    const currentCode = f.mailer.send.mock.calls[1][1];
    if (currentCode !== oldCode)
      await expect(
        f.service.resetPassword(AuthPortal.STUDENT, f.payload(first.challengeId, oldCode)),
      ).rejects.toMatchObject({ status: 400 });
    for (let i = 0; i < 3; i++) {
      jest.advanceTimersByTime(60_000);
      await f.service.requestPasswordReset(AuthPortal.STUDENT, 'student.test');
    }
    jest.advanceTimersByTime(60_000);
    await expect(
      f.service.requestPasswordReset(AuthPortal.STUDENT, 'student.test'),
    ).rejects.toMatchObject({ status: 429 });
  });

  it.each(['email', 'password', 'disabled'])(
    'rejects reset when the account %s changed after issuing the OTP',
    async (kind) => {
      const f = fixture();
      const challenge = await f.service.requestPasswordReset(AuthPortal.STUDENT, 'student.test');
      if (kind === 'email') f.user.email = 'changed@example.test';
      if (kind === 'password') f.user.passwordHash = 'changed-hash';
      if (kind === 'disabled') f.user.status = UserStatus.LOCKED;
      await expect(
        f.service.resetPassword(AuthPortal.STUDENT, f.payload(challenge.challengeId)),
      ).rejects.toMatchObject({ status: 400 });
      expect(f.tx.user.updateMany).not.toHaveBeenCalled();
    },
  );

  it('verifies the exact email and changes default password together on first login', async () => {
    const f = fixture();
    f.user.mustChangePassword = true;
    const challenge = await f.service.requestFirstLoginOtp(f.user.id, ' NEW@EXAMPLE.TEST ');
    await expect(
      f.service.completeFirstLogin(f.user.id, {
        ...f.payload(challenge.challengeId),
        email: 'other@example.test',
      }),
    ).rejects.toMatchObject({ status: 400 });
    await f.service.completeFirstLogin(f.user.id, {
      ...f.payload(challenge.challengeId),
      email: 'new@example.test',
    });
    expect(f.user.email).toBe('new@example.test');
    expect(f.user.mustChangePassword).toBe(false);
    expect(f.user.firstLoginCompletedAt).toBeInstanceOf(Date);
    expect(f.user.emailVerifiedAt).toBeInstanceOf(Date);
    expect(f.tx.refreshSession.updateMany).toHaveBeenCalled();
  });

  it('rejects setup for an already configured student and refuses unchanged passwords', async () => {
    const f = fixture();
    await expect(
      f.service.requestFirstLoginOtp(f.user.id, 'new@example.test'),
    ).rejects.toMatchObject({ status: 403 });
    f.user.mustChangePassword = true;
    const challenge = await f.service.requestFirstLoginOtp(f.user.id, 'new@example.test');
    await expect(
      f.service.completeFirstLogin(f.user.id, {
        ...f.payload(challenge.challengeId),
        email: 'new@example.test',
        newPassword: 'Old@12345',
        confirmNewPassword: 'Old@12345',
      }),
    ).rejects.toMatchObject({ status: 400 });
    expect(f.tx.user.updateMany).not.toHaveBeenCalled();
  });

  it('does not disclose SMTP send failures in public reset responses', async () => {
    const f = fixture();
    f.mailer.send.mockRejectedValue(new Error('SMTP failed'));
    const result = await f.service.requestPasswordReset(AuthPortal.STUDENT, 'student.test');
    expect(result.challengeId).toBeDefined();
    await expect(
      f.service.requestPasswordReset(AuthPortal.STUDENT, 'student.test'),
    ).rejects.toMatchObject({ status: 429 });
  });

  it('reports first-login SMTP failures and permits retry without consuming the OTP', async () => {
    const f = fixture();
    f.user.mustChangePassword = true;
    f.mailer.send.mockRejectedValue(new Error('SMTP failed'));
    await expect(f.service.requestFirstLoginOtp(f.user.id, 'new@example.test')).rejects.toThrow(
      'SMTP failed',
    );
    expect(f.rows.size).toBe(0);
    expect(f.user.mustChangePassword).toBe(true);
  });
});

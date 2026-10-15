import {
  BadRequestException,
  ForbiddenException,
  Injectable,
  HttpException,
  HttpStatus,
  Logger,
} from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { Interval } from '@nestjs/schedule';
import { AuthOtpChallenge, Prisma } from '@prisma/client';
import { createHmac, randomBytes, randomInt, timingSafeEqual } from 'node:crypto';
import { PrismaService } from '../../../../database/prisma.service';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { AUTH_PORTAL_ROLES, AuthPortal } from '../../../../common/enums/auth-portal.enum';
import { UserRecord } from '../../../../common/interfaces/user-record.interface';
import { AuthRepository } from '../../domain/repositories/auth.repository';
import { PasswordHasher } from '../../domain/services/password-hasher';
import { GmailOtpMailer } from '../../infrastructure/services/gmail-otp-mailer';
import { CompleteFirstLoginDto, ConfirmPasswordResetDto } from '../dto/account-recovery.dto';

type Purpose = 'RESET_PASSWORD' | 'FIRST_LOGIN';
const TTL_MS = 10 * 60_000;
const RESEND_MS = 60_000;
const WINDOW_MS = 15 * 60_000;
const MAX_ATTEMPTS = 5;
const INVALID_OTP = 'Mã xác thực không hợp lệ, đã hết hạn hoặc đã được sử dụng.';

@Injectable()
export class AccountRecoveryService {
  private readonly logger = new Logger(AccountRecoveryService.name);
  constructor(
    private readonly prisma: PrismaService,
    private readonly users: AuthRepository,
    private readonly hasher: PasswordHasher,
    private readonly mailer: GmailOtpMailer,
    private readonly config: ConfigService,
  ) {}

  async requestPasswordReset(portal: AuthPortal, accountName: string) {
    this.mailer.assertConfigured();
    const normalized = accountName.trim().toLowerCase();
    const user = await this.users.findUserByAccountName(normalized);
    const eligible =
      user &&
      !user.deletedAt &&
      user.role === AUTH_PORTAL_ROLES[portal] &&
      [UserStatus.ACTIVE, UserStatus.PENDING].includes(user.status) &&
      user.email;
    // A dummy challenge makes the public response identical for unknown/disabled accounts.
    return this.issue(
      portal,
      'RESET_PASSWORD',
      normalized,
      eligible ? user : null,
      eligible ? user.email! : null,
    );
  }

  async requestFirstLoginOtp(userId: string, email: string) {
    const user = await this.requireStudentSetup(userId);
    this.mailer.assertConfigured();
    return this.issue(AuthPortal.STUDENT, 'FIRST_LOGIN', user.id, user, email.trim().toLowerCase());
  }

  async resetPassword(portal: AuthPortal, dto: ConfirmPasswordResetDto): Promise<void> {
    const challenge = await this.verify(dto.challengeId, dto.code, 'RESET_PASSWORD', portal);
    if (!challenge.userId) throw new BadRequestException(INVALID_OTP);
    const user = await this.users.findUserById(challenge.userId);
    this.assertChallengeUser(challenge, user);
    await this.assertNewPassword(user!, dto.newPassword);
    await this.consume(challenge, await this.hasher.hash(dto.newPassword), false);
  }

  async completeFirstLogin(userId: string, dto: CompleteFirstLoginDto): Promise<void> {
    const user = await this.requireStudentSetup(userId);
    const challenge = await this.verify(
      dto.challengeId,
      dto.code,
      'FIRST_LOGIN',
      AuthPortal.STUDENT,
    );
    if (challenge.userId !== user.id || challenge.email !== dto.email.trim().toLowerCase())
      throw new BadRequestException(INVALID_OTP);
    this.assertChallengeUser(challenge, user);
    await this.assertNewPassword(user, dto.newPassword);
    await this.consume(challenge, await this.hasher.hash(dto.newPassword), true);
  }

  private async requireStudentSetup(userId: string): Promise<UserRecord> {
    const user = await this.users.findUserById(userId);
    if (
      !user ||
      user.deletedAt ||
      user.role !== UserRole.STUDENT ||
      user.status !== UserStatus.ACTIVE ||
      user.mustChangePassword !== true
    ) {
      throw new ForbiddenException(
        'Tài khoản không cần thiết lập lần đầu hoặc không còn khả dụng.',
      );
    }
    return user;
  }

  private assertChallengeUser(challenge: AuthOtpChallenge, user: UserRecord | null): void {
    if (
      !user ||
      user.deletedAt ||
      ![UserStatus.ACTIVE, UserStatus.PENDING].includes(user.status) ||
      user.role !== AUTH_PORTAL_ROLES[challenge.portal as AuthPortal] ||
      user.passwordHash !== challenge.passwordHashSnapshot ||
      (challenge.purpose === 'RESET_PASSWORD' && user.email !== challenge.email)
    )
      throw new BadRequestException(INVALID_OTP);
  }

  private async assertNewPassword(user: UserRecord, password: string): Promise<void> {
    if (await this.hasher.verify(user.passwordHash, password))
      throw new BadRequestException('Mật khẩu mới phải khác mật khẩu hiện tại.');
  }

  private keyedHash(value: string): string {
    return createHmac(
      'sha256',
      this.config.get<string>('AUTH_OTP_SECRET') ||
        this.config.getOrThrow<string>('jwt.refreshSecret'),
    )
      .update('estude-otp-v1:' + value)
      .digest('hex');
  }

  private codeHash(id: string, nonce: string, code: string): string {
    return `${nonce}:${this.keyedHash(`${id}:${nonce}:${code}`)}`;
  }

  private async issue(
    portal: AuthPortal,
    purpose: Purpose,
    scope: string,
    user: UserRecord | null,
    email: string | null,
  ) {
    const id = this.keyedHash(`${portal}:${purpose}:${scope}`).slice(0, 24);
    const now = new Date();
    const code = randomInt(0, 1_000_000).toString().padStart(6, '0');
    const hash = this.codeHash(id, randomBytes(16).toString('hex'), code);
    await this.retryTransaction(async (tx) => {
      const previous = await tx.authOtpChallenge.findUnique({ where: { id } });
      const sameWindow = previous && now.getTime() - previous.windowStartedAt.getTime() < WINDOW_MS;
      if (
        previous &&
        (now.getTime() - previous.sentAt.getTime() < RESEND_MS ||
          (sameWindow && previous.sendCount >= 5))
      ) {
        // Identical cooldown behavior for real and dummy challenges avoids account enumeration.
        throw new HttpException(
          'Vui lòng chờ trước khi gửi lại mã xác thực.',
          HttpStatus.TOO_MANY_REQUESTS,
        );
      }
      const data = {
        userId: user?.id ?? null,
        portal,
        purpose,
        email,
        codeHash: hash,
        passwordHashSnapshot: user?.passwordHash ?? null,
        attempts: 0,
        sentAt: now,
        expiresAt: new Date(now.getTime() + TTL_MS),
        consumedAt: null,
        windowStartedAt: sameWindow ? previous.windowStartedAt : now,
        sendCount: sameWindow ? previous.sendCount + 1 : 1,
      };
      await tx.authOtpChallenge.upsert({ where: { id }, create: { id, ...data }, update: data });
    });
    if (email && purpose === 'RESET_PASSWORD') {
      // SMTP duration/failures must not reveal whether a public account exists.
      // Keep the same cooldown on failure; the student can request a fresh code.
      void this.mailer.send(email, code, purpose).catch(() => {
        this.logger.warn('Không thể gửi OTP khôi phục. Kiểm tra kết nối và cấu hình Gmail SMTP.');
      });
    } else if (email) {
      try {
        await this.mailer.send(email, code, purpose);
      } catch (error) {
        await this.prisma.authOtpChallenge.deleteMany({ where: { id, codeHash: hash } });
        throw error;
      }
    }
    return { challengeId: id, expiresIn: TTL_MS / 1000, retryAfter: RESEND_MS / 1000 };
  }

  private async verify(
    id: string,
    code: string,
    purpose: Purpose,
    portal: AuthPortal,
  ): Promise<AuthOtpChallenge> {
    const challenge = await this.prisma.authOtpChallenge.findUnique({ where: { id } });
    const now = new Date();
    if (
      !challenge ||
      challenge.purpose !== purpose ||
      challenge.portal !== String(portal) ||
      challenge.consumedAt ||
      challenge.expiresAt <= now
    )
      throw new BadRequestException(INVALID_OTP);
    // Atomic attempt reservation enforces the bound even across concurrent API instances.
    const reserved = await this.prisma.authOtpChallenge.updateMany({
      where: {
        id,
        codeHash: challenge.codeHash,
        consumedAt: null,
        expiresAt: { gt: now },
        attempts: { lt: MAX_ATTEMPTS },
      },
      data: { attempts: { increment: 1 } },
    });
    if (reserved.count !== 1) throw new BadRequestException(INVALID_OTP);
    const expected = Buffer.from(challenge.codeHash);
    const candidate = Buffer.from(this.codeHash(id, challenge.codeHash.split(':')[0], code));
    if (expected.length !== candidate.length || !timingSafeEqual(expected, candidate))
      throw new BadRequestException(INVALID_OTP);
    return challenge;
  }

  private async consume(
    challenge: AuthOtpChallenge,
    passwordHash: string,
    setup: boolean,
  ): Promise<void> {
    await this.retryTransaction(async (tx) => {
      const now = new Date();
      const user = await tx.user.findUnique({ where: { id: challenge.userId! } });
      this.assertChallengeUser(challenge, user as UserRecord | null);
      if (setup && user?.mustChangePassword !== true) throw new BadRequestException(INVALID_OTP);
      const consumed = await tx.authOtpChallenge.updateMany({
        where: {
          id: challenge.id,
          codeHash: challenge.codeHash,
          consumedAt: null,
          expiresAt: { gt: now },
        },
        data: { consumedAt: now },
      });
      if (consumed.count !== 1) throw new BadRequestException(INVALID_OTP);
      // Credential change, verified email and session revocation commit together with OTP consumption.
      const updated = await tx.user.updateMany({
        where: {
          id: user!.id,
          passwordHash: challenge.passwordHashSnapshot!,
          ...(setup ? { mustChangePassword: true } : { email: challenge.email }),
        },
        data: {
          passwordHash,
          emailVerifiedAt: now,
          ...(setup
            ? { email: challenge.email, mustChangePassword: false, firstLoginCompletedAt: now }
            : {}),
        },
      });
      if (updated.count !== 1) throw new BadRequestException(INVALID_OTP);
      await tx.refreshSession.updateMany({ where: { userId: user!.id }, data: { revokedAt: now } });
    });
  }

  private async retryTransaction(
    work: (tx: Prisma.TransactionClient) => Promise<void>,
  ): Promise<void> {
    for (let attempt = 0; ; attempt++) {
      try {
        await this.prisma.$transaction(work);
        return;
      } catch (error) {
        if (
          attempt < 2 &&
          error instanceof Prisma.PrismaClientKnownRequestError &&
          ['P2034', 'P2002'].includes(error.code)
        )
          continue;
        throw error;
      }
    }
  }

  @Interval(60 * 60_000)
  async cleanup(): Promise<void> {
    // No TTL-index rollout or production db-push is required to expire OTPs safely.
    await this.prisma.authOtpChallenge.deleteMany({
      where: { expiresAt: { lt: new Date(Date.now() - 24 * 60 * 60_000) } },
    });
  }
}

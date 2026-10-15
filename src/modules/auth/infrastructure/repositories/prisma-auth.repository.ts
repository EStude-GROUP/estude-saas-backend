import { Injectable } from '@nestjs/common';
import { Prisma, RefreshSession as PrismaRefreshSession, User as PrismaUser } from '@prisma/client';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { RefreshSessionRecord } from '../../../../common/interfaces/refresh-session-record.interface';
import { UserRecord } from '../../../../common/interfaces/user-record.interface';
import { normalizeSearchKeyword } from '../../../../common/utils/search-keyword.util';
import { PrismaService } from '../../../../database/prisma.service';
import {
  AuthRepository,
  CreateAuthUserInput,
  CreateSessionInput,
  RotateSessionInput,
  UpdateProfileInput,
} from '../../domain/repositories/auth.repository';

@Injectable()
export class PrismaAuthRepository extends AuthRepository {
  constructor(private readonly prisma: PrismaService) {
    super();
  }

  async findUserByAccountName(accountName: string): Promise<UserRecord | null> {
    const user = await this.prisma.user.findUnique({ where: { accountName } });
    return user ? this.mapUser(user) : null;
  }

  async findUserById(id: string): Promise<UserRecord | null> {
    const user = await this.prisma.user.findUnique({ where: { id } });
    return user ? this.mapUser(user) : null;
  }

  async createUser(input: CreateAuthUserInput): Promise<UserRecord> {
    const user = await this.prisma.user.create({
      data: {
        ...input,
        keyword: normalizeSearchKeyword(input.fullName, input.accountName),
        role: input.role,
        status: input.status,
        mustChangePassword: input.role === UserRole.STUDENT,
        avatarUrl: null,
        lastLoginAt: null,
        deletedAt: null,
      },
    });
    return this.mapUser(user);
  }

  async updateProfile(userId: string, input: UpdateProfileInput): Promise<UserRecord> {
    const user = await this.prisma.user.update({
      where: { id: userId },
      data: input,
    });
    return this.mapUser(user);
  }

  async createLoginSession(
    session: CreateSessionInput,
    lastLoginAt: Date,
    activatePendingUser: boolean,
  ): Promise<UserRecord> {
    return this.prisma.$transaction(async (transaction) => {
      // Persist the legacy first-login flag before lastLoginAt is written, including concurrent logins.
      await transaction.user.updateMany({
        where: {
          id: session.userId,
          role: UserRole.STUDENT,
          AND: [
            { OR: [{ mustChangePassword: null }, { mustChangePassword: { isSet: false } }] },
            { OR: [{ lastLoginAt: null }, { lastLoginAt: { isSet: false } }] },
          ],
        },
        data: { mustChangePassword: true },
      });
      const user = await transaction.user.update({
        where: { id: session.userId },
        data: {
          lastLoginAt,
          ...(activatePendingUser ? { status: UserStatus.ACTIVE } : {}),
        },
      });
      await transaction.refreshSession.create({
        data: { ...session, revokedAt: null },
      });
      return this.mapUser(user);
    });
  }

  async findSessionById(id: string): Promise<RefreshSessionRecord | null> {
    const session = await this.prisma.refreshSession.findUnique({ where: { id } });
    return session ? this.mapSession(session) : null;
  }

  async findActiveSessionsByUserId(userId: string, now: Date): Promise<RefreshSessionRecord[]> {
    const sessions = await this.prisma.refreshSession.findMany({
      where: {
        userId,
        expiresAt: { gt: now },
        ...this.notRevokedFilter(),
      },
      orderBy: { createdAt: 'desc' },
    });
    return sessions.map((session) => this.mapSession(session));
  }

  rotateRefreshSession(input: RotateSessionInput): Promise<boolean> {
    return this.prisma.$transaction(async (transaction) => {
      const result = await transaction.refreshSession.updateMany({
        where: {
          id: input.oldSessionId,
          userId: input.userId,
          refreshTokenHash: input.oldRefreshTokenHash,
          expiresAt: { gt: input.now },
          ...this.notRevokedFilter(),
        },
        data: { revokedAt: input.now },
      });
      if (result.count !== 1) {
        return false;
      }
      await transaction.refreshSession.create({
        data: { ...input.newSession, revokedAt: null },
      });
      return true;
    });
  }

  async revokeSession(sessionId: string, revokedAt: Date): Promise<void> {
    await this.prisma.refreshSession.updateMany({
      where: { id: sessionId, ...this.notRevokedFilter() },
      data: { revokedAt },
    });
  }

  async revokeUserSession(userId: string, sessionId: string, revokedAt: Date): Promise<boolean> {
    const result = await this.prisma.refreshSession.updateMany({
      where: { id: sessionId, userId, ...this.notRevokedFilter() },
      data: { revokedAt },
    });
    return result.count === 1;
  }

  async revokeAllSessions(userId: string, revokedAt: Date): Promise<void> {
    await this.prisma.refreshSession.updateMany({
      where: { userId, ...this.notRevokedFilter() },
      data: { revokedAt },
    });
  }

  async deleteExpiredSessions(now: Date): Promise<number> {
    const result = await this.prisma.refreshSession.deleteMany({
      where: { expiresAt: { lte: now } },
    });
    return result.count;
  }

  async updatePasswordAndRevokeSessions(
    userId: string,
    passwordHash: string,
    revokedAt: Date,
  ): Promise<void> {
    await this.prisma.$transaction([
      this.prisma.user.update({ where: { id: userId }, data: { passwordHash } }),
      this.prisma.refreshSession.updateMany({
        where: { userId, ...this.notRevokedFilter() },
        data: { revokedAt },
      }),
    ]);
  }

  private mapUser(user: PrismaUser): UserRecord {
    return {
      ...user,
      role: user.role as UserRole,
      status: user.status as UserStatus,
    };
  }

  private mapSession(session: PrismaRefreshSession): RefreshSessionRecord {
    return session;
  }

  private notRevokedFilter(): Prisma.RefreshSessionWhereInput {
    return {
      OR: [{ revokedAt: null }, { revokedAt: { isSet: false } }],
    };
  }
}

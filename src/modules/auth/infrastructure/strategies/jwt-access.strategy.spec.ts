import { UnauthorizedException } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { RefreshSessionRecord } from '../../../../common/interfaces/refresh-session-record.interface';
import { UserRecord } from '../../../../common/interfaces/user-record.interface';
import { AuthRepository } from '../../domain/repositories/auth.repository';
import { AccessTokenPayload } from '../../domain/services/token.service';
import { JwtAccessStrategy } from './jwt-access.strategy';

describe('JwtAccessStrategy', () => {
  const now = new Date();
  const user: UserRecord = {
    id: '507f1f77bcf86cd799439011',
    fullName: 'Test Student',
    accountName: 'student',
    passwordHash: 'hash',
    role: UserRole.STUDENT,
    status: UserStatus.ACTIVE,
    avatarUrl: null,
    lastLoginAt: now,
    createdAt: now,
    updatedAt: now,
    deletedAt: null,
  };
  const activeSession: RefreshSessionRecord = {
    id: '507f191e810c19729de860ea',
    userId: user.id,
    refreshTokenHash: 'hash',
    userAgent: null,
    ipAddress: null,
    expiresAt: new Date(Date.now() + 60_000),
    revokedAt: null,
    createdAt: now,
    updatedAt: now,
  };
  const payload: AccessTokenPayload = {
    sub: user.id,
    sessionId: activeSession.id,
    accountName: user.accountName,
    role: user.role,
    tokenType: 'access',
  };

  function createStrategy(session: RefreshSessionRecord | null): JwtAccessStrategy {
    const repository = {
      findUserById: jest.fn().mockResolvedValue(user),
      findSessionById: jest.fn().mockResolvedValue(session),
    } as unknown as AuthRepository;
    const config = new ConfigService({
      jwt: {
        accessSecret: 'a'.repeat(32),
        algorithm: 'HS256',
        issuer: 'estude-api',
        audience: 'estude-web',
      },
    });
    return new JwtAccessStrategy(config, repository);
  }

  it('accepts an access token linked to an active session', async () => {
    await expect(createStrategy(activeSession).validate(payload)).resolves.toMatchObject({
      id: user.id,
      sessionId: activeSession.id,
      role: UserRole.STUDENT,
    });
  });

  it('rejects the access token immediately after its session is revoked', async () => {
    const revokedSession = { ...activeSession, revokedAt: new Date() };
    await expect(createStrategy(revokedSession).validate(payload)).rejects.toBeInstanceOf(
      UnauthorizedException,
    );
  });
});

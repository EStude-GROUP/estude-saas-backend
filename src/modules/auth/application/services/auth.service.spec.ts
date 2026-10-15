import { ForbiddenException } from '@nestjs/common';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import type { UserRecord } from '../../../../common/interfaces/user-record.interface';
import type { RefreshSessionRecord } from '../../../../common/interfaces/refresh-session-record.interface';
import { AuthRepository } from '../../domain/repositories/auth.repository';
import { PasswordHasher } from '../../domain/services/password-hasher';
import { TokenService } from '../../domain/services/token.service';
import { AuthService } from './auth.service';

describe('AuthService', () => {
  it('rejects student self-registration without creating a user or session', () => {
    const findUserByAccountName = jest.fn();
    const createUser = jest.fn();
    const createLoginSession = jest.fn();
    const hash = jest.fn();
    const signAccessToken = jest.fn();
    const signRefreshToken = jest.fn();
    const authRepository = {
      findUserByAccountName,
      createUser,
      createLoginSession,
    } as unknown as jest.Mocked<AuthRepository>;
    const passwordHasher = { hash } as unknown as jest.Mocked<PasswordHasher>;
    const tokenService = {
      signAccessToken,
      signRefreshToken,
    } as unknown as jest.Mocked<TokenService>;
    const service = new AuthService(authRepository, passwordHasher, tokenService);
    expect(() => service.register()).toThrow(ForbiddenException);
    expect(findUserByAccountName).not.toHaveBeenCalled();
    expect(createUser).not.toHaveBeenCalled();
    expect(createLoginSession).not.toHaveBeenCalled();
    expect(hash).not.toHaveBeenCalled();
    expect(signAccessToken).not.toHaveBeenCalled();
    expect(signRefreshToken).not.toHaveBeenCalled();
  });

  it('activates a pending imported account on its first valid login', async () => {
    const now = new Date('2026-08-16T10:00:00.000Z');
    const pendingUser: UserRecord = {
      id: '507f1f77bcf86cd799439011',
      fullName: 'Nguyễn Văn Giảng',
      accountName: 'gv001',
      passwordHash: 'password-hash',
      role: UserRole.TEACHER,
      status: UserStatus.PENDING,
      avatarUrl: null,
      lastLoginAt: null,
      createdAt: now,
      updatedAt: now,
      deletedAt: null,
    };
    const activeUser = {
      ...pendingUser,
      status: UserStatus.ACTIVE,
      lastLoginAt: now,
    };
    const findUserByAccountName = jest.fn().mockResolvedValue(pendingUser);
    const createLoginSession = jest.fn().mockResolvedValue(activeUser);
    const authRepository = {
      findUserByAccountName,
      findUserById: jest.fn(),
      createUser: jest.fn(),
      updateProfile: jest.fn(),
      createLoginSession,
      findSessionById: jest.fn(),
      findActiveSessionsByUserId: jest.fn(),
      rotateRefreshSession: jest.fn(),
      revokeSession: jest.fn(),
      revokeUserSession: jest.fn(),
      revokeAllSessions: jest.fn(),
      deleteExpiredSessions: jest.fn(),
      updatePasswordAndRevokeSessions: jest.fn(),
    } as jest.Mocked<AuthRepository>;
    const passwordHasher = {
      verify: jest.fn().mockResolvedValue(true),
      hash: jest.fn().mockResolvedValue('refresh-token-hash'),
    } as jest.Mocked<PasswordHasher>;
    const tokenService = {
      signAccessToken: jest.fn().mockResolvedValue('access-token'),
      signRefreshToken: jest.fn().mockResolvedValue({
        token: 'refresh-token',
        expiresAt: new Date('2026-09-15T10:00:00.000Z'),
      }),
      verifyRefreshToken: jest.fn(),
      verifyRefreshTokenIgnoringExpiration: jest.fn(),
    } as jest.Mocked<TokenService>;
    const service = new AuthService(authRepository, passwordHasher, tokenService);

    const result = await service.login(
      { accountName: ' GV001 ', password: 'EStude@123' },
      UserRole.TEACHER,
      { userAgent: 'jest', ipAddress: '127.0.0.1' },
    );

    expect(findUserByAccountName).toHaveBeenCalledWith('gv001');
    expect(createLoginSession).toHaveBeenCalledWith(
      expect.objectContaining({ userId: pendingUser.id }),
      expect.any(Date),
      true,
    );
    expect(result.user.status).toBe(UserStatus.ACTIVE);
  });

  it('rejects valid credentials on a portal for a different role before creating a session', async () => {
    const now = new Date('2026-08-16T10:00:00.000Z');
    const teacher: UserRecord = {
      id: '507f1f77bcf86cd799439011',
      fullName: 'Nguyễn Văn Giảng',
      accountName: 'gv001',
      passwordHash: 'password-hash',
      role: UserRole.TEACHER,
      status: UserStatus.ACTIVE,
      avatarUrl: null,
      lastLoginAt: null,
      createdAt: now,
      updatedAt: now,
      deletedAt: null,
    };
    const createLoginSession = jest.fn();
    const signRefreshToken = jest.fn();
    const authRepository = {
      findUserByAccountName: jest.fn().mockResolvedValue(teacher),
      createLoginSession,
    } as unknown as jest.Mocked<AuthRepository>;
    const passwordHasher = {
      verify: jest.fn().mockResolvedValue(true),
      hash: jest.fn(),
    } as unknown as jest.Mocked<PasswordHasher>;
    const tokenService = {
      signAccessToken: jest.fn(),
      signRefreshToken,
    } as unknown as jest.Mocked<TokenService>;
    const service = new AuthService(authRepository, passwordHasher, tokenService);

    await expect(
      service.login({ accountName: 'gv001', password: 'EStude@123' }, UserRole.ADMIN, {
        userAgent: 'jest',
        ipAddress: '127.0.0.1',
      }),
    ).rejects.toMatchObject({ status: 403 });
    expect(createLoginSession).not.toHaveBeenCalled();
    expect(signRefreshToken).not.toHaveBeenCalled();
  });

  it('rejects a valid refresh session when it is used through a different portal', async () => {
    const now = new Date();
    const teacher: UserRecord = {
      id: '507f1f77bcf86cd799439011',
      fullName: 'Nguyễn Văn Giảng',
      accountName: 'gv001',
      passwordHash: 'password-hash',
      role: UserRole.TEACHER,
      status: UserStatus.ACTIVE,
      avatarUrl: null,
      lastLoginAt: now,
      createdAt: now,
      updatedAt: now,
      deletedAt: null,
    };
    const session: RefreshSessionRecord = {
      id: 'session-id',
      userId: teacher.id,
      refreshTokenHash: 'refresh-token-hash',
      userAgent: 'jest',
      ipAddress: '127.0.0.1',
      expiresAt: new Date(now.getTime() + 60_000),
      revokedAt: null,
      createdAt: now,
      updatedAt: now,
    };
    const rotateRefreshSession = jest.fn();
    const signRefreshToken = jest.fn();
    const authRepository = {
      findSessionById: jest.fn().mockResolvedValue(session),
      findUserById: jest.fn().mockResolvedValue(teacher),
      rotateRefreshSession,
      revokeSession: jest.fn(),
    } as unknown as jest.Mocked<AuthRepository>;
    const passwordHasher = {
      verify: jest.fn().mockResolvedValue(true),
    } as unknown as jest.Mocked<PasswordHasher>;
    const tokenService = {
      verifyRefreshToken: jest.fn().mockResolvedValue({
        sub: teacher.id,
        sessionId: session.id,
        tokenType: 'refresh',
      }),
      signRefreshToken,
    } as unknown as jest.Mocked<TokenService>;
    const service = new AuthService(authRepository, passwordHasher, tokenService);

    await expect(
      service.refresh('refresh-token', UserRole.ADMIN, {
        userAgent: 'jest',
        ipAddress: '127.0.0.1',
      }),
    ).rejects.toMatchObject({ status: 403 });
    expect(rotateRefreshSession).not.toHaveBeenCalled();
    expect(signRefreshToken).not.toHaveBeenCalled();
  });
});

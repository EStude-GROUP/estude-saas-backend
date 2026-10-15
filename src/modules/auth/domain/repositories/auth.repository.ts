import { RefreshSessionRecord } from '../../../../common/interfaces/refresh-session-record.interface';
import { UserRecord } from '../../../../common/interfaces/user-record.interface';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';

export interface CreateAuthUserInput {
  fullName: string;
  accountName: string;
  passwordHash: string;
  role: UserRole;
  status: UserStatus;
}

export interface CreateSessionInput {
  id: string;
  userId: string;
  refreshTokenHash: string;
  userAgent: string | null;
  ipAddress: string | null;
  expiresAt: Date;
}

export interface RotateSessionInput {
  oldSessionId: string;
  oldRefreshTokenHash: string;
  userId: string;
  now: Date;
  newSession: CreateSessionInput;
}

export interface UpdateProfileInput {
  email?: string | null;
  emailVerifiedAt?: Date | null;
  phoneNumber?: string | null;
  avatarUrl?: string | null;
  avatarKey?: string | null;
}

export abstract class AuthRepository {
  abstract findUserByAccountName(accountName: string): Promise<UserRecord | null>;
  abstract findUserById(id: string): Promise<UserRecord | null>;
  abstract createUser(input: CreateAuthUserInput): Promise<UserRecord>;
  abstract updateProfile(userId: string, input: UpdateProfileInput): Promise<UserRecord>;
  abstract createLoginSession(
    session: CreateSessionInput,
    lastLoginAt: Date,
    activatePendingUser: boolean,
  ): Promise<UserRecord>;
  abstract findSessionById(id: string): Promise<RefreshSessionRecord | null>;
  abstract findActiveSessionsByUserId(userId: string, now: Date): Promise<RefreshSessionRecord[]>;
  abstract rotateRefreshSession(input: RotateSessionInput): Promise<boolean>;
  abstract revokeSession(sessionId: string, revokedAt: Date): Promise<void>;
  abstract revokeUserSession(userId: string, sessionId: string, revokedAt: Date): Promise<boolean>;
  abstract revokeAllSessions(userId: string, revokedAt: Date): Promise<void>;
  abstract deleteExpiredSessions(now: Date): Promise<number>;
  abstract updatePasswordAndRevokeSessions(
    userId: string,
    passwordHash: string,
    revokedAt: Date,
  ): Promise<void>;
}

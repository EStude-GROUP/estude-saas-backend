import { UserRole } from '../../../../common/enums/user-role.enum';

export interface AccessTokenPayload {
  sub: string;
  sessionId: string;
  accountName: string;
  role: UserRole;
  tokenType: 'access';
}

export interface RefreshTokenPayload {
  sub: string;
  sessionId: string;
  tokenType: 'refresh';
  iat?: number;
  exp?: number;
}

export interface SignedRefreshToken {
  token: string;
  expiresAt: Date;
}

export abstract class TokenService {
  abstract signAccessToken(user: {
    id: string;
    accountName: string;
    role: UserRole;
  }, sessionId: string): Promise<string>;
  abstract signRefreshToken(userId: string, sessionId: string): Promise<SignedRefreshToken>;
  abstract verifyRefreshToken(token: string): Promise<RefreshTokenPayload>;
  abstract verifyRefreshTokenIgnoringExpiration(token: string): Promise<RefreshTokenPayload>;
}

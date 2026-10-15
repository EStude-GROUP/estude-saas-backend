import { Injectable, UnauthorizedException } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { JwtService, JwtSignOptions } from '@nestjs/jwt';
import {
  AccessTokenPayload,
  RefreshTokenPayload,
  SignedRefreshToken,
  TokenService,
} from '../../domain/services/token.service';

@Injectable()
export class JwtTokenService extends TokenService {
  constructor(
    private readonly jwtService: JwtService,
    private readonly configService: ConfigService,
  ) {
    super();
  }

  signAccessToken(
    user: {
      id: string;
      accountName: string;
      role: AccessTokenPayload['role'];
    },
    sessionId: string,
  ): Promise<string> {
    const payload: AccessTokenPayload = {
      sub: user.id,
      sessionId,
      accountName: user.accountName,
      role: user.role,
      tokenType: 'access',
    };
    return this.jwtService.signAsync(payload, {
      secret: this.configService.getOrThrow<string>('jwt.accessSecret'),
      algorithm: this.configService.getOrThrow<'HS256'>('jwt.algorithm'),
      issuer: this.configService.getOrThrow<string>('jwt.issuer'),
      audience: this.configService.getOrThrow<string>('jwt.audience'),
      expiresIn: this.configService.getOrThrow<string>(
        'jwt.accessExpiresIn',
      ) as JwtSignOptions['expiresIn'],
    });
  }

  async signRefreshToken(userId: string, sessionId: string): Promise<SignedRefreshToken> {
    const payload: RefreshTokenPayload = { sub: userId, sessionId, tokenType: 'refresh' };
    const token = await this.jwtService.signAsync(payload, {
      secret: this.configService.getOrThrow<string>('jwt.refreshSecret'),
      algorithm: this.configService.getOrThrow<'HS256'>('jwt.algorithm'),
      issuer: this.configService.getOrThrow<string>('jwt.issuer'),
      audience: this.configService.getOrThrow<string>('jwt.audience'),
      expiresIn: this.configService.getOrThrow<string>(
        'jwt.refreshExpiresIn',
      ) as JwtSignOptions['expiresIn'],
    });
    const decoded = this.jwtService.decode<{ exp?: number }>(token);
    if (!decoded?.exp) {
      throw new Error('Refresh token không có thời hạn');
    }
    return { token, expiresAt: new Date(decoded.exp * 1000) };
  }

  async verifyRefreshToken(token: string): Promise<RefreshTokenPayload> {
    const payload = await this.jwtService.verifyAsync<RefreshTokenPayload>(token, {
      secret: this.configService.getOrThrow<string>('jwt.refreshSecret'),
      algorithms: [this.configService.getOrThrow<'HS256'>('jwt.algorithm')],
      issuer: this.configService.getOrThrow<string>('jwt.issuer'),
      audience: this.configService.getOrThrow<string>('jwt.audience'),
    });
    return this.assertRefreshPayload(payload);
  }

  async verifyRefreshTokenIgnoringExpiration(token: string): Promise<RefreshTokenPayload> {
    const payload = await this.jwtService.verifyAsync<RefreshTokenPayload>(token, {
      secret: this.configService.getOrThrow<string>('jwt.refreshSecret'),
      algorithms: [this.configService.getOrThrow<'HS256'>('jwt.algorithm')],
      issuer: this.configService.getOrThrow<string>('jwt.issuer'),
      audience: this.configService.getOrThrow<string>('jwt.audience'),
      ignoreExpiration: true,
    });
    return this.assertRefreshPayload(payload);
  }

  private assertRefreshPayload(payload: RefreshTokenPayload): RefreshTokenPayload {
    if (
      payload.tokenType !== 'refresh' ||
      typeof payload.sub !== 'string' ||
      typeof payload.sessionId !== 'string'
    ) {
      throw new UnauthorizedException('Refresh token không hợp lệ');
    }
    return payload;
  }
}

import { Injectable, UnauthorizedException } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { PassportStrategy } from '@nestjs/passport';
import { ExtractJwt, Strategy } from 'passport-jwt';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { AuthRepository } from '../../domain/repositories/auth.repository';
import { AccessTokenPayload } from '../../domain/services/token.service';

@Injectable()
export class JwtAccessStrategy extends PassportStrategy(Strategy, 'jwt-access') {
  constructor(
    configService: ConfigService,
    private readonly authRepository: AuthRepository,
  ) {
    super({
      jwtFromRequest: ExtractJwt.fromAuthHeaderAsBearerToken(),
      ignoreExpiration: false,
      secretOrKey: configService.getOrThrow<string>('jwt.accessSecret'),
      algorithms: [configService.getOrThrow<'HS256'>('jwt.algorithm')],
      issuer: configService.getOrThrow<string>('jwt.issuer'),
      audience: configService.getOrThrow<string>('jwt.audience'),
    });
  }

  async validate(payload: AccessTokenPayload): Promise<AuthenticatedUser> {
    if (
      payload.tokenType !== 'access' ||
      typeof payload.sub !== 'string' ||
      typeof payload.sessionId !== 'string'
    ) {
      throw new UnauthorizedException('Access token không hợp lệ');
    }
    const [user, session] = await Promise.all([
      this.authRepository.findUserById(payload.sub),
      this.authRepository.findSessionById(payload.sessionId),
    ]);
    if (!user || user.deletedAt || user.status !== UserStatus.ACTIVE) {
      throw new UnauthorizedException('Tài khoản không còn khả dụng');
    }
    if (
      !session ||
      session.userId !== user.id ||
      session.revokedAt ||
      session.expiresAt.getTime() <= Date.now()
    ) {
      throw new UnauthorizedException('Phiên đăng nhập đã hết hạn hoặc bị thu hồi');
    }
    return {
      requiresFirstLoginSetup:
        user.role === UserRole.STUDENT &&
        (user.mustChangePassword === true ||
          (user.mustChangePassword == null && !user.lastLoginAt)),
      id: user.id,
      sessionId: session.id,
      accountName: user.accountName,
      role: user.role,
      status: user.status,
    };
  }
}

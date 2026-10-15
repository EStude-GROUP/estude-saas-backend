import { ConfigService } from '@nestjs/config';
import { JwtService } from '@nestjs/jwt';
import { JwtTokenService } from './jwt-token.service';

describe('JwtTokenService', () => {
  const refreshSecret = 'r'.repeat(32);
  const jwtService = new JwtService();
  const service = new JwtTokenService(
    jwtService,
    new ConfigService({
      jwt: {
        accessSecret: 'a'.repeat(32),
        accessExpiresIn: '15m',
        refreshSecret,
        refreshExpiresIn: '7d',
        algorithm: 'HS256',
        issuer: 'estude-api',
        audience: 'estude-web',
      },
    }),
  );

  it('signs and verifies refresh JWT with the configured issuer and audience', async () => {
    const signed = await service.signRefreshToken('user-id', 'session-id');
    await expect(service.verifyRefreshToken(signed.token)).resolves.toMatchObject({
      sub: 'user-id',
      sessionId: 'session-id',
      tokenType: 'refresh',
    });
  });

  it('rejects a refresh JWT with a different issuer', async () => {
    const token = await jwtService.signAsync(
      { sub: 'user-id', sessionId: 'session-id', tokenType: 'refresh' },
      {
        secret: refreshSecret,
        algorithm: 'HS256',
        issuer: 'another-api',
        audience: 'estude-web',
        expiresIn: '7d',
      },
    );
    await expect(service.verifyRefreshToken(token)).rejects.toBeDefined();
  });
});

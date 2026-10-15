import { registerAs } from '@nestjs/config';

export default registerAs('jwt', () => ({
  algorithm: 'HS256' as const,
  issuer: process.env.JWT_ISSUER ?? 'estude-api',
  audience: process.env.JWT_AUDIENCE ?? 'estude-web',
  accessSecret: process.env.JWT_ACCESS_SECRET,
  accessExpiresIn: process.env.JWT_ACCESS_EXPIRES_IN ?? '15m',
  refreshSecret: process.env.JWT_REFRESH_SECRET,
  refreshExpiresIn: process.env.JWT_REFRESH_EXPIRES_IN ?? '7d',
}));

import { registerAs } from '@nestjs/config';

export default registerAs('app', () => ({
  nodeEnv: process.env.NODE_ENV ?? 'development',
  port: Number.parseInt(process.env.PORT ?? '5000', 10),
  corsOrigins: (
    process.env.CORS_ORIGINS ?? 'http://localhost:3000,http://localhost:3001,http://localhost:3002,http://localhost:3003'
  )
    .split(',')
    .map((origin) => origin.trim())
    .filter(Boolean),
  refreshCookieSecure: process.env.REFRESH_COOKIE_SECURE === 'true',
  authThrottleLimit: Number.parseInt(process.env.AUTH_THROTTLE_LIMIT ?? '5', 10),
  sessionCleanupIntervalMs: Number.parseInt(
    process.env.SESSION_CLEANUP_INTERVAL_MS ?? '3600000',
    10,
  ),
}));

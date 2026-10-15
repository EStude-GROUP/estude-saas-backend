import { Injectable, Logger, OnModuleDestroy, OnModuleInit } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { AuthRepository } from '../../domain/repositories/auth.repository';

@Injectable()
export class SessionCleanupService implements OnModuleInit, OnModuleDestroy {
  private readonly logger = new Logger(SessionCleanupService.name);
  private cleanupTimer?: NodeJS.Timeout;

  constructor(
    private readonly authRepository: AuthRepository,
    private readonly configService: ConfigService,
  ) {}

  async onModuleInit(): Promise<void> {
    await this.cleanup();
    const intervalMs = this.configService.getOrThrow<number>('app.sessionCleanupIntervalMs');
    this.cleanupTimer = setInterval(() => {
      void this.cleanup().catch((error: unknown) => {
        this.logger.error('Không thể dọn các phiên đăng nhập hết hạn', error);
      });
    }, intervalMs);
    this.cleanupTimer.unref();
  }

  onModuleDestroy(): void {
    if (this.cleanupTimer) {
      clearInterval(this.cleanupTimer);
    }
  }

  private async cleanup(): Promise<void> {
    const deletedCount = await this.authRepository.deleteExpiredSessions(new Date());
    if (deletedCount > 0) {
      this.logger.log(`Đã dọn ${deletedCount} phiên đăng nhập hết hạn`);
    }
  }
}

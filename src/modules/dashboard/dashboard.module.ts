import { Module } from '@nestjs/common';
import { PrismaModule } from '../../database/prisma.module';
import { DashboardService } from './application/services/dashboard.service';
import { DashboardController } from './presentation/dashboard.controller';

@Module({
  imports: [PrismaModule],
  controllers: [DashboardController],
  providers: [DashboardService],
})
export class DashboardModule {}

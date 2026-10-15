import { Module } from '@nestjs/common';
import { EngagementService } from './application/services/engagement.service';
import { EngagementController } from './presentation/engagement.controller';
import { AttendanceController } from './presentation/attendance.controller';
import { AttendanceService } from './application/services/attendance.service';

@Module({
  controllers: [EngagementController, AttendanceController],
  providers: [EngagementService, AttendanceService],
  exports: [EngagementService],
})
export class EngagementModule {}

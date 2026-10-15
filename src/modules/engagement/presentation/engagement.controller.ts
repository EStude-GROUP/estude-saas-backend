import { Body, Controller, Get, Param, Patch, Post, Query } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { ParseObjectIdPipe } from '../../../common/pipes/parse-object-id.pipe';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { AttendanceHistoryQueryDto, SendClassNotificationDto, SendSystemNotificationDto } from '../application/dto/engagement.dto';
import { EngagementService } from '../application/services/engagement.service';

@ApiTags('Attendance and notifications')
@ApiBearerAuth('access-token')
@Controller()
export class EngagementController {
  constructor(private readonly engagementService: EngagementService) {}

  @Post('notifications/class')
  async sendClassNotification(
    @Body() dto: SendClassNotificationDto,
    @CurrentUser() sender: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã gửi thông báo',
      data: await this.engagementService.sendClassNotification(dto, sender),
    };
  }

  @Post('notifications/system')
  async sendSystemNotification(
    @Body() dto: SendSystemNotificationDto,
    @CurrentUser() sender: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã gửi thông báo hệ thống',
      data: await this.engagementService.sendSystemNotification(dto, sender),
    };
  }

  @Get('notifications/me')
  async myNotifications(
    @Query() query: AttendanceHistoryQueryDto,
    @CurrentUser('id') userId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy thông báo thành công',
      data: await this.engagementService.listMine(userId, query.limit),
    };
  }

  @Patch('notifications/:id/read')
  async markNotificationRead(
    @Param('id', ParseObjectIdPipe) id: string,
    @CurrentUser('id') userId: string,
  ): Promise<ApplicationResponse<Record<string, never>>> {
    return {
      message: 'Đã đánh dấu đã đọc',
      data: await this.engagementService.markRead(id, userId),
    };
  }

  @Get('parent/overview')
  async parentOverview(@CurrentUser('id') parentId: string): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy tổng quan phụ huynh thành công',
      data: await this.engagementService.getParentOverview(parentId),
    };
  }

  @Get('parent/children/:studentId/overview')
  async parentChildOverview(
    @CurrentUser('id') parentId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy thông tin học sinh thành công',
      data: await this.engagementService.getParentOverview(parentId, studentId),
    };
  }
}

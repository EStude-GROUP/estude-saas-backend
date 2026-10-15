import { Controller, Get } from '@nestjs/common';
import { ApiBearerAuth, ApiOperation, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { DashboardOverview, DashboardService } from '../application/services/dashboard.service';

@ApiTags('Dashboard')
@ApiBearerAuth('access-token')
@Controller('dashboard')
export class DashboardController {
  constructor(private readonly dashboardService: DashboardService) {}

  @Get('overview')

  @ApiOperation({ summary: 'Lấy dữ liệu tổng quan theo phạm vi của người đang đăng nhập' })
  async overview(
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<DashboardOverview>> {
    return {
      message: 'Lấy dữ liệu tổng quan thành công',
      data: await this.dashboardService.getOverview(user),
    };
  }
}

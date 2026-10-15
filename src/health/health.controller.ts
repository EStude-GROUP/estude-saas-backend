import { Controller, Get, ServiceUnavailableException } from '@nestjs/common';
import { ApiOkResponse, ApiOperation, ApiTags } from '@nestjs/swagger';
import { Public } from '../common/decorators/public.decorator';
import { ApplicationResponse } from '../common/interfaces/api-response.interface';
import { PrismaService } from '../database/prisma.service';

@ApiTags('Health')
@Controller('health')
export class HealthController {
  constructor(private readonly prisma: PrismaService) {}

  @Public()
  @Get()
  @ApiOperation({ summary: 'Kiểm tra trạng thái API và MongoDB Atlas' })
  @ApiOkResponse({ description: 'API và cơ sở dữ liệu đang hoạt động' })
  async check(): Promise<ApplicationResponse<{ status: string; database: string }>> {
    try {
      await this.prisma.$runCommandRaw({ ping: 1 });
      return {
        message: 'Hệ thống đang hoạt động',
        data: { status: 'ok', database: 'up' },
      };
    } catch {
      throw new ServiceUnavailableException('Cơ sở dữ liệu không sẵn sàng');
    }
  }
}

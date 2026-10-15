import { Body, Controller, Get, Put } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import { UpdateTeacherExamDefaultsDto } from '../application/dto/teacher-settings.dto';
import { TeacherSettingsService } from '../application/services/teacher-settings.service';

@ApiTags('Teacher settings')
@ApiBearerAuth('access-token')
@Controller('teacher-settings')

export class TeacherSettingsController {
  constructor(private readonly service: TeacherSettingsService) {}

  @Get('exam-defaults')
  async getExamDefaults(
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy cấu hình bài kiểm tra mặc định thành công',
      data: await this.service.getExamDefaults(teacherId),
    };
  }

  @Put('exam-defaults')
  async updateExamDefaults(
    @CurrentUser('id') teacherId: string,
    @Body() dto: UpdateTeacherExamDefaultsDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã lưu cấu hình bài kiểm tra mặc định',
      data: await this.service.updateExamDefaults(teacherId, dto),
    };
  }
}

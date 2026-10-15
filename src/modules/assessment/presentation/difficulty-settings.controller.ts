import { Body, Controller, Get, Put } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import {
  UpdateSystemAiQuestionSettingsDto,
  UpdateTeacherAiQuestionSettingsDto,
} from '../application/dto/difficulty-settings.dto';
import { DifficultySettingsService } from '../application/services/difficulty-settings.service';

@ApiTags('AI question difficulty settings')
@ApiBearerAuth('access-token')
@Controller('ai-question-settings')
export class DifficultySettingsController {
  constructor(private readonly service: DifficultySettingsService) {}

  @Get('system')

  async getSystem(): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy cấu hình độ khó mặc định thành công',
      data: await this.service.getSystemSettings(),
    };
  }

  @Put('system')

  async updateSystem(
    @Body() dto: UpdateSystemAiQuestionSettingsDto,
    @CurrentUser('id') adminId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã lưu cấu hình độ khó mặc định',
      data: await this.service.updateSystemSettings(
        dto.levels,
        adminId,
        dto.maxQuestionsPerGeneration,
      ),
    };
  }

  @Get('me')

  async getMine(@CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy cấu hình độ khó của giáo viên thành công',
      data: await this.service.getTeacherSettings(teacherId),
    };
  }

  @Put('me')

  async updateMine(
    @Body() dto: UpdateTeacherAiQuestionSettingsDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã lưu cấu hình độ khó của giáo viên',
      data: await this.service.updateTeacherSettings(
        dto.levels,
        teacherId,
        dto.defaultQuantity,
      ),
    };
  }
}

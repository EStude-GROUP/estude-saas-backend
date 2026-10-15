import { Body, Controller, Get, Param, Patch, Post } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import {
  ApproveAiQuestionDto,
  ApproveAiQuestionsDto,
  GenerateAiQuestionsDto,
  SaveAiQuestionDraftDto,
  UpdateGeneratedQuestionDto,
} from '../application/dto/ai-question.dto';
import { AiQuestionGenerationService } from '../application/services/ai-question-generation.service';

@ApiTags('AI question generation')
@ApiBearerAuth('access-token')
@Controller('ai-questions')
export class AiQuestionsController {
  constructor(private readonly service: AiQuestionGenerationService) {}

  @Get('draft')
  async getDraft(@CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Lấy bản nháp thành công', data: await this.service.getDraft(teacherId) };
  }

  @Post('draft')
  async saveDraft(
    @CurrentUser('id') teacherId: string,
    @Body() dto: SaveAiQuestionDraftDto,
  ): Promise<ApplicationResponse<unknown>> {
    return { message: 'Đã lưu bản nháp', data: await this.service.saveDraft(teacherId, dto) };
  }

  @Post('generate')
  async generate(
    @Body() dto: GenerateAiQuestionsDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown[]>> {
    const questions = await this.service.generate(dto, teacherId);
    return {
      message: `Đã tạo ${questions.length} câu hỏi để giáo viên kiểm duyệt`,
      data: questions,
    };
  }

  @Post('approve-bulk')
  async approveMany(
    @Body() dto: ApproveAiQuestionsDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown[]>> {
    const results = await this.service.approveMany(dto.questionIds, teacherId, dto.folderId);
    return { message: `Đã duyệt ${results.length} câu hỏi vào ngân hàng`, data: results };
  }

  @Patch(':id')
  async update(
    @Param('id') id: string,
    @Body() dto: UpdateGeneratedQuestionDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã cập nhật câu hỏi AI',
      data: await this.service.update(id, dto, teacherId),
    };
  }

  @Post(':id/regenerate')
  async regenerate(
    @Param('id') id: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã tạo lại câu hỏi',
      data: await this.service.regenerate(id, teacherId),
    };
  }

  @Post(':id/approve')
  async approve(
    @Param('id') id: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: ApproveAiQuestionDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã duyệt và lưu câu hỏi vào ngân hàng',
      data: await this.service.approve(id, teacherId, dto?.folderId),
    };
  }

  @Post(':id/reject')
  async reject(
    @Param('id') id: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã từ chối câu hỏi',
      data: await this.service.reject(id, teacherId),
    };
  }
}

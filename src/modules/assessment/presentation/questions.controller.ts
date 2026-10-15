import { Body, Controller, Delete, Get, Param, Patch, Post, Query, UploadedFile, UseInterceptors } from '@nestjs/common';
import { FileInterceptor } from '@nestjs/platform-express';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { AssessmentService } from '../application/services/assessment.service';
import {
  BulkMoveQuestionsDto,
  BulkMoveQuestionsToFolderDto,
  CreateQuestionFolderDto,
  CreateQuestionDto,
  ListQuestionsQueryDto,
  RenameQuestionFolderDto,
  UpdateQuestionDto,
} from '../application/dto/question.dto';

@ApiTags('Question bank')
@ApiBearerAuth('access-token')

@Controller('question-bank')
export class QuestionsController {
  constructor(private readonly assessmentService: AssessmentService) {}

  @Get()
  async findAll(
    @CurrentUser() user: AuthenticatedUser,
    @Query() query: ListQuestionsQueryDto,
  ): Promise<ApplicationResponse<unknown[]>> {
    return {
      message: 'Lấy danh sách câu hỏi thành công',
      data: await this.assessmentService.listQuestions(user.id, query),
    };
  }

  @Get('folders')
  async listFolders(@CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown[]>> {
    return { message: 'Lấy danh sách thư mục thành công', data: await this.assessmentService.listQuestionFolders(teacherId) };
  }

  @Post('folders')
  async createFolder(@Body() dto: CreateQuestionFolderDto, @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Tạo thư mục thành công', data: await this.assessmentService.createQuestionFolder(dto, teacherId) };
  }

  @Patch('folders/:id')
  async renameFolder(@Param('id') id: string, @Body() dto: RenameQuestionFolderDto, @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Đổi tên thư mục thành công', data: await this.assessmentService.renameQuestionFolder(id, dto, teacherId) };
  }

  @Delete('folders/:id')
  async deleteFolder(@Param('id') id: string, @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<Record<string, never>>> {
    return { message: 'Xóa thư mục thành công', data: await this.assessmentService.deleteQuestionFolder(id, teacherId) };
  }

  @Post('move-folder')
  async moveFolder(@Body() dto: BulkMoveQuestionsToFolderDto, @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Di chuyển câu hỏi vào thư mục thành công', data: await this.assessmentService.bulkMoveQuestionsToFolder(dto, teacherId) };
  }

  @Get(':id')
  async findOne(@Param('id') id: string, @CurrentUser() user: AuthenticatedUser): Promise<ApplicationResponse<unknown>> {
    return { message: 'Lấy câu hỏi thành công', data: await this.assessmentService.getQuestion(id, user.id) };
  }

  @Post()
  async create(@Body() dto: CreateQuestionDto, @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Tạo câu hỏi thành công', data: await this.assessmentService.createQuestion(dto, teacherId) };
  }

  @Post('move-topic')
  async moveTopic(
    @Body() dto: BulkMoveQuestionsDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Di chuyển câu hỏi sang chủ đề thành công',
      data: await this.assessmentService.bulkMoveQuestions(dto, teacherId),
    };
  }

  @Patch(':id')
  async update(
    @Param('id') id: string,
    @Body() dto: UpdateQuestionDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return { message: 'Cập nhật câu hỏi thành công', data: await this.assessmentService.updateQuestion(id, dto, teacherId) };
  }

  @Delete(':id')
  async remove(@Param('id') id: string, @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<Record<string, never>>> {
    return { message: 'Xóa câu hỏi thành công', data: await this.assessmentService.deleteQuestion(id, teacherId) };
  }

  @Post(':id/image')
  @UseInterceptors(FileInterceptor('file', { limits: { fileSize: 5 * 1024 * 1024, files: 1 } }))
  async uploadImage(@Param('id') id: string, @UploadedFile() file: Express.Multer.File | undefined, @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Đã lưu ảnh câu hỏi', data: await this.assessmentService.uploadQuestionImage(id, teacherId, file) };
  }

  @Get(':id/image')
  async image(@Param('id') id: string, @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<{ url: string }>> {
    return { message: 'Lấy ảnh câu hỏi thành công', data: await this.assessmentService.getQuestionImage(id, teacherId) };
  }

  @Delete(':id/image')
  async removeImage(@Param('id') id: string, @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<Record<string, never>>> {
    return { message: 'Đã gỡ ảnh câu hỏi', data: await this.assessmentService.removeQuestionImage(id, teacherId) };
  }
}

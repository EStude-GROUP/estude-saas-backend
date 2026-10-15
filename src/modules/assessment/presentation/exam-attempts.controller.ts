import { Body, Controller, Get, Param, Patch, Post } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { ParseObjectIdPipe } from '../../../common/pipes/parse-object-id.pipe';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { FinalizeManualAttemptDto, GradeEssayDto, SaveAnswerDto, StartAttemptDto, SubmitAttemptDto } from '../application/dto/attempt.dto';
import { AssessmentService } from '../application/services/assessment.service';

@ApiTags('Exam attempts')
@ApiBearerAuth('access-token')
@Controller()
export class ExamAttemptsController {
  constructor(private readonly assessmentService: AssessmentService) {}

  @Post('exams/:examId/attempts')

  async start(@Param('examId', ParseObjectIdPipe) examId: string, @Body() dto: StartAttemptDto, @CurrentUser() user: AuthenticatedUser): Promise<ApplicationResponse<unknown>> {
    return { message: 'Bắt đầu bài làm thành công', data: await this.assessmentService.startAttempt(examId, user, dto.accessCode) };
  }

  @Get('exam-attempts/:id')

  async get(@Param('id', ParseObjectIdPipe) id: string, @CurrentUser() user: AuthenticatedUser): Promise<ApplicationResponse<unknown>> {
    return { message: 'Lấy bài làm thành công', data: await this.assessmentService.getAttempt(id, user) };
  }

  @Patch('exam-attempts/:id/answer')
  async saveAnswer(
    @Param('id', ParseObjectIdPipe) id: string,
    @Body() dto: SaveAnswerDto,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã lưu câu trả lời',
      data: await this.assessmentService.saveAnswer(id, dto, studentId),
    };
  }

  @Post('exam-attempts/:id/submit')

  async submit(@Param('id', ParseObjectIdPipe) id: string, @Body() dto: SubmitAttemptDto, @CurrentUser('id') studentId: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Nộp bài thành công', data: await this.assessmentService.submitAttempt(id, studentId, dto) };
  }

  @Patch('exam-attempts/:id/essay-grades/:questionId')
  async gradeEssay(
    @Param('id', ParseObjectIdPipe) id: string,
    @Param('questionId', ParseObjectIdPipe) questionId: string,
    @Body() dto: GradeEssayDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return { message: 'Đã lưu điểm tự luận', data: await this.assessmentService.gradeEssayAttempt(id, questionId, teacherId, dto) };
  }

  @Post('exam-attempts/:id/finalize')
  async finalize(
    @Param('id', ParseObjectIdPipe) id: string,
    @Body() dto: FinalizeManualAttemptDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return { message: 'Đã hoàn tất chấm bài', data: await this.assessmentService.finalizeManualAttempt(id, teacherId, dto) };
  }
}

import { Body, Controller, Delete, Get, Param, Patch, Post, Query } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { ParseObjectIdPipe } from '../../../common/pipes/parse-object-id.pipe';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { CreateExamDto, CreateMakeupExamDto, RegradeExamQuestionDto, ResolveExamQuestionDto, UpdateExamDto } from '../application/dto/exam.dto';
import {
  AnalyzeExamListDto,
  CreateExamInsightActionDto,
  RequestClassAnalysisDto,
  SendSupportAlertDto,
  UpdateExamStudentReviewDto,
} from '../application/dto/exam-report.dto';
import { AssessmentService } from '../application/services/assessment.service';
import { ExamClassAnalysisService } from '../application/services/exam-class-analysis.service';
import { SubjectSupportService } from '../application/services/subject-support.service';
import { ExamExceptionDto } from '../../calendar/learning-exception.dto';
import { StudyEvidenceService } from '../application/services/study-evidence.service';
import { SelectBaselineDto } from '../application/dto/study-analysis.dto';
import { ReviewStudyAiRequestDto, StudyAiFeedbackDto } from '../application/dto/learning-intervention.dto';
import { StudyAiReviewService } from '../application/services/study-ai-review.service';

@ApiTags('Exams')
@ApiBearerAuth('access-token')
@Controller('exams')
export class ExamsController {
  constructor(
    private readonly assessmentService: AssessmentService,
    private readonly classAnalysis: ExamClassAnalysisService,
    private readonly subjectSupport: SubjectSupportService,
    private readonly evidence: StudyEvidenceService,
    private readonly aiReviews: StudyAiReviewService,
  ) {}

  @Get()
  async findAll(@CurrentUser() user: AuthenticatedUser): Promise<ApplicationResponse<unknown[]>> {
    return {
      message: 'Lấy danh sách bài kiểm tra thành công',
      data: await this.assessmentService.listExams(user),
    };
  }

  @Get('support/overview')
  async supportOverview(
    @CurrentUser('id') teacherId: string,
    @Query('fresh') fresh?: string,
    @Query('from') from?: string,
    @Query('to') to?: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy tổng quan hỗ trợ học tập các lớp thành công',
      data: await this.subjectSupport.overview(teacherId, fresh === 'true', from, to),
    };
  }

  @Get(':id')
  async findOne(
    @Param('id', ParseObjectIdPipe) id: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy bài kiểm tra thành công',
      data: await this.assessmentService.getExam(id, user),
    };
  }

  @Post()
  async create(
    @Body() dto: CreateExamDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Tạo bài kiểm tra thành công',
      data: await this.assessmentService.createExam(dto, teacherId),
    };
  }

  @Patch(':id')
  async update(
    @Param('id', ParseObjectIdPipe) id: string,
    @Body() dto: UpdateExamDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Cập nhật bài kiểm tra thành công',
      data: await this.assessmentService.updateExam(id, dto, teacherId),
    };
  }

  @Delete(':id')
  async remove(
    @Param('id', ParseObjectIdPipe) id: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<Record<string, never>>> {
    return {
      message: 'Xóa bài kiểm tra thành công',
      data: await this.assessmentService.deleteExam(id, teacherId),
    };
  }

  @Post(':id/publish')
  async publish(
    @Param('id', ParseObjectIdPipe) id: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Công bố bài kiểm tra thành công',
      data: await this.assessmentService.publishExam(id, teacherId),
    };
  }

  @Post(':id/results/publish')
  async publishResults(@Param('id', ParseObjectIdPipe) id: string, @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Đã công bố điểm bài kiểm tra', data: await this.assessmentService.publishExamResults(id, teacherId) };
  }

  @Post(':id/regrade-answer-key')
  async regradeAnswerKey(
    @Param('id', ParseObjectIdPipe) id: string,
    @Body() dto: RegradeExamQuestionDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return { message: 'Đã chấm lại theo đáp án được duyệt', data: await this.assessmentService.regradeAnswerKey(id, teacherId, dto) };
  }

  @Post(':id/makeup')
  async createMakeup(@Param('id', ParseObjectIdPipe) id: string, @Body() dto: CreateMakeupExamDto,
    @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Đã tạo bản nháp đề thi bù riêng', data: await this.assessmentService.createMakeupExam(id, dto, teacherId) };
  }

  @Post(':id/question-resolution')
  async resolveQuestion(@Param('id', ParseObjectIdPipe) id: string, @Body() dto: ResolveExamQuestionDto,
    @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Đã xử lý câu hỏi và chấm lại; điểm đã trả chưa thay đổi',
      data: await this.assessmentService.resolveFaultyQuestion(id, teacherId, dto) };
  }

  @Post(':id/archive')
  async archive(@Param('id', ParseObjectIdPipe) id: string, @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Đã lưu trữ bài kiểm tra', data: await this.assessmentService.archiveExam(id, teacherId) };
  }
  @Post(':id/students/:studentId/exception')
  async grantException(@Param('id', ParseObjectIdPipe) id: string, @Param('studentId', ParseObjectIdPipe) studentId: string,
    @CurrentUser('id') teacherId: string, @Body() dto: ExamExceptionDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Đã cập nhật lịch và số lượt riêng của học sinh',
      data: await this.assessmentService.grantExamException(id, studentId, teacherId, dto) };
  }

  @Get(':id/learning-exceptions')
  async exceptions(@Param('id', ParseObjectIdPipe) id: string, @CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Lịch riêng của học sinh', data: await this.assessmentService.examExceptions(id, teacherId) };
  }

  @Get(':id/submissions')
  async submissions(
    @Param('id', ParseObjectIdPipe) id: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown[]>> {
    return {
      message: 'Lấy danh sách bài nộp thành công',
      data: await this.assessmentService.listSubmissions(id, teacherId),
    };
  }

  @Get(':id/students/:studentId/evidence')
  async studentEvidence(
    @Param('id', ParseObjectIdPipe) id: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy bằng chứng học tập thành công',
      data: await this.evidence.listForTeacher(id, studentId, teacherId),
    };
  }

  @Get(':id/students/:studentId/attempts/:attemptId/study-analysis')
  async teacherStudyAnalysis(
    @Param('id', ParseObjectIdPipe) examId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy báo cáo AI cá nhân thành công',
      data: await this.aiReviews.getForTeacher(examId, attemptId, studentId, teacherId),
    };
  }

  @Post(':id/students/:studentId/attempts/:attemptId/study-analysis')
  async generateTeacherStudyAnalysis(
    @Param('id', ParseObjectIdPipe) examId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã tạo báo cáo AI cá nhân',
      data: await this.aiReviews.getForTeacher(examId, attemptId, studentId, teacherId, true),
    };
  }

  @Post(':id/students/:studentId/attempts/:attemptId/study-analysis/topic-suggestions')
  async suggestStudyTopics(
    @Param('id', ParseObjectIdPipe) examId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã đối chiếu câu hỏi với tài liệu môn học',
      data: await this.aiReviews.suggestTopics(examId, attemptId, studentId, teacherId),
    };
  }

  @Post(':id/students/:studentId/attempts/:attemptId/study-analysis/feedback')
  async teacherStudyAiFeedback(
    @Param('id', ParseObjectIdPipe) examId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: StudyAiFeedbackDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã ghi nhận phản hồi',
      data: await this.aiReviews.submitTeacherFeedback(
        examId,
        attemptId,
        studentId,
        teacherId,
        dto,
      ),
    };
  }

  @Patch(':id/students/:studentId/attempts/:attemptId/study-analysis/review')
  async reviewStudentAi(
    @Param('id', ParseObjectIdPipe) examId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: ReviewStudyAiRequestDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã xử lý nhận định AI',
      data: await this.aiReviews.review(
        examId,
        attemptId,
        studentId,
        teacherId,
        dto.targetKey,
        dto,
      ),
    };
  }

  @Post(':id/students/:studentId/baseline')
  async selectStudentBaseline(
    @Param('id', ParseObjectIdPipe) id: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @Body() dto: SelectBaselineDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã xác nhận mốc ban đầu',
      data: await this.evidence.selectBaseline(id, studentId, teacherId, dto),
    };
  }

  @Get(':id/class-report')
  async classReport(
    @Param('id', ParseObjectIdPipe) id: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy báo cáo kết quả lớp thành công',
      data: await this.assessmentService.getClassReport(id, teacherId),
    };
  }

  @Get(':id/subject-support')
  async subjectSupportReport(
    @Param('id', ParseObjectIdPipe) id: string,
    @CurrentUser('id') teacherId: string,
    @Query('fresh') fresh?: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy đánh giá học tập theo môn thành công',
      data: await this.subjectSupport.report(id, teacherId, fresh === 'true'),
    };
  }

  @Post(':id/subject-support/alerts')
  async sendSupportAlert(
    @Param('id', ParseObjectIdPipe) id: string,
    @CurrentUser() user: AuthenticatedUser,
    @Body() dto: SendSupportAlertDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã gửi thông báo hỗ trợ học tập',
      data: await this.subjectSupport.sendAlert(id, user, dto),
    };
  }

  @Post('list/ai-analysis')
  async examListAiAnalysis(
    @Body() dto: AnalyzeExamListDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Phân tích danh sách bài kiểm tra của lớp bằng AI thành công',
      data: await this.assessmentService.analyzeExamList(teacherId, dto),
    };
  }

  @Get(':id/class-report/ai-analysis')
  async getClassReportAiAnalysis(
    @Param('id', ParseObjectIdPipe) id: string,
    @CurrentUser('id') teacherId: string,
    @Query('fresh') fresh?: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy trạng thái phân tích thành công',
      data: await this.classAnalysis.getStatus(id, teacherId, fresh === 'true'),
    };
  }

  @Post(':id/class-report/ai-analysis')
  async classReportAiAnalysis(
    @Param('id', ParseObjectIdPipe) id: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: RequestClassAnalysisDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã tiếp nhận yêu cầu phân tích kết quả lớp',
      data: await this.classAnalysis.request(id, teacherId, dto.refresh),
    };
  }

  @Patch(':id/students/:studentId/review')
  async updateStudentReview(
    @Param('id', ParseObjectIdPipe) id: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @Body() dto: UpdateExamStudentReviewDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: dto.status === 'PUBLISHED' ? 'Đã công bố nhận xét' : 'Đã lưu bản nháp nhận xét',
      data: await this.assessmentService.updateStudentReview(id, studentId, teacherId, dto),
    };
  }

  @Post(':id/class-report/actions')
  async createInsightAction(
    @Param('id', ParseObjectIdPipe) id: string,
    @Body() dto: CreateExamInsightActionDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: dto.kind === 'ASSIGNMENT' ? 'Đã giao nhiệm vụ ôn tập' : 'Đã gửi thông báo',
      data: await this.assessmentService.createInsightAction(id, user, dto),
    };
  }
}

import { Body, Controller, Get, Param, Post } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import { ParseObjectIdPipe } from '../../../common/pipes/parse-object-id.pipe';
import {
  StartStudyPracticeDto,
  RetryStudyPracticeDto,
  StudyPracticeAttemptDto,
  SubmitStudyPracticeDto,
} from '../application/dto/study-analysis.dto';
import { StudyAnalysisService } from '../application/services/study-analysis.service';
import { StudyPracticeAttemptService } from '../application/services/study-practice-attempt.service';
import { StudyActivityService } from '../application/services/study-activity.service';
import { StudyAiReviewService } from '../application/services/study-ai-review.service';
import { PrepareMaterialPlanDto, StudyAiFeedbackDto } from '../application/dto/learning-intervention.dto';

@ApiTags('Study analysis')
@ApiBearerAuth('access-token')
@Controller()
export class StudyAnalysisController {
  constructor(
    private readonly studyAnalysisService: StudyAnalysisService,
    private readonly practiceAttempts: StudyPracticeAttemptService,
    private readonly activity: StudyActivityService,
    private readonly aiReviews: StudyAiReviewService,
  ) {}

  @Post('study-material-plans/teacher/exams/:examId/prepare')
  async prepareMaterialPlan(
    @Param('examId', ParseObjectIdPipe) examId: string,
    @Body() dto: PrepareMaterialPlanDto,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã khoanh vùng nội dung ôn tập từ câu sai và tài liệu',
      data: await this.studyAnalysisService.prepareMaterialPlan(examId, dto.studentId, teacherId, dto.materialId),
    };
  }

  @Get('study-practice-sets/:id')
  async getPracticeSet(
    @Param('id', ParseObjectIdPipe) id: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    const set = await this.studyAnalysisService.getPracticeSetForStudent(id, studentId);
    return { message: 'Lấy bài luyện thành công', data: set };
  }

  @Post('study-practice-sets/:id/start')
  async startPractice(
    @Param('id', ParseObjectIdPipe) id: string,
    @Body() dto: StartStudyPracticeDto,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã bắt đầu lượt ôn tập',
      data: await this.practiceAttempts.start(id, studentId, dto.attemptId, dto.mode),
    };
  }

  @Get('study-practice-sets/:id/attempts/:attemptId')
  async getPracticeAttempt(
    @Param('id', ParseObjectIdPipe) id: string,
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy lượt ôn tập thành công',
      data: await this.practiceAttempts.getAttempt(id, studentId, attemptId),
    };
  }

  @Get('study-practice-attempts/:attemptId')
  async getPracticeAttemptById(
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy lượt ôn tập thành công',
      data: await this.practiceAttempts.getAttemptById(studentId, attemptId),
    };
  }

  @Post('exam-attempts/:id/study-analysis')
  async generate(
    @Param('id', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Phân tích kết quả học tập thành công',
      data: await this.studyAnalysisService.getOrCreate(attemptId, studentId),
    };
  }

  @Get('exam-attempts/:id/study-analysis')
  async get(
    @Param('id', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy phân tích kết quả học tập thành công',
      data: await this.studyAnalysisService.get(attemptId, studentId),
    };
  }

  @Post('exam-attempts/:id/study-analysis/retry')
  async retryAnalysis(
    @Param('id', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã thử tạo lại phân tích kết quả học tập',
      data: await this.studyAnalysisService.retry(attemptId, studentId),
    };
  }

  @Post('exam-attempts/:id/study-analysis/feedback')
  async submitAiFeedback(
    @Param('id', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') studentId: string,
    @Body() dto: StudyAiFeedbackDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã ghi nhận phản hồi về nhận định AI',
      data: await this.aiReviews.submitStudentFeedback(attemptId, studentId, dto),
    };
  }

  @Get('exam-attempts/:id/study-activity')
  async getStudyActivity(
    @Param('id', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy thống kê ôn tập thành công',
      data: await this.activity.studentDashboard(attemptId, studentId),
    };
  }

  @Get('exams/:examId/students/:studentId/attempts/:attemptId/study-activity')
  async getTeacherStudyActivity(
    @Param('examId', ParseObjectIdPipe) examId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy lịch sử ôn tập cá nhân thành công',
      data: await this.activity.teacherDashboard(examId, studentId, attemptId, teacherId),
    };
  }

  @Post(
    'exams/:examId/students/:studentId/attempts/:attemptId/study-activity/review',
  )
  async regenerateTeacherStudyActivityReview(
    @Param('examId', ParseObjectIdPipe) examId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã cập nhật nhận xét AI về quá trình ôn tập',
      data: await this.activity.regenerateTeacherActivityReview(
        examId,
        studentId,
        attemptId,
        teacherId,
      ),
    };
  }

  @Get(
    'exams/:examId/students/:studentId/attempts/:attemptId/study-practice-attempts/:practiceAttemptId',
  )
  async getTeacherPracticeAttempt(
    @Param('examId', ParseObjectIdPipe) examId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @Param('practiceAttemptId', ParseObjectIdPipe) practiceAttemptId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy chi tiết lượt ôn tập thành công',
      data: await this.practiceAttempts.getAttemptForTeacher(
        examId,
        studentId,
        attemptId,
        teacherId,
        practiceAttemptId,
      ),
    };
  }

  @Post('exam-attempts/:id/study-activity/materials/:materialId/open')
  async openStudyMaterial(
    @Param('id', ParseObjectIdPipe) attemptId: string,
    @Param('materialId', ParseObjectIdPipe) materialId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã mở tài liệu ôn tập',
      data: await this.activity.openMaterial(attemptId, studentId, materialId),
    };
  }

  @Post('exam-attempts/:id/study-activity/views/:viewId/ping')
  async pingStudyMaterial(
    @Param('id', ParseObjectIdPipe) attemptId: string,
    @Param('viewId', ParseObjectIdPipe) viewId: string,
    @CurrentUser('id') studentId: string,
    @Body() body: { visible?: boolean } | undefined,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã ghi nhận thời gian xem tài liệu',
      data: await this.activity.updateMaterialView(attemptId, studentId, viewId, false, body?.visible !== false),
    };
  }

  @Post('exam-attempts/:id/study-activity/views/:viewId/close')
  async closeStudyMaterial(
    @Param('id', ParseObjectIdPipe) attemptId: string,
    @Param('viewId', ParseObjectIdPipe) viewId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã kết thúc phiên xem tài liệu',
      data: await this.activity.updateMaterialView(attemptId, studentId, viewId, true),
    };
  }

  @Post('study-practice-sets/:id/submit')
  async submitPractice(
    @Param('id', ParseObjectIdPipe) practiceSetId: string,
    @Body() dto: SubmitStudyPracticeDto,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Nộp bài ôn tập thành công',
      data: await this.studyAnalysisService.submitPractice(practiceSetId, studentId, dto),
    };
  }

  @Post('study-practice-sets/:id/retry')
  async retryPractice(
    @Param('id', ParseObjectIdPipe) practiceSetId: string,
    @Body() dto: RetryStudyPracticeDto,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã tạo lượt làm lại bộ câu hỏi ôn tập',
      data: await this.studyAnalysisService.retryPractice(
        practiceSetId,
        studentId,
        dto.attemptId,
        dto.practiceType,
      ),
    };
  }

  @Post('study-practice-sets/:id/questions/:questionId/hint')
  async getPracticeHint(
    @Param('id', ParseObjectIdPipe) practiceSetId: string,
    @Param('questionId', ParseObjectIdPipe) questionId: string,
    @Body() query: StudyPracticeAttemptDto,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy gợi ý cách giải thành công',
      data: await this.studyAnalysisService.getPracticeHint(
        practiceSetId,
        questionId,
        studentId,
        query.attemptId,
      ),
    };
  }
}

import {
  BadRequestException,
  Body,
  Controller,
  Get,
  Param,
  Patch,
  Post,
  Query,
} from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { ParseObjectIdPipe } from '../../../common/pipes/parse-object-id.pipe';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import {
  CancelLearningPlanDto,
  CreateLearningPlansDto,
  PlanVersionDto,
  SuggestLearningPlanDto,
  TaskDifficultyDto,
  UpdateLearningPlanDto,
  UpdateLearningTaskDto,
  AssignReassessmentDto,
  ReviewReassessmentDto,
  ImprovementReportQueryDto,
  LearningSupportReplyDto,
  UpdateLearningSupportStatusDto,
} from '../application/dto/learning-intervention.dto';
import { LearningPlanService } from '../application/services/learning-plan.service';
import { LearningSupportRequestService } from '../application/services/learning-support-request.service';
import { LearningImprovementService } from '../application/services/learning-improvement.service';
import { StudyAnalysisService } from '../application/services/study-analysis.service';
import { LearningSupportStatus } from '@prisma/client';

@ApiTags('Learning plans')
@ApiBearerAuth('access-token')
@Controller('learning-plans')
export class LearningPlansController {
  constructor(
    private readonly plans: LearningPlanService,
    private readonly supportRequests: LearningSupportRequestService,
    private readonly improvement: LearningImprovementService,
    private readonly studyAnalysis: StudyAnalysisService,
  ) {}

  private phase(value: string): 'AFTER' | 'RETENTION' {
    if (value !== 'AFTER' && value !== 'RETENTION')
      throw new BadRequestException('Loại đánh giá không hợp lệ');
    return value;
  }

  @Get('teacher/report')
  async classImprovementReport(
    @CurrentUser('id') teacherId: string,
    @Query() query: ImprovementReportQueryDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy báo cáo cải thiện của lớp thành công',
      data: await this.improvement.classReport(teacherId, query),
    };
  }

  @Post('teacher/exams/:examId/suggestions')
  async suggest(
    @Param('examId', ParseObjectIdPipe) examId: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: SuggestLearningPlanDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã tạo đề xuất lộ trình',
      data: await this.plans.suggest(examId, dto.studentId, teacherId, dto.objectiveId),
    };
  }

  @Post('teacher/exams/:examId')
  async createDrafts(
    @Param('examId', ParseObjectIdPipe) examId: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: CreateLearningPlansDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã lưu lộ trình nháp',
      data: await this.plans.createDrafts(examId, teacherId, dto),
    };
  }

  @Get('teacher/exams/:examId/objectives')
  async listObjectives(
    @Param('examId', ParseObjectIdPipe) examId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy mục tiêu kiến thức của lớp/môn thành công',
      data: await this.plans.listObjectives(examId, teacherId),
    };
  }

  @Get('teacher/exams/:examId')
  async listForTeacher(
    @Param('examId', ParseObjectIdPipe) examId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy lộ trình của bài kiểm tra thành công',
      data: await this.plans.listForTeacher(examId, teacherId),
    };
  }

  @Post('teacher/cohorts/:cohortId/publish')
  async publishCohort(
    @Param('cohortId', ParseObjectIdPipe) cohortId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã xử lý giao lộ trình cho nhóm',
      data: await this.plans.publishCohort(cohortId, teacherId),
    };
  }

  @Get('teacher/cohorts/:cohortId/progress')
  async cohortProgress(
    @Param('cohortId', ParseObjectIdPipe) cohortId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return { message: 'Lấy tiến độ ôn tập của nhóm thành công',
      data: await this.plans.cohortProgress(cohortId, teacherId) };
  }

  @Get('teacher/scopes/:classId/:subjectId')
  async listForScope(
    @Param('classId', ParseObjectIdPipe) classId: string,
    @Param('subjectId', ParseObjectIdPipe) subjectId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy lộ trình của lớp/môn thành công',
      data: await this.plans.listForScope(classId, subjectId, teacherId),
    };
  }

  @Get('teacher/support-requests/unread-count')
  async supportUnreadCount(
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy số yêu cầu hỗ trợ chưa đọc thành công',
      data: await this.supportRequests.unreadCount(teacherId),
    };
  }

  @Get('teacher/support-requests')
  async teacherSupportRequests(
    @CurrentUser('id') teacherId: string,
    @Query('status') status?: string,
  ): Promise<ApplicationResponse<unknown>> {
    if (status && !Object.values(LearningSupportStatus).includes(status as LearningSupportStatus))
      throw new BadRequestException('Trạng thái yêu cầu hỗ trợ không hợp lệ');
    return {
      message: 'Lấy hộp thư hỗ trợ thành công',
      data: await this.supportRequests.listForTeacher(
        teacherId,
        status as LearningSupportStatus | undefined,
      ),
    };
  }

  @Get('teacher/support-requests/:requestId')
  async teacherSupportRequest(
    @Param('requestId', ParseObjectIdPipe) requestId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy yêu cầu hỗ trợ thành công',
      data: await this.supportRequests.getForTeacher(requestId, teacherId),
    };
  }

  @Patch('teacher/support-requests/:requestId/status')
  async updateSupportStatus(
    @Param('requestId', ParseObjectIdPipe) requestId: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: UpdateLearningSupportStatusDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã cập nhật trạng thái hỗ trợ',
      data: await this.supportRequests.updateStatus(
        requestId,
        teacherId,
        dto.status,
      ),
    };
  }

  @Post('teacher/support-requests/:requestId/replies')
  async replySupportRequest(
    @Param('requestId', ParseObjectIdPipe) requestId: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: LearningSupportReplyDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã gửi phản hồi cho học sinh',
      data: await this.supportRequests.reply(requestId, teacherId, dto.content),
    };
  }

  @Get('teacher/:planId')
  async getForTeacher(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy lộ trình thành công',
      data: await this.plans.getForTeacher(planId, teacherId),
    };
  }

  @Get('teacher/:planId/practice-preview')
  async practicePreview(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy bộ câu luyện của lộ trình thành công',
      data: await this.plans.practicePreview(planId, teacherId),
    };
  }

  @Post('teacher/:planId/upgrade-material')
  async upgradeMaterial(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    const plan = await this.plans.getForTeacher(planId, teacherId);
    if (plan.objective?.granularity !== 'MATERIAL' || !plan.objective.key.startsWith('material:'))
      throw new BadRequestException('Lộ trình không dùng mục tiêu tài liệu');
    const prepared = await this.studyAnalysis.prepareMaterialPlan(
      plan.examId, plan.studentId, teacherId, plan.objective.key.slice('material:'.length),
    );
    return { message: 'Đã bổ sung bài luyện có căn cứ từ tài liệu',
      data: await this.plans.upgradeMaterialPlan(planId, teacherId, prepared.practiceSetId) };
  }

  @Get('teacher/:planId/improvement')
  async teacherImprovementProfile(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy hồ sơ cải thiện thành công',
      data: await this.improvement.teacherProfile(planId, teacherId),
    };
  }

  @Post('teacher/:planId/reassessments/:phase')
  async assignReassessment(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @Param('phase') phase: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: AssignReassessmentDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã giao bài đánh giá',
      data: await this.improvement.assign(planId, this.phase(phase), teacherId, dto),
    };
  }

  @Post('teacher/:planId/reassessments/:phase/review')
  async reviewReassessment(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @Param('phase') phase: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: ReviewReassessmentDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã lưu đánh giá cải thiện',
      data: await this.improvement.review(planId, this.phase(phase), teacherId, dto),
    };
  }

  @Patch('teacher/:planId')
  async updatePlan(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: UpdateLearningPlanDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã sửa lộ trình',
      data: await this.plans.updatePlan(planId, teacherId, dto),
    };
  }

  @Post('teacher/:planId/publish')
  async publish(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: PlanVersionDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã giao lộ trình',
      data: await this.plans.publish(planId, teacherId, dto.expectedVersion),
    };
  }

  @Post('teacher/:planId/cancel')
  async cancelPlan(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: CancelLearningPlanDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã hủy lộ trình',
      data: await this.plans.cancelPlan(planId, teacherId, dto),
    };
  }

  @Patch('teacher/tasks/:taskId')
  async updateTask(
    @Param('taskId', ParseObjectIdPipe) taskId: string,
    @CurrentUser('id') teacherId: string,
    @Body() dto: UpdateLearningTaskDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã sửa nhiệm vụ',
      data: await this.plans.updateTask(taskId, teacherId, dto),
    };
  }

  @Get('me')
  async myPlans(@CurrentUser('id') studentId: string): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy lộ trình đã giao thành công',
      data: await this.plans.listForStudent(studentId),
    };
  }

  @Get(':planId/support-requests')
  async mySupportRequests(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy lịch sử hỗ trợ thành công',
      data: await this.supportRequests.listForStudent(planId, studentId),
    };
  }

  @Post(':planId/support-requests/:requestId/read')
  async markMySupportRequestRead(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @Param('requestId', ParseObjectIdPipe) requestId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã đọc phản hồi hỗ trợ',
      data: await this.supportRequests.markStudentRead(planId, requestId, studentId),
    };
  }

  @Get(':planId')
  async myPlan(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy lộ trình thành công',
      data: await this.plans.getForStudent(planId, studentId),
    };
  }

  @Get(':planId/improvement')
  async myImprovementProfile(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy tiến bộ học tập thành công',
      data: await this.improvement.studentProfile(planId, studentId),
    };
  }

  @Post(':planId/tasks/:taskId/start')
  async startTask(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @Param('taskId', ParseObjectIdPipe) taskId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã bắt đầu nhiệm vụ',
      data: await this.plans.startTask(planId, taskId, studentId),
    };
  }

  @Post(':planId/tasks/:taskId/complete')
  async completeMaterialTask(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @Param('taskId', ParseObjectIdPipe) taskId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã ghi nhận hoàn thành tài liệu',
      data: await this.plans.completeMaterialTask(planId, taskId, studentId),
    };
  }

  @Post(':planId/tasks/:taskId/difficulty')
  async recordDifficulty(
    @Param('planId', ParseObjectIdPipe) planId: string,
    @Param('taskId', ParseObjectIdPipe) taskId: string,
    @CurrentUser('id') studentId: string,
    @Body() dto: TaskDifficultyDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã ghi nhận khó khăn',
      data: await this.supportRequests.sendFromStudent(
        planId,
        taskId,
        studentId,
        dto.note,
      ),
    };
  }
}

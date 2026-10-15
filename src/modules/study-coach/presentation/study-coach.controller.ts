import { Body, Controller, Delete, Get, Param, Post, Query } from '@nestjs/common';
import {
  ApiBearerAuth,
  ApiConflictResponse,
  ApiForbiddenResponse,
  ApiNotFoundResponse,
  ApiOkResponse,
  ApiOperation,
  ApiServiceUnavailableResponse,
  ApiTags,
  ApiUnauthorizedResponse,
} from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import { ParseObjectIdPipe } from '../../../common/pipes/parse-object-id.pipe';
import {
  CreateStudyCoachMaterialUploadDto,
  CompleteFlashcardSessionDto,
  FlashcardReviewFoundationDto,
  ListConceptMasteryDto,
  ListStudyCoachFlashcardsDto,
  ListStudyCoachQuizzesDto,
  StudyCoachFlashcardQueueDto,
  StudyCoachQuizConfigurationDto,
  SubmitStudyCoachQuizAnswerDto,
  SubmitStudyCoachQuizDto,
} from '../application/dto/study-coach.dto';
import { StudyCoachFlashcardService } from '../application/services/study-coach-flashcard.service';
import { StudyCoachGenerationService } from '../application/services/study-coach-generation.service';
import { StudyCoachMaterialService } from '../application/services/study-coach-material.service';
import { StudyCoachQuizService } from '../application/services/study-coach-quiz.service';
import { ConceptMasteryService } from '../application/services/concept-mastery.service';
import { LearningInsightQueryDto } from '../application/dto/learning-insight.dto';
import { LearningInsightService } from '../application/services/learning-insight.service';
import {
  ListStudyCoachMaterialsDto,
  StudyCoachCapabilitiesResponseDto,
  StudyCoachKnowledgeMapResponseDto,
  StudyCoachMaterialPageResponseDto,
  StudyCoachMaterialResponseDto,
} from '../application/dto/study-coach-read.dto';
import { StudyCoachReadService } from '../application/services/study-coach-read.service';
import { StudyCoachCapabilityService } from '../application/services/study-coach-capability.service';

@ApiTags('AI Study Coach')
@ApiBearerAuth('access-token')
@ApiUnauthorizedResponse({ description: 'Yêu cầu JWT hợp lệ' })
@ApiForbiddenResponse({ description: 'Tài khoản không có quyền Study Coach phù hợp' })
@Controller('study-coach')
export class StudyCoachController {
  constructor(
    private readonly materials: StudyCoachMaterialService,
    private readonly generation: StudyCoachGenerationService,
    private readonly flashcards: StudyCoachFlashcardService,
    private readonly quizzes: StudyCoachQuizService,
    private readonly mastery: ConceptMasteryService,
    private readonly insights: LearningInsightService,
    private readonly reads: StudyCoachReadService,
    private readonly capabilities: StudyCoachCapabilityService,
  ) {}

  @Get('capabilities')
  @ApiOperation({ summary: 'Lấy các capability AI Study Coach đang khả dụng trên server' })
  @ApiOkResponse({ type: StudyCoachCapabilitiesResponseDto })
  getCapabilities(
    @CurrentUser() user: AuthenticatedUser,
  ): ApplicationResponse<StudyCoachCapabilitiesResponseDto> {
    return {
      message: 'Lấy capability Study Coach thành công',
      data: this.capabilities.get(user),
    };
  }

  @Get('materials')
  @ApiOperation({ summary: 'Liệt kê tài liệu Study Coach của học sinh hiện tại' })
  @ApiOkResponse({ type: StudyCoachMaterialPageResponseDto })
  async listMaterials(
    @Query() query: ListStudyCoachMaterialsDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<StudyCoachMaterialPageResponseDto>> {
    return {
      message: 'Lấy danh sách tài liệu Study Coach thành công',
      data: await this.reads.listMaterials(user, query),
    };
  }

  @Get('materials/:id/knowledge-map')
  @ApiOperation({ summary: 'Lấy Knowledge Map hiện hành của tài liệu Study Coach' })
  @ApiOkResponse({ type: StudyCoachKnowledgeMapResponseDto })
  @ApiNotFoundResponse({ description: 'Tài liệu không tồn tại hoặc không thuộc học sinh' })
  @ApiConflictResponse({ description: 'Tài liệu hoặc Knowledge Map chưa xử lý xong' })
  @ApiServiceUnavailableResponse({ description: 'Knowledge Map hiện hành không nhất quán' })
  async getKnowledgeMap(
    @Param('id', ParseObjectIdPipe) materialId: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<StudyCoachKnowledgeMapResponseDto>> {
    return {
      message: 'Lấy Knowledge Map thành công',
      data: await this.reads.getKnowledgeMap(user, materialId),
    };
  }

  @Get('materials/:id')
  @ApiOperation({ summary: 'Lấy trạng thái tài liệu Study Coach của học sinh hiện tại' })
  @ApiOkResponse({ type: StudyCoachMaterialResponseDto })
  @ApiNotFoundResponse({ description: 'Tài liệu không tồn tại hoặc không thuộc học sinh' })
  async getMaterial(
    @Param('id', ParseObjectIdPipe) materialId: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<StudyCoachMaterialResponseDto>> {
    return {
      message: 'Lấy tài liệu Study Coach thành công',
      data: await this.reads.getMaterial(user, materialId),
    };
  }

  @Delete('materials/:id')
  @ApiOperation({ summary: 'Xóa tài liệu Study Coach xử lý thất bại hoặc đã hủy' })
  @ApiOkResponse({ description: 'Tài liệu đã được xóa khỏi Study Coach' })
  @ApiNotFoundResponse({ description: 'Tài liệu không tồn tại hoặc không thuộc học sinh' })
  @ApiConflictResponse({ description: 'Trạng thái hiện tại của tài liệu không cho phép xóa' })
  async deleteMaterial(
    @Param('id', ParseObjectIdPipe) materialId: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<{ id: string }>> {
    return {
      message: 'Đã xóa tài liệu Study Coach',
      data: await this.materials.deleteUnavailable(user, materialId),
    };
  }

  @Get('insights')
  async listInsights(
    @Query() query: LearningInsightQueryDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy phân tích học tập thành công',
      data: await this.insights.list(user, query),
    };
  }

  @Post('insights/generate')
  async generateInsight(
    @Body() dto: LearningInsightQueryDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy kết quả phân tích học tập thành công',
      data: await this.insights.generate(user, dto),
    };
  }

  @Get('insights/:id')
  async getInsight(
    @Param('id', ParseObjectIdPipe) id: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy phân tích học tập thành công',
      data: await this.insights.getOne(user, id),
    };
  }

  @Post('materials/upload-url')
  async createMaterialUpload(
    @Body() dto: CreateStudyCoachMaterialUploadDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Tạo URL tải tài liệu Study Coach thành công',
      data: await this.materials.createUpload(user, dto),
    };
  }

  @Post('materials/:id/confirm')
  async confirmMaterialUpload(
    @Param('id', ParseObjectIdPipe) materialId: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Xác nhận tài liệu Study Coach thành công',
      data: await this.materials.confirmUpload(user, materialId),
    };
  }

  @Post('materials/:id/process')
  async processMaterial(
    @Param('id', ParseObjectIdPipe) materialId: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã xếp hàng xử lý tài liệu Study Coach',
      data: await this.generation.process(user, materialId),
    };
  }

  @Post('materials/:id/cancel')
  @ApiOperation({ summary: 'Há»§y job AI Ä‘ang xá»­ lÃ½ tÃ i liá»‡u Study Coach' })
  @ApiConflictResponse({ description: 'Job Ä‘Ã£ káº¿t thÃºc hoáº·c khÃ´ng cÃ²n cÃ³ thá»ƒ há»§y' })
  async cancelMaterial(
    @Param('id', ParseObjectIdPipe) materialId: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'ÄÃ£ há»§y xá»­ lÃ½ tÃ i liá»‡u Study Coach',
      data: await this.generation.cancel(user, materialId),
    };
  }

  @Get('jobs/:id')
  async getGenerationJob(
    @Param('id', ParseObjectIdPipe) jobId: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy trạng thái xử lý tài liệu thành công',
      data: await this.generation.getJob(user, jobId),
    };
  }

  @Get('flashcards')
  async listFlashcards(
    @Query() query: ListStudyCoachFlashcardsDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy danh sách flashcard thành công',
      data: await this.flashcards.list(user, query),
    };
  }

  @Get('flashcards/due')
  async dueFlashcards(
    @Query() query: StudyCoachFlashcardQueueDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy hàng đợi flashcard thành công',
      data: await this.flashcards.dueQueue(user, query),
    };
  }

  @Get('flashcards/:id')
  async getFlashcard(
    @Param('id', ParseObjectIdPipe) flashcardId: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy flashcard thành công',
      data: await this.flashcards.getOne(user, flashcardId),
    };
  }

  @Post('flashcards/:id/review')
  async reviewFlashcard(
    @Param('id', ParseObjectIdPipe) flashcardId: string,
    @Body() dto: FlashcardReviewFoundationDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Ghi nhận kết quả ôn flashcard thành công',
      data: await this.flashcards.review(user, flashcardId, dto),
    };
  }

  @Post('flashcards/sessions/complete')
  async completeFlashcardSession(
    @Body() dto: CompleteFlashcardSessionDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Ghi nhận phiên ôn thẻ hoàn thành',
      data: await this.flashcards.completeSession(user, dto),
    };
  }

  @Get('quizzes')
  async listQuizzes(
    @Query() query: ListStudyCoachQuizzesDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy danh sách Study Coach Quiz thành công',
      data: await this.quizzes.list(user, query),
    };
  }

  @Get('quizzes/history')
  async listQuizHistory(
    @Query() query: ListStudyCoachQuizzesDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy lịch sử bài luyện thành công',
      data: await this.quizzes.history(user, query),
    };
  }

  @Get('quizzes/:examId/export')
  async exportQuizQuestions(
    @Param('examId', ParseObjectIdPipe) examId: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy nội dung xuất PDF thành công',
      data: await this.quizzes.exportQuestions(user, examId),
    };
  }

  @Get('mastery')
  async listMastery(
    @Query() query: ListConceptMasteryDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy danh sách concept mastery thành công',
      data: await this.mastery.list(user, query),
    };
  }

  @Get('mastery/concepts/:conceptId')
  async getConceptMastery(
    @Param('conceptId', ParseObjectIdPipe) conceptId: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy concept mastery thành công',
      data: await this.mastery.getOne(user, conceptId),
    };
  }

  @Post('quizzes/:examId/start')
  async startQuiz(
    @Param('examId', ParseObjectIdPipe) examId: string,
    @Body() dto: StudyCoachQuizConfigurationDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Bắt đầu Study Coach Quiz thành công',
      data: await this.quizzes.start(user, examId, dto),
    };
  }

  @Get('quizzes/attempts/:attemptId')
  async getQuizAttempt(
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy Study Coach Quiz attempt thành công',
      data: await this.quizzes.getAttempt(user, attemptId),
    };
  }

  @Post('quizzes/attempts/:attemptId/answers')
  async submitQuizAnswer(
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @Body() dto: SubmitStudyCoachQuizAnswerDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Ghi nhận câu trả lời thành công',
      data: await this.quizzes.answer(user, attemptId, dto),
    };
  }

  @Post('quizzes/attempts/:attemptId/submit')
  async submitQuiz(
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @Body() dto: SubmitStudyCoachQuizDto,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Nộp Study Coach Quiz thành công',
      data: await this.quizzes.submit(user, attemptId, dto),
    };
  }

  @Get('quizzes/attempts/:attemptId/result')
  async getQuizResult(
    @Param('attemptId', ParseObjectIdPipe) attemptId: string,
    @CurrentUser() user: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy kết quả Study Coach Quiz thành công',
      data: await this.quizzes.result(user, attemptId),
    };
  }
}

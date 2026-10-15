import {
  BadRequestException,
  Body,
  Controller,
  Delete,
  Get,
  HttpCode,
  Param,
  Patch,
  PipeTransform,
  Post,
  Query,
} from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { AssignmentService } from '../application/assignment.service';
import { AssignmentExceptionDto } from '../../calendar/learning-exception.dto';
import {
  AssignmentLifecycleDto,
  CreateAssignmentDto,
  ExcuseRecipientDto,
  GradeSubmissionDto,
  ReturnSubmissionDto,
  SubmissionUploadDto,
  SubmitAssignmentDto,
  UpdateAssignmentDto,
} from '../application/assignment.dto';

class AssignmentIdPipe implements PipeTransform {
  transform(value: string) {
    if (!/^[a-f\d]{24}$/i.test(value)) throw new BadRequestException('ID bài tập không hợp lệ');
    return value;
  }
}
const idPipe = new AssignmentIdPipe();
const result = async <T>(data: Promise<T>) => ({
  message: 'Thao tác bài tập thành công',
  data: await data,
});

@ApiTags('Lesson assignments')
@ApiBearerAuth('access-token')
@Controller()
export class AssignmentController {
  constructor(private readonly service: AssignmentService) {}

  @Get('teacher/lessons/:lessonId/assignments')
  listTeacher(@CurrentUser() actor: AuthenticatedUser, @Param('lessonId', idPipe) id: string) {
    return result(this.service.listTeacher(actor, id));
  }
  @Post('teacher/lessons/:lessonId/assignments')
  createAssignment(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('lessonId', idPipe) id: string,
    @Body() dto: CreateAssignmentDto,
  ) {
    return result(this.service.create(actor, id, dto));
  }
  @Get('teacher/assignments/:id')
  teacherDetail(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Query('filter') filter?: string,
  ) {
    return result(this.service.teacherDetail(actor, id, filter));
  }
  @Get('teacher/assignments/:id/preview')
  previewAssignment(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.service.teacherDetail(actor, id));
  }
  @Patch('teacher/assignments/:id')
  updateAssignment(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: UpdateAssignmentDto,
  ) {
    return result(this.service.update(actor, id, dto));
  }
  @Patch('teacher/assignments/:id/lifecycle')
  assignmentLifecycle(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: AssignmentLifecycleDto,
  ) {
    return result(this.service.lifecycle(actor, id, dto));
  }
  @Delete('teacher/assignments/:id')
  deleteAssignment(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.service.remove(actor, id));
  }
  @Patch('teacher/assignments/:id/recipients/:studentId/excuse')
  excuseRecipient(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Param('studentId', idPipe) studentId: string,
    @Body() dto: ExcuseRecipientDto,
  ) {
    return result(this.service.excuse(actor, id, studentId, dto));
  }
  @Post('teacher/assignments/:id/recipients/:studentId/exception')
  grantException(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string,
    @Param('studentId', idPipe) studentId: string, @Body() dto: AssignmentExceptionDto) {
    return result(this.service.grantException(actor, id, studentId, dto));
  }
  @Get('teacher/assignment-submissions/:id')
  teacherAttempt(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.service.teacherAttempt(actor, id));
  }
  @Patch('teacher/assignment-submissions/:id/grade')
  gradeSubmission(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: GradeSubmissionDto,
  ) {
    return result(this.service.grade(actor, id, dto));
  }
  @Post('teacher/assignment-submissions/:id/return')
  @HttpCode(200)
  returnSubmission(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: ReturnSubmissionDto,
  ) {
    return result(this.service.returnGrade(actor, id, dto));
  }

  @Get('student/assignments')
  listStudent(@CurrentUser() actor: AuthenticatedUser, @Query('lessonId') lessonId?: string) {
    if (lessonId) idPipe.transform(lessonId);
    return result(this.service.studentList(actor, lessonId));
  }
  @Get('student/assignments/history')
  studentHistory(@CurrentUser() actor: AuthenticatedUser) {
    return result(this.service.studentList(actor, undefined, true));
  }
  @Get('student/assignments/:id/history')
  studentDetailHistory(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.service.studentDetail(actor, id, true));
  }
  @Get('student/assignments/:id')
  studentDetail(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.service.studentDetail(actor, id));
  }
  @Post('student/assignments/:id/submissions')
  submitAssignment(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: SubmitAssignmentDto,
  ) {
    return result(this.service.submit(actor, id, dto));
  }
  @Post('student/assignments/:id/files/upload-url')
  uploadSubmissionFile(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: SubmissionUploadDto,
  ) {
    return result(this.service.upload(actor, id, dto));
  }
  @Post('student/assignment-files/:id/confirm')
  confirmSubmissionFile(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.service.confirmUpload(actor, id));
  }
  @Get('assignment-files/:id/access')
  submissionFileAccess(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.service.fileAccess(actor, id));
  }
}

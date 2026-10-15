import { Body, Controller, Delete, Get, Param, Patch, Post } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CourseOfferingStatus } from '@prisma/client';
import { CurrentUser } from '../../common/decorators/current-user.decorator';
import { AuthenticatedUser } from '../../common/interfaces/authenticated-user.interface';
import {
  AssignCourseTeacherDto,
  CourseTransitionDto,
  CreateCourseOfferingDto,
  EnrollCourseStudentDto,
  ReplacePrimaryTeacherDto,
  UpdateCourseOfferingDto,
} from './course.dto';
import { CourseService } from './course.service';

@ApiTags('Course offerings')
@ApiBearerAuth('access-token')
@Controller('course-offerings')
export class CourseController {
  constructor(private readonly service: CourseService) {}

  @Get()
  list(@CurrentUser() actor: AuthenticatedUser) {
    return this.service.list(actor);
  }

  @Get('readiness')
  readiness() {
    return this.service.readiness();
  }

  @Get('my-history')
  studentHistory(@CurrentUser() actor: AuthenticatedUser) {
    return this.service.studentHistory(actor);
  }

  @Get(':id')
  get(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string) {
    return this.service.get(actor, id);
  }

  @Get(':id/members')
  members(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string) {
    return this.service.members(actor, id);
  }

  @Post()
  create(@CurrentUser() actor: AuthenticatedUser, @Body() dto: CreateCourseOfferingDto) {
    return this.service.create(actor, dto);
  }

  @Patch(':id')
  update(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string,
    @Body() dto: UpdateCourseOfferingDto) {
    return this.service.update(actor, id, dto);
  }

  @Post(':id/teachers')
  assignTeacher(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string,
    @Body() dto: AssignCourseTeacherDto) {
    return this.service.assignTeacher(actor, id, dto);
  }

  @Post(':id/primary-teacher')
  replacePrimary(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string,
    @Body() dto: ReplacePrimaryTeacherDto) {
    return this.service.replacePrimary(actor, id, dto.teacherId);
  }

  @Delete(':id/teachers/:teacherId')
  endTeacher(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string,
    @Param('teacherId') teacherId: string) {
    return this.service.endTeacher(actor, id, teacherId);
  }

  @Post(':id/students')
  enroll(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string,
    @Body() dto: EnrollCourseStudentDto) {
    return this.service.enroll(actor, id, dto);
  }

  @Delete(':id/students/:studentId')
  withdraw(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string,
    @Param('studentId') studentId: string) {
    return this.service.withdraw(actor, id, studentId);
  }

  @Post(':id/open')
  open(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string,
    @Body() dto?: CourseTransitionDto) {
    return this.service.transition(actor, id, CourseOfferingStatus.OPEN, dto?.reason);
  }

  @Post(':id/close')
  close(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string,
    @Body() dto?: CourseTransitionDto) {
    return this.service.transition(actor, id, CourseOfferingStatus.CLOSED, dto?.reason);
  }

  @Post(':id/archive')
  archive(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string,
    @Body() dto?: CourseTransitionDto) {
    return this.service.transition(actor, id, CourseOfferingStatus.ARCHIVED, dto?.reason);
  }
}

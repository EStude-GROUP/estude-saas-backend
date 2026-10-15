import { BadRequestException, Controller, Get, Param, PipeTransform, Post } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { ProgressService } from '../application/services/progress.service';

class ProgressIdPipe implements PipeTransform {
  transform(value: string) {
    if (!/^[a-f\d]{24}$/i.test(value)) throw new BadRequestException('ID không hợp lệ');
    return value;
  }
}
const idPipe = new ProgressIdPipe();
const result = async <T>(data: Promise<T>) => ({ message: 'Đã tải tiến độ học tập', data: await data });

@ApiTags('Learning progress')
@ApiBearerAuth('access-token')
@Controller()
export class ProgressController {
  constructor(private readonly progress: ProgressService) {}

  @Get('student/courses/:classId/:subjectId/progress')
  studentCourse(@CurrentUser() actor: AuthenticatedUser,
    @Param('classId', idPipe) classId: string, @Param('subjectId', idPipe) subjectId: string) {
    return result(this.progress.studentCourse(actor.id, classId, subjectId));
  }

  @Get('teacher/assigned-classes/:classId/subjects/:subjectId/progress')
  teacherCourse(@CurrentUser() actor: AuthenticatedUser,
    @Param('classId', idPipe) classId: string, @Param('subjectId', idPipe) subjectId: string) {
    return result(this.progress.teacherCourse(actor, classId, subjectId));
  }

  @Post('student/lessons/:id/complete')
  completeEmptyLesson(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.progress.completeEmptyLesson(actor.id, id));
  }

  @Get('student/lessons/:id/progress/history')
  lessonHistory(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.progress.lessonHistory(actor.id, id));
  }
}

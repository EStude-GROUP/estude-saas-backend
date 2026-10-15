import {
  BadRequestException,
  Body,
  Controller,
  Delete,
  Get,
  Param,
  Patch,
  PipeTransform,
  Post,
} from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { ContentService } from '../application/services/content.service';
import {
  ContentLifecycleDto,
  CreateLessonDto,
  CreateLessonResourceDto,
  ReorderContentDto,
  UpdateLessonDto,
  UpdateLessonResourceDto,
} from '../application/dto/content.dto';
import { CreateMaterialUploadDto } from '../application/dto/academic-data.dto';

class ContentIdPipe implements PipeTransform {
  transform(value: string) {
    if (!/^[a-f\d]{24}$/i.test(value)) throw new BadRequestException('ID nội dung không hợp lệ');
    return value;
  }
}
const idPipe = new ContentIdPipe();
const result = async <T>(data: Promise<T>) => ({
  message: 'Thao tác nội dung học tập thành công',
  data: await data,
});

@ApiTags('Learning content')
@ApiBearerAuth('access-token')
@Controller()
export class ContentController {
  constructor(private readonly content: ContentService) {}

  @Get('teacher/class-topics/:id/preview')
  previewTopic(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.content.previewTopic(actor, id));
  }

  @Patch('teacher/class-topics/:id/lifecycle')
  topicLifecycle(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: ContentLifecycleDto,
  ) {
    return result(this.content.setTopicStatus(actor, id, dto));
  }

  @Post('teacher/assigned-classes/:classId/subjects/:subjectId/topics/reorder')
  reorderTopics(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('classId', idPipe) classId: string,
    @Param('subjectId', idPipe) subjectId: string,
    @Body() dto: ReorderContentDto,
  ) {
    return result(this.content.reorderTopics(actor, classId, subjectId, dto.ids));
  }

  @Get('teacher/class-topics/:id/lessons')
  async lessons(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.content.previewTopic(actor, id).then((t) => t.lessons));
  }

  @Post('teacher/class-topics/:id/lessons')
  createLesson(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: CreateLessonDto,
  ) {
    return result(this.content.createLesson(actor, id, dto));
  }

  @Patch('teacher/lessons/:id')
  updateLesson(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: UpdateLessonDto,
  ) {
    return result(this.content.updateLesson(actor, id, dto));
  }

  @Delete('teacher/lessons/:id')
  deleteLesson(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.content.deleteLesson(actor, id));
  }

  @Patch('teacher/lessons/:id/lifecycle')
  lessonLifecycle(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: ContentLifecycleDto,
  ) {
    return result(this.content.setLessonStatus(actor, id, dto));
  }

  @Post('teacher/class-topics/:id/lessons/reorder')
  reorderLessons(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: ReorderContentDto,
  ) {
    return result(this.content.reorderLessons(actor, id, dto.ids));
  }

  @Post('teacher/lessons/:id/resources')
  addResource(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: CreateLessonResourceDto,
  ) {
    return result(this.content.addResource(actor, id, dto));
  }

  @Post('teacher/lessons/:id/materials/upload-url')
  uploadLessonMaterial(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: CreateMaterialUploadDto,
  ) {
    return result(this.content.uploadLesson(actor, id, dto));
  }

  @Patch('teacher/lesson-resources/:id')
  updateResource(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: UpdateLessonResourceDto,
  ) {
    return result(this.content.updateResource(actor, id, dto));
  }

  @Patch('teacher/lesson-resources/:id/lifecycle')
  resourceLifecycle(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: ContentLifecycleDto,
  ) {
    return result(this.content.setResourceStatus(actor, id, dto));
  }

  @Post('teacher/lesson-resources/:id/show-to-students')
  showResourceToStudents(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.content.showResourceToStudents(actor, id));
  }

  @Delete('teacher/lesson-resources/:id')
  deleteResource(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.content.deleteResource(actor, id));
  }

  @Post('teacher/lessons/:id/resources/reorder')
  reorderResources(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', idPipe) id: string,
    @Body() dto: ReorderContentDto,
  ) {
    return result(this.content.reorderResources(actor, id, dto.ids));
  }

  @Get('teacher/lesson-resources/:id/access')
  resourcePreview(@CurrentUser() actor: AuthenticatedUser, @Param('id', idPipe) id: string) {
    return result(this.content.teacherResourceAccess(actor, id));
  }

  @Get('student/lessons/:id')
  studentLesson(@CurrentUser('id') studentId: string, @Param('id', idPipe) id: string) {
    return result(this.content.studentLesson(studentId, id));
  }

  @Get('student/lesson-resources/:id/access')
  studentResource(@CurrentUser('id') studentId: string, @Param('id', idPipe) id: string) {
    return result(this.content.studentResourceAccess(studentId, id));
  }
}

import {
  Body,
  Controller,
  Delete,
  ForbiddenException,
  Get,
  Param,
  Patch,
  Post,
  Query,
  StreamableFile,
  UploadedFile,
  UseInterceptors,
} from '@nestjs/common';
import { FileInterceptor } from '@nestjs/platform-express';
import { ApiBearerAuth, ApiBody, ApiConsumes, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { UserRole } from '../../../common/enums/user-role.enum';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import {
  BulkAssignMaterialsDto,
  CreateAcademicYearDto,
  AssignClassMemberDto,
  CreateClassTopicDto,
  CreateClassDto,
  CreateGradeComponentDto,
  CreateSubjectTeacherAssignmentDto,
  CreateSubjectDto,
  CreateTermDto,
  CreateTopicDto,
  CreateMaterialUploadDto,
  UpdateAcademicYearDto,
  UpdateClassDto,
  UpdateClassTopicDto,
  UpdateGradeComponentDto,
  UpdateSubjectTeacherAssignmentDto,
  UpdateSubjectDto,
  UpdateTermDto,
  ValidateGradeConfigurationDto,
} from '../application/dto/academic-data.dto';
import { AcademicDataService } from '../application/services/academic-data.service';

@ApiTags('Academic data')
@ApiBearerAuth('access-token')
@Controller()
export class AcademicDataController {
  constructor(private readonly academicDataService: AcademicDataService) {}

  private requireAdmin(role: UserRole): void {
    if (role !== UserRole.ADMIN) throw new ForbiddenException('Chỉ quản trị viên được phân công thành viên của lớp');
  }

  @Get('academic-years')
  async academicYears(@Query('includeInactive') includeInactive?: string): Promise<ApplicationResponse<unknown[]>> {
    return { message: 'Lấy danh sách năm học thành công', data: await this.academicDataService.listAcademicYears(includeInactive === 'true') };
  }

  @Post('academic-years')

  async createAcademicYear(@Body() dto: CreateAcademicYearDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Tạo năm học thành công', data: await this.academicDataService.createAcademicYear(dto) };
  }

  @Patch('academic-years/:id')

  async updateAcademicYear(@Param('id') id: string, @Body() dto: UpdateAcademicYearDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Cập nhật năm học thành công', data: await this.academicDataService.updateAcademicYear(id, dto) };
  }

  @Delete('academic-years/:id')

  async deleteAcademicYear(@Param('id') id: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Xóa mềm năm học thành công', data: await this.academicDataService.deleteAcademicYear(id) };
  }

  @Get('terms')
  async terms(@Query('academicYearId') academicYearId?: string, @Query('includeInactive') includeInactive?: string): Promise<ApplicationResponse<unknown[]>> {
    return { message: 'Lấy danh sách học kỳ thành công', data: await this.academicDataService.listTerms(academicYearId, includeInactive === 'true') };
  }

  @Post('terms')

  async createTerm(@Body() dto: CreateTermDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Tạo học kỳ thành công', data: await this.academicDataService.createTerm(dto) };
  }

  @Get('terms/:id/closure-checklist')
  async termClosureChecklist(@Param('id') id: string, @Query('target') target = 'COMPLETED') {
    return { data: await this.academicDataService.termClosureChecklist(id, target), message: 'Các việc cần xử lý trước khi chốt học kỳ' };
  }

  @Patch('terms/:id')

  async updateTerm(@Param('id') id: string, @Body() dto: UpdateTermDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Cập nhật học kỳ thành công', data: await this.academicDataService.updateTerm(id, dto) };
  }

  @Delete('terms/:id')

  async deleteTerm(@Param('id') id: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Xóa mềm học kỳ thành công', data: await this.academicDataService.deleteTerm(id) };
  }

  @Get('subjects')
  async subjects(
    @Query('includeInactive') includeInactive?: string,
    @Query('search') search?: string,
    @Query('limit') limit?: string,
  ): Promise<ApplicationResponse<unknown[]>> {
    return {
      message: 'Lấy danh sách môn học thành công',
      data: await this.academicDataService.listSubjects(includeInactive === 'true', search, Number(limit)),
    };
  }

  @Get('subjects/import-template')

  async subjectImportTemplate(): Promise<StreamableFile> {
    const buffer = await this.academicDataService.createSubjectImportTemplate();
    return new StreamableFile(buffer, {
      type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      disposition: 'attachment; filename="mau-import-mon-hoc.xlsx"',
    });
  }

  @Post('subjects/import')

  @UseInterceptors(FileInterceptor('file', { limits: { fileSize: 10 * 1024 * 1024 } }))
  @ApiConsumes('multipart/form-data')
  @ApiBody({
    schema: {
      type: 'object',
      required: ['file'],
      properties: { file: { type: 'string', format: 'binary' } },
    },
  })
  async importSubjects(
    @UploadedFile() file: Express.Multer.File | undefined,
    @CurrentUser('id') userId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Hoàn tất import danh sách môn học',
      data: await this.academicDataService.importSubjects(file, userId),
    };
  }

  @Post('subjects')

  async createSubject(@Body() dto: CreateSubjectDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Tạo môn học thành công', data: await this.academicDataService.createSubject(dto) };
  }

  @Patch('subjects/:id')

  async updateSubject(@Param('id') id: string, @Body() dto: UpdateSubjectDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Cập nhật môn học thành công', data: await this.academicDataService.updateSubject(id, dto) };
  }

  @Delete('subjects/:id')

  async deleteSubject(@Param('id') id: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Xóa mềm môn học thành công', data: await this.academicDataService.deleteSubject(id) };
  }

  @Get('grade-components')
  async gradeComponents(@Query('subjectId') subjectId?: string, @Query('includeInactive') includeInactive?: string): Promise<ApplicationResponse<unknown[]>> {
    return { message: 'Lấy cấu hình thành phần điểm thành công', data: await this.academicDataService.listGradeComponents({ subjectId, includeInactive: includeInactive === 'true' }) };
  }

  @Post('grade-components')

  async createGradeComponent(@Body() dto: CreateGradeComponentDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Thêm thành phần điểm thành công', data: await this.academicDataService.createGradeComponent(dto) };
  }

  @Patch('grade-components/:id')

  async updateGradeComponent(@Param('id') id: string, @Body() dto: UpdateGradeComponentDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Cập nhật thành phần điểm thành công', data: await this.academicDataService.updateGradeComponent(id, dto) };
  }

  @Delete('grade-components/:id')

  async deleteGradeComponent(@Param('id') id: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Xóa mềm thành phần điểm thành công', data: await this.academicDataService.deleteGradeComponent(id) };
  }

  @Post('grade-components/validate')

  async validateGradeConfiguration(@Body() dto: ValidateGradeConfigurationDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Cấu hình thành phần điểm hợp lệ', data: await this.academicDataService.validateGradeConfiguration(dto.subjectId) };
  }

  @Get('classes')
  async classes(
    @Query('academicYearId') academicYearId?: string,
    @Query('includeInactive') includeInactive?: string,
    @Query('search') search?: string,
    @Query('limit') limit?: string,
  ): Promise<ApplicationResponse<unknown[]>> {
    return {
      message: 'Lấy danh sách lớp học thành công',
      data: await this.academicDataService.listClasses(academicYearId, includeInactive === 'true', search, Number(limit)),
    };
  }

  @Post('classes')

  async createClass(@Body() dto: CreateClassDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Tạo lớp học thành công', data: await this.academicDataService.createClass(dto) };
  }

  @Patch('classes/:id')

  async updateClass(@Param('id') id: string, @Body() dto: UpdateClassDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Cập nhật lớp học thành công', data: await this.academicDataService.updateClass(id, dto) };
  }

  @Delete('classes/:id')

  async deleteClass(@Param('id') id: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Xóa mềm lớp học thành công', data: await this.academicDataService.deleteClass(id) };
  }

  @Get('classes/:id/roster')

  async classRoster(@Param('id') id: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Láº¥y danh sÃ¡ch phÃ¢n cÃ´ng vÃ  há»c sinh thÃ nh cÃ´ng', data: await this.academicDataService.getClassRoster(id) };
  }

  @Get('classes/:id/available-students')

  async availableStudents(
    @Param('id') id: string,
    @Query('offset') offset?: string,
    @Query('limit') limit?: string,
    @Query('search') search?: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy danh sách học sinh chưa có lớp thành công',
      data: await this.academicDataService.listAvailableStudents(id, {
        offset: Number(offset),
        limit: Number(limit),
        search,
      }),
    };
  }

  @Get('teacher/assigned-classes')

  async teacherAssignedClasses(@CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown[]>> {
    return {
      message: 'Lấy danh sách lớp học được phân công thành công',
      data: await this.academicDataService.listTeacherAssignedClasses(teacherId),
    };
  }

  @Get('teacher/students')

  async teacherManagedStudents(@CurrentUser('id') teacherId: string): Promise<ApplicationResponse<unknown[]>> {
    return {
      message: 'Lấy danh sách học sinh đang quản lý thành công',
      data: await this.academicDataService.listTeacherManagedStudents(teacherId),
    };
  }

  @Get('student/courses')

  async studentCourses(@CurrentUser('id') studentId: string): Promise<ApplicationResponse<unknown[]>> {
    return {
      message: 'Lấy danh sách môn học của sinh viên thành công',
      data: await this.academicDataService.listStudentCourses(studentId),
    };
  }

  @Get('teacher/assigned-classes/:id')

  async teacherAssignedClass(
    @Param('id') classId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy chi tiết lớp học được phân công thành công',
      data: await this.academicDataService.getTeacherAssignedClass(teacherId, classId),
    };
  }

  @Get('teacher/assigned-classes/:id/topics')

  async classTopics(
    @Param('id') classId: string,
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown[]>> {
    return {
      message: 'Lấy danh sách chủ đề lớp học thành công',
      data: await this.academicDataService.listClassTopics(teacherId, classId),
    };
  }

  @Post('teacher/assigned-classes/:id/topics')

  async createClassTopic(
    @Param('id') classId: string,
    @Body() dto: CreateClassTopicDto,
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Tạo chủ đề lớp học thành công',
      data: await this.academicDataService.createClassTopic(teacherId, classId, dto),
    };
  }

  @Patch('teacher/class-topics/:id')

  async updateClassTopic(
    @Param('id') topicId: string,
    @Body() dto: UpdateClassTopicDto,
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Cập nhật chủ đề lớp học thành công',
      data: await this.academicDataService.updateClassTopic(teacherId, topicId, dto),
    };
  }

  @Delete('teacher/class-topics/:id')

  async deleteClassTopic(
    @Param('id') topicId: string,
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Xóa chủ đề lớp học thành công',
      data: await this.academicDataService.deleteClassTopic(teacherId, topicId),
    };
  }

  @Post('teacher/class-topics/:id/materials/upload-url')

  async createMaterialUpload(
    @Param('id') topicId: string,
    @Body() dto: CreateMaterialUploadDto,
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Tạo URL tải tài liệu lên S3 thành công',
      data: await this.academicDataService.createMaterialUpload(teacherId, topicId, dto),
    };
  }

  @Get('teacher/material-library')

  async materialLibrary(
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown[]>> {
    return {
      message: 'Lấy thư viện tài liệu thành công',
      data: await this.academicDataService.listMaterialLibrary(teacherId),
    };
  }

  @Post('teacher/material-library/upload-url')

  async createLibraryMaterialUpload(
    @Body() dto: CreateMaterialUploadDto,
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Tạo URL tải tài liệu vào thư viện thành công',
      data: await this.academicDataService.createLibraryMaterialUpload(teacherId, dto),
    };
  }

  @Post('teacher/material-library/assign')

  async bulkAssignMaterials(
    @Body() dto: BulkAssignMaterialsDto,
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Gán tài liệu vào lớp học thành công',
      data: await this.academicDataService.bulkAssignMaterials(teacherId, dto),
    };
  }

  @Delete('teacher/class-topics/:topicId/materials/:materialId')

  async removeMaterialFromTopic(
    @Param('topicId') topicId: string,
    @Param('materialId') materialId: string,
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã gỡ tài liệu khỏi chủ đề',
      data: await this.academicDataService.removeMaterialFromTopic(teacherId, topicId, materialId),
    };
  }

  @Post('teacher/materials/:id/confirm')

  async confirmMaterialUpload(
    @Param('id') materialId: string,
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Xác nhận tài liệu đã tải lên thành công',
      data: await this.academicDataService.confirmMaterialUpload(teacherId, materialId),
    };
  }

  @Get('teacher/materials/:id/download-url')

  async materialDownloadUrl(
    @Param('id') materialId: string,
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Tạo đường dẫn tải tài liệu thành công',
      data: await this.academicDataService.getMaterialDownloadUrl(teacherId, materialId),
    };
  }

  @Get('student/courses/:classId/:subjectId')

  async studentCourse(
    @Param('classId') classId: string,
    @Param('subjectId') subjectId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy chi tiết môn học của sinh viên thành công',
      data: await this.academicDataService.getStudentCourse(studentId, classId, subjectId),
    };
  }

  @Get('student/materials/:id/download-url')

  async studentMaterialDownloadUrl(
    @Param('id') materialId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Tạo đường dẫn tải tài liệu thành công',
      data: await this.academicDataService.getStudentMaterialDownloadUrl(studentId, materialId),
    };
  }

  @Get('student/materials/:id/preview-url')

  async studentMaterialPreviewUrl(
    @Param('id') materialId: string,
    @CurrentUser('id') studentId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Tạo đường dẫn xem trước tài liệu thành công',
      data: await this.academicDataService.getStudentMaterialPreviewUrl(studentId, materialId),
    };
  }

  @Get('teacher/materials/:id/preview-url')

  async materialPreviewUrl(
    @Param('id') materialId: string,
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Tạo đường dẫn xem trước tài liệu thành công',
      data: await this.academicDataService.getMaterialPreviewUrl(teacherId, materialId),
    };
  }

  @Delete('teacher/materials/:id')

  async deleteMaterial(
    @Param('id') materialId: string,
    @CurrentUser() teacherId: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Xóa tài liệu thành công',
      data: await this.academicDataService.deleteLearningMaterial(teacherId, materialId),
    };
  }

  @Get('teacher/assigned-classes/:id/roster')

  async teacherAssignedClassRoster(
    @Param('id') classId: string,
    @CurrentUser('id') teacherId: string,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Lấy danh sách học viên của lớp được phân công thành công',
      data: await this.academicDataService.getTeacherClassRoster(teacherId, classId),
    };
  }

  @Post('classes/:id/teachers')

  async assignTeacher(@Param('id') id: string, @Body() dto: AssignClassMemberDto, @CurrentUser('role') role: UserRole): Promise<ApplicationResponse<unknown>> {
    this.requireAdmin(role);
    return { message: 'Phân công giáo viên chủ nhiệm thành công', data: await this.academicDataService.assignTeacher(id, dto) };
  }

  @Delete('classes/:id/teachers/:teacherId')

  async removeTeacher(@Param('id') id: string, @Param('teacherId') teacherId: string, @CurrentUser('role') role: UserRole): Promise<ApplicationResponse<unknown>> {
    this.requireAdmin(role);
    return { message: 'Hủy phân công giáo viên chủ nhiệm thành công', data: await this.academicDataService.removeTeacher(id, teacherId) };
  }

  @Post('classes/:id/students')

  async assignStudent(@Param('id') id: string, @Body() dto: AssignClassMemberDto, @CurrentUser('role') role: UserRole, @CurrentUser('id') actorId: string): Promise<ApplicationResponse<unknown>> {
    this.requireAdmin(role);
    return { message: 'Gán học sinh vào lớp thành công', data: await this.academicDataService.assignStudent(id, dto, actorId) };
  }

  @Delete('classes/:id/students/:studentId')

  async removeStudent(@Param('id') id: string, @Param('studentId') studentId: string, @CurrentUser('role') role: UserRole, @CurrentUser('id') actorId: string): Promise<ApplicationResponse<unknown>> {
    this.requireAdmin(role);
    return { message: 'Xóa học sinh khỏi lớp thành công', data: await this.academicDataService.removeStudent(id, studentId, actorId) };
  }

  @Get('subject-teacher-assignments')

  async subjectTeacherAssignments(
    @Query('classId') classId?: string,
    @Query('subjectId') subjectId?: string,
    @Query('teacherId') teacherId?: string,
    @Query('search') search?: string,
  ): Promise<ApplicationResponse<unknown[]>> {
    return {
      message: 'Lấy danh sách phân công bộ môn thành công',
      data: await this.academicDataService.listSubjectTeacherAssignments({ classId, subjectId, teacherId, search }),
    };
  }

  @Post('subject-teacher-assignments')

  async createSubjectTeacherAssignment(@Body() dto: CreateSubjectTeacherAssignmentDto): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Tạo phân công bộ môn thành công',
      data: await this.academicDataService.createSubjectTeacherAssignment(dto),
    };
  }

  @Patch('subject-teacher-assignments/:id')

  async updateSubjectTeacherAssignment(
    @Param('id') id: string,
    @Body() dto: UpdateSubjectTeacherAssignmentDto,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Cập nhật phân công bộ môn thành công',
      data: await this.academicDataService.updateSubjectTeacherAssignment(id, dto),
    };
  }

  @Delete('subject-teacher-assignments/:id')

  async deleteSubjectTeacherAssignment(@Param('id') id: string): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Xóa phân công bộ môn thành công',
      data: await this.academicDataService.deleteSubjectTeacherAssignment(id),
    };
  }

  @Get('topics')
  async topics(@Query('subjectId') subjectId?: string): Promise<ApplicationResponse<unknown[]>> {
    return { message: 'Lấy danh sách chủ đề thành công', data: await this.academicDataService.listTopics(subjectId) };
  }

  @Post('topics')

  async createTopic(@Body() dto: CreateTopicDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Tạo chủ đề thành công', data: await this.academicDataService.createTopic(dto) };
  }
}

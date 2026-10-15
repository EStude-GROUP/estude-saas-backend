import {
  Body,
  Controller,
  Delete,
  Get,
  NotFoundException,
  Param,
  Patch,
  Post,
  Query,
  StreamableFile,
  UploadedFile,
  UseInterceptors,
} from '@nestjs/common';
import { FileInterceptor } from '@nestjs/platform-express';
import {
  ApiBadRequestResponse,
  ApiBearerAuth,
  ApiBody,
  ApiConsumes,
  ApiConflictResponse,
  ApiCreatedResponse,
  ApiForbiddenResponse,
  ApiNotFoundResponse,
  ApiOkResponse,
  ApiOperation,
  ApiTags,
} from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { UserRole } from '../../../common/enums/user-role.enum';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { ParseObjectIdPipe } from '../../../common/pipes/parse-object-id.pipe';
import { UserResponseDto } from '../../auth/application/dto/user-response.dto';
import { CreateUserDto } from '../application/dto/create-user.dto';
import {
  DefaultPasswordSettingsResponseDto,
  UpdateDefaultPasswordSettingsDto,
} from '../application/dto/default-password-settings.dto';
import { ImportTemplateQueryDto } from '../application/dto/import-template-query.dto';
import { ImportUsersResponseDto } from '../application/dto/import-users-response.dto';
import { ImportUsersDto } from '../application/dto/import-users.dto';
import { ListUsersQueryDto } from '../application/dto/list-users-query.dto';
import { UpdateUserRoleDto } from '../application/dto/update-user-role.dto';
import { UpdateUserStatusDto } from '../application/dto/update-user-status.dto';
import { UpdateUserDto } from '../application/dto/update-user.dto';
import { UsersPageResponseDto } from '../application/dto/users-page-response.dto';
import { ListParentStudentLinksQueryDto } from '../application/dto/list-parent-student-links-query.dto';
import { ParentStudentLinksPageResponseDto } from '../application/dto/parent-student-links-page-response.dto';
import { CreateParentStudentLinksDto, ParentRelationshipTypeDto } from '../application/dto/create-parent-student-links.dto';
import { UpdateParentLinkSettingsDto } from '../application/dto/update-parent-link-settings.dto';
import { UpdateParentStudentLinkDto } from '../application/dto/update-parent-student-link.dto';
import { UsersService } from '../application/services/users.service';
import { StudentOverviewService } from '../application/services/student-overview.service';
import { PermissionsService } from '../../permissions/permissions.service';

@ApiTags('Users')
@ApiBearerAuth('access-token')

@Controller('users')
export class UsersController {
  constructor(
    private readonly usersService: UsersService,
    private readonly studentOverviewService: StudentOverviewService,
    private readonly permissionsService: PermissionsService,
  ) {}

  @Post('import')
  @UseInterceptors(FileInterceptor('file', { limits: { fileSize: 10 * 1024 * 1024 } }))
  @ApiOperation({ summary: 'Import danh sách giáo viên hoặc sinh viên từ tệp Excel' })
  @ApiConsumes('multipart/form-data')
  @ApiBody({
    schema: {
      type: 'object',
      required: ['file', 'role'],
      properties: {
        file: { type: 'string', format: 'binary' },
        role: { type: 'string', enum: [UserRole.TEACHER, UserRole.STUDENT] },
      },
    },
  })
  @ApiCreatedResponse({ type: ImportUsersResponseDto })
  @ApiBadRequestResponse({ description: 'Tệp Excel hoặc dữ liệu import không hợp lệ' })
  async importUsers(
    @CurrentUser() actor: AuthenticatedUser,
    @UploadedFile() file: Express.Multer.File | undefined,
    @Body() dto: ImportUsersDto,
  ): Promise<ApplicationResponse<ImportUsersResponseDto>> {
    await this.permissionsService.assertCanCreateRole(dto.role, actor);
    return {
      message: 'Hoàn tất import danh sách tài khoản',
      data: await this.usersService.importUsers(file, dto, actor),
    };
  }

  @Get('default-password-settings')
  @ApiOperation({ summary: 'Lấy trạng thái cấu hình mật khẩu mặc định theo vai trò' })
  @ApiOkResponse({ type: DefaultPasswordSettingsResponseDto })
  async getDefaultPasswordSettings(): Promise<
    ApplicationResponse<DefaultPasswordSettingsResponseDto>
  > {
    return {
      message: 'Lấy cấu hình mật khẩu mặc định thành công',
      data: await this.usersService.getDefaultPasswordSettings(),
    };
  }

  @Patch('default-password-settings')
  @ApiOperation({ summary: 'Cập nhật mật khẩu mặc định theo vai trò' })
  @ApiOkResponse({ type: DefaultPasswordSettingsResponseDto })
  async updateDefaultPasswordSettings(
    @CurrentUser('id') adminId: string,
    @Body() dto: UpdateDefaultPasswordSettingsDto,
  ): Promise<ApplicationResponse<DefaultPasswordSettingsResponseDto>> {
    return {
      message: 'Cập nhật mật khẩu mặc định thành công',
      data: await this.usersService.updateDefaultPasswordSettings(dto, adminId),
    };
  }

  @Post()
  @ApiOperation({ summary: 'ADMIN tạo tài khoản TEACHER, STUDENT hoặc PARENT' })
  @ApiCreatedResponse({ type: UserResponseDto })
  @ApiConflictResponse({ description: 'Tên tài khoản đã tồn tại' })
  @ApiBadRequestResponse({ description: 'Dữ liệu không hợp lệ' })
  @ApiForbiddenResponse({ description: 'Yêu cầu quyền ADMIN' })
  async create(
    @CurrentUser() actor: AuthenticatedUser,
    @Body() dto: CreateUserDto,
  ): Promise<ApplicationResponse<UserResponseDto>> {
    await this.permissionsService.assertCanCreateRole(dto.role, actor);
    return {
      message: 'Tạo tài khoản thành công',
      data: await this.usersService.create(dto, actor),
    };
  }

  @Get('import-template')
  @ApiOperation({ summary: 'Tải tệp Excel mẫu để import tài khoản' })
  async downloadImportTemplate(@Query() query: ImportTemplateQueryDto): Promise<StreamableFile> {
    const roleName =
      query.role === UserRole.TEACHER
        ? 'giao-vien'
        : query.role === UserRole.PARENT
          ? 'phu-huynh'
          : 'sinh-vien';
    const buffer = await this.usersService.createImportTemplate(query.role);
    return new StreamableFile(buffer, {
      type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      disposition: `attachment; filename="mau-${roleName}.xlsx"`,
    });
  }

  @Get('export')
  @ApiOperation({ summary: 'Export danh sách tài khoản đã lọc ra Excel' })
  async exportUsers(@Query() query: ListUsersQueryDto): Promise<StreamableFile> {
    const buffer = await this.usersService.exportUsers(query);
    return new StreamableFile(buffer, {
      type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      disposition: 'attachment; filename="danh-sach-tai-khoan.xlsx"',
    });
  }

  @Get()
  @ApiOperation({ summary: 'Danh sách người dùng có phân trang, tìm kiếm và bộ lọc' })
  @ApiOkResponse({ type: UsersPageResponseDto })
  @ApiForbiddenResponse({ description: 'Yêu cầu quyền ADMIN' })
  async findAll(
    @Query() query: ListUsersQueryDto,
  ): Promise<ApplicationResponse<UsersPageResponseDto>> {
    return {
      message: 'Lấy danh sách người dùng thành công',
      data: await this.usersService.findAll(query),
    };
  }

  @Get('me/student-overview')

  @ApiOperation({ summary: 'Kết quả học tập của sinh viên đang đăng nhập' })
  async getMyStudentOverview(@CurrentUser() actor: AuthenticatedUser) {
    const student = await this.usersService.findOne(actor.id);
    return {
      message: 'Lấy kết quả học tập của sinh viên thành công',
      data: {
        student,
        ...(await this.studentOverviewService.getOverview(actor.id, true, actor)),
      },
    };
  }

  @Get('me/children')

  @ApiOperation({ summary: 'Danh sách học sinh liên kết với phụ huynh đang đăng nhập' })
  async getMyChildren(
    @CurrentUser('id') parentId: string,
  ): Promise<ApplicationResponse<UserResponseDto[]>> {
    return {
      message: 'Lấy danh sách học sinh liên kết thành công',
      data: await this.usersService.getChildrenForParent(parentId),
    };
  }

  @Get('parent-student-links')
  @ApiOperation({ summary: 'Danh sách liên kết phụ huynh – học sinh' })
  @ApiOkResponse({ type: ParentStudentLinksPageResponseDto })
  async listParentStudentLinks(
    @Query() query: ListParentStudentLinksQueryDto,
  ): Promise<ApplicationResponse<ParentStudentLinksPageResponseDto>> {
    return {
      message: 'Lấy danh sách liên kết phụ huynh – học sinh thành công',
      data: await this.usersService.listParentStudentLinks(query),
    };
  }

  @Post('parent-student-links')
  @ApiOperation({ summary: 'ADMIN tạo nhiều liên kết phụ huynh – học sinh' })
  async createParentStudentLinks(
    @Body() dto: CreateParentStudentLinksDto,
    @CurrentUser() actor: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return {
      message: 'Đã xử lý yêu cầu liên kết phụ huynh – học sinh',
      data: await this.usersService.createParentStudentLinks(dto, actor),
    };
  }

  @Get('parent-link-settings')
  @ApiOperation({ summary: 'Lấy cấu hình duyệt liên kết phụ huynh' })
  async getParentLinkSettings(): Promise<ApplicationResponse<unknown>> {
    return { message: 'Lấy cấu hình liên kết phụ huynh thành công', data: await this.usersService.getParentLinkSettings() };
  }

  @Patch('parent-link-settings')
  @ApiOperation({ summary: 'Cập nhật cấu hình duyệt liên kết phụ huynh' })
  async updateParentLinkSettings(
    @Body() dto: UpdateParentLinkSettingsDto,
    @CurrentUser() actor: AuthenticatedUser,
  ): Promise<ApplicationResponse<unknown>> {
    return { message: 'Đã cập nhật cấu hình liên kết phụ huynh', data: await this.usersService.updateParentLinkSettings(dto, actor) };
  }

  @Get(':parentId/children')
  @ApiOperation({ summary: 'ADMIN xem danh sách học sinh liên kết với phụ huynh' })
  async getParentChildren(
    @Param('parentId', ParseObjectIdPipe) parentId: string,
  ): Promise<ApplicationResponse<UserResponseDto[]>> {
    return {
      message: 'Lấy danh sách học sinh liên kết thành công',
      data: await this.usersService.getChildrenForParent(parentId),
    };
  }

  @Post(':parentId/children/:studentId')
  @ApiOperation({ summary: 'ADMIN liên kết phụ huynh với học sinh' })
  async linkParentToStudent(
    @Param('parentId', ParseObjectIdPipe) parentId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @CurrentUser() actor: AuthenticatedUser,
  ): Promise<ApplicationResponse<UserResponseDto[]>> {
    await this.usersService.createParentStudentLinks(
      { parentId, studentIds: [studentId], relationshipType: ParentRelationshipTypeDto.GUARDIAN },
      actor,
    );
    return {
      message: 'Liên kết phụ huynh với học sinh thành công',
      data: await this.usersService.getChildrenForParent(parentId),
    };
  }

  @Patch(':parentId/children/:studentId/approve')
  @ApiOperation({ summary: 'ADMIN duyệt liên kết phụ huynh – học sinh' })
  async approveParentStudentLink(
    @Param('parentId', ParseObjectIdPipe) parentId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @CurrentUser() actor: AuthenticatedUser,
  ): Promise<ApplicationResponse<Record<string, never>>> {
    await this.usersService.approveParentStudentLink(parentId, studentId, actor);
    return { message: 'Đã duyệt liên kết phụ huynh – học sinh', data: {} };
  }

  @Patch(':parentId/children/:studentId')
  @ApiOperation({ summary: 'ADMIN chỉnh sửa thông tin liên kết phụ huynh – học sinh' })
  async updateParentStudentLink(
    @Param('parentId', ParseObjectIdPipe) parentId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @Body() dto: UpdateParentStudentLinkDto,
    @CurrentUser() actor: AuthenticatedUser,
  ): Promise<ApplicationResponse<Record<string, never>>> {
    await this.usersService.updateParentStudentLink(parentId, studentId, dto, actor);
    return { message: 'Đã cập nhật thông tin liên kết', data: {} };
  }

  @Patch(':parentId/children/:studentId/reject')
  @ApiOperation({ summary: 'ADMIN từ chối liên kết phụ huynh – học sinh' })
  async rejectParentStudentLink(
    @Param('parentId', ParseObjectIdPipe) parentId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @CurrentUser() actor: AuthenticatedUser,
  ): Promise<ApplicationResponse<Record<string, never>>> {
    await this.usersService.rejectParentStudentLink(parentId, studentId, actor);
    return { message: 'Đã từ chối liên kết phụ huynh – học sinh', data: {} };
  }

  @Delete(':parentId/children/:studentId')
  @ApiOperation({ summary: 'ADMIN hủy liên kết phụ huynh với học sinh' })
  async unlinkParentFromStudent(
    @Param('parentId', ParseObjectIdPipe) parentId: string,
    @Param('studentId', ParseObjectIdPipe) studentId: string,
    @CurrentUser() actor: AuthenticatedUser,
  ): Promise<ApplicationResponse<Record<string, never>>> {
    await this.usersService.unlinkParentFromStudent(parentId, studentId, actor);
    return { message: 'Hủy liên kết phụ huynh với học sinh thành công', data: {} };
  }

  @Get(':id/student-overview')

  @ApiOperation({ summary: 'Tổng quan học tập chi tiết của học sinh' })
  @ApiNotFoundResponse({ description: 'Không tìm thấy học sinh' })
  async getStudentOverview(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', ParseObjectIdPipe) id: string,
  ) {
    const student = await this.usersService.findOne(id);
    if (student.role !== UserRole.STUDENT) {
      throw new NotFoundException('Không tìm thấy học sinh');
    }
    if (!actor.permissions?.includes('student_reports.view_all')) {
      await this.studentOverviewService.assertTeacherCanViewStudent(actor.id, id);
    }
    const visibleStudent = !actor.permissions?.includes('student_reports.view_all')
      ? UserResponseDto.forTeacherStudentView(student)
      : student;
    return {
      message: 'Lấy thông tin học tập của học sinh thành công',
      data: {
        student: visibleStudent,
        ...(await this.studentOverviewService.getOverview(id, false, actor)),
      },
    };
  }

  @Get(':id')
  @ApiOperation({ summary: 'Xem chi tiết người dùng' })
  @ApiOkResponse({ type: UserResponseDto })
  @ApiNotFoundResponse({ description: 'Không tìm thấy người dùng' })
  async findOne(
    @Param('id', ParseObjectIdPipe) id: string,
  ): Promise<ApplicationResponse<UserResponseDto>> {
    return {
      message: 'Lấy thông tin người dùng thành công',
      data: await this.usersService.findOne(id),
    };
  }

  @Patch(':id')
  @ApiOperation({ summary: 'Cập nhật thông tin cơ bản của người dùng' })
  @ApiOkResponse({ type: UserResponseDto })
  @ApiConflictResponse({ description: 'Tên tài khoản đã tồn tại' })
  async update(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', ParseObjectIdPipe) id: string,
    @Body() dto: UpdateUserDto,
  ): Promise<ApplicationResponse<UserResponseDto>> {
    return {
      message: 'Cập nhật người dùng thành công',
      data: await this.usersService.update(id, dto, actor),
    };
  }

  @Patch(':id/status')
  @ApiOperation({ summary: 'Khóa, mở khóa hoặc vô hiệu hóa tài khoản' })
  @ApiOkResponse({ type: UserResponseDto })
  async updateStatus(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', ParseObjectIdPipe) id: string,
    @Body() dto: UpdateUserStatusDto,
  ): Promise<ApplicationResponse<UserResponseDto>> {
    return {
      message: 'Cập nhật trạng thái tài khoản thành công',
      data: await this.usersService.updateStatus(actor, id, dto.status),
    };
  }

  @Patch(':id/role')
  @ApiOperation({ summary: 'Thay đổi vai trò người dùng' })
  @ApiOkResponse({ type: UserResponseDto })
  @ApiBadRequestResponse({ description: 'ADMIN không thể tự hạ quyền' })
  async updateRole(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id', ParseObjectIdPipe) id: string,
    @Body() dto: UpdateUserRoleDto,
  ): Promise<ApplicationResponse<UserResponseDto>> {
    return {
      message: 'Cập nhật vai trò thành công',
      data: await this.usersService.updateRole(actor, id, dto.role),
    };
  }
}

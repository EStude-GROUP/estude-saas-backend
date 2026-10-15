import { Body, Controller, Delete, Get, Param, Patch, Post, Query } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../common/decorators/current-user.decorator';
import { AuthenticatedUser } from '../../common/interfaces/authenticated-user.interface';
import { ParseObjectIdPipe } from '../../common/pipes/parse-object-id.pipe';
import { ACTION_LABELS, FEATURES } from './permission-catalog';
import { AssignPermissionGroupsDto, RevisionDto, SavePermissionGroupDto } from './permissions.dto';
import { PermissionsService } from './permissions.service';

@ApiTags('Permissions')
@ApiBearerAuth('access-token')
@Controller('permissions')
export class PermissionsController {
  constructor(private readonly service: PermissionsService) {}

  @Get('me')
  async me(@CurrentUser() user: AuthenticatedUser) {
    return { message: 'Quyền truy cập hiện tại', data: await this.service.effective(user) };
  }
  @Get('catalog')
  catalog() {
    return {
      message: 'Danh mục quyền theo module',
      data: {
        features: FEATURES.map(([key, name, category, actions]) => ({
          key,
          name,
          category,
          actions,
        })),
        actions: ACTION_LABELS,
      },
    };
  }
  @Get('policy')
  async policy() {
    return { message: 'Cấu hình phân quyền', data: await this.service.snapshot() };
  }
  @Get('users')
  async users(@Query('search') search?: string) {
    return { message: 'Tài khoản', data: await this.service.users(search) };
  }
  @Post('groups')
  async saveGroup(@Body() dto: SavePermissionGroupDto, @CurrentUser() actor: AuthenticatedUser) {
    return { message: 'Đã lưu nhóm quyền', data: await this.service.saveGroup(dto, actor) };
  }
  @Delete('groups/:id')
  async removeGroup(
    @Param('id') id: string,
    @Body() dto: RevisionDto,
    @CurrentUser() actor: AuthenticatedUser,
  ) {
    return {
      message: 'Đã xóa nhóm quyền',
      data: await this.service.removeGroup(id, dto.revision, actor),
    };
  }
  @Patch('users/:id')
  async assign(
    @Param('id', ParseObjectIdPipe) id: string,
    @Body() dto: AssignPermissionGroupsDto,
    @CurrentUser() actor: AuthenticatedUser,
  ) {
    return {
      message: 'Đã cập nhật nhóm quyền của tài khoản',
      data: await this.service.assign(id, dto, actor),
    };
  }
}

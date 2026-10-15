import { CanActivate, ExecutionContext, ForbiddenException, Injectable } from '@nestjs/common';
import { Reflector } from '@nestjs/core';
import { IS_PUBLIC_KEY } from '../decorators/public.decorator';
import { RequestWithUser } from '../interfaces/request-with-user.interface';
import { ENDPOINT_PERMISSIONS } from '../../modules/permissions/permission-catalog';
import { PermissionsService } from '../../modules/permissions/permissions.service';

@Injectable()
export class PermissionsGuard implements CanActivate {
  constructor(
    private readonly reflector: Reflector,
    private readonly service: PermissionsService,
  ) {}

  async canActivate(context: ExecutionContext): Promise<boolean> {
    if (
      this.reflector.getAllAndOverride<boolean>(IS_PUBLIC_KEY, [
        context.getHandler(),
        context.getClass(),
      ])
    )
      return true;
    const request = context.switchToHttp().getRequest<RequestWithUser>();
    if (!request.user) throw new ForbiddenException('Yêu cầu đăng nhập');
    const controller = context.getClass().name;
    // Authenticated self-service endpoints remain available even when all business grants are removed.
    if (controller === 'AuthController') return true;
    const required = ENDPOINT_PERMISSIONS[controller]?.[context.getHandler().name];
    if (!required) throw new ForbiddenException('Chức năng chưa được khai báo quyền truy cập');
    const { permissions } = await this.service.effective(request.user);
    request.user.permissions = permissions;
    if (required.length && !required.some((key) => permissions.includes(key)))
      throw new ForbiddenException('Bạn chưa được cấp quyền thực hiện thao tác này');
    // Account editors must not take over or disable a permission manager.
    if (
      controller === 'UsersController' &&
      ['update', 'updateStatus'].includes(context.getHandler().name) &&
      !permissions.includes('authorization.manage')
    ) {
      const targetId = request.params.id;
      if (typeof targetId === 'string') {
        await this.service.assertCanEditAccount(targetId);
      }
    }
    return true;
  }
}

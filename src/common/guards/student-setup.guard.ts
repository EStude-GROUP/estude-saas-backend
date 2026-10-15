import { CanActivate, ExecutionContext, ForbiddenException, Injectable } from '@nestjs/common';
import { Reflector } from '@nestjs/core';
import { IS_PUBLIC_KEY } from '../decorators/public.decorator';
import { RequestWithUser } from '../interfaces/request-with-user.interface';

@Injectable()
export class StudentSetupGuard implements CanActivate {
  constructor(private readonly reflector: Reflector) {}

  canActivate(context: ExecutionContext): boolean {
    if (
      this.reflector.getAllAndOverride<boolean>(IS_PUBLIC_KEY, [
        context.getHandler(),
        context.getClass(),
      ])
    )
      return true;
    const user = context.switchToHttp().getRequest<RequestWithUser>().user;
    if (!user?.requiresFirstLoginSetup) return true;
    const allowed = [
      'me',
      'logout',
      'logoutAll',
      'sessions',
      'revokeSession',
      'requestFirstLoginOtp',
      'completeFirstLogin',
    ];
    if (context.getClass().name === 'AuthController' && allowed.includes(context.getHandler().name))
      return true;
    throw new ForbiddenException(
      'Vui lòng đổi mật khẩu mặc định và xác thực email trước khi sử dụng EStude.',
    );
  }
}

import { ExecutionContext } from '@nestjs/common';
import { Reflector } from '@nestjs/core';
import { StudentSetupGuard } from './student-setup.guard';

function context(controller: string, handler: string, required = true): ExecutionContext {
  return {
    getClass: () => ({ name: controller }),
    getHandler: () => ({ name: handler }),
    switchToHttp: () => ({ getRequest: () => ({ user: { requiresFirstLoginSetup: required } }) }),
  } as unknown as ExecutionContext;
}
describe('StudentSetupGuard', () => {
  const guard = new StudentSetupGuard({ getAllAndOverride: () => false } as unknown as Reflector);
  it.each([
    'me',
    'logout',
    'logoutAll',
    'sessions',
    'revokeSession',
    'requestFirstLoginOtp',
    'completeFirstLogin',
  ])('allows required self-service %s', (handler) => {
    expect(guard.canActivate(context('AuthController', handler))).toBe(true);
  });
  it.each([
    ['AuthController', 'updateProfile'],
    ['AuthController', 'changePassword'],
    ['AcademicDataController', 'studentCourses'],
    ['PermissionsController', 'me'],
  ])('blocks bypass through %s.%s', (controller, handler) => {
    expect(() => guard.canActivate(context(controller, handler))).toThrow('đổi mật khẩu mặc định');
  });
  it('allows normal configured accounts and public recovery', () => {
    expect(guard.canActivate(context('AcademicDataController', 'studentCourses', false))).toBe(
      true,
    );
    const publicGuard = new StudentSetupGuard({
      getAllAndOverride: () => true,
    } as unknown as Reflector);
    expect(publicGuard.canActivate(context('AuthController', 'requestPasswordReset'))).toBe(true);
  });
});

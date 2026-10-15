import {
  Body,
  Controller,
  Delete,
  ForbiddenException,
  Get,
  Header,
  HttpCode,
  HttpStatus,
  Param,
  ParseEnumPipe,
  Patch,
  Post,
  Req,
  Res,
  StreamableFile,
  UnauthorizedException,
  UploadedFile,
  UseInterceptors,
} from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { FileInterceptor } from '@nestjs/platform-express';
import {
  ApiBadRequestResponse,
  ApiBearerAuth,
  ApiBody,
  ApiConsumes,
  ApiForbiddenResponse,
  ApiOkResponse,
  ApiOperation,
  ApiTags,
  ApiUnauthorizedResponse,
} from '@nestjs/swagger';
import { Throttle } from '@nestjs/throttler';
import { Request, Response } from 'express';
import {
  REFRESH_COOKIE_NAMES,
  REFRESH_COOKIE_PATH,
} from '../../../common/constants/security.constants';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { Public } from '../../../common/decorators/public.decorator';
import { AUTH_PORTAL_ROLES, AuthPortal } from '../../../common/enums/auth-portal.enum';
import { UserRole } from '../../../common/enums/user-role.enum';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import { ParseObjectIdPipe } from '../../../common/pipes/parse-object-id.pipe';
import { ChangePasswordDto } from '../application/dto/change-password.dto';
import { LoginDto } from '../application/dto/login.dto';
import { SessionResponseDto } from '../application/dto/session-response.dto';
import { AccessTokenResponseDto, LoginResponseDto } from '../application/dto/token-response.dto';
import { UpdateProfileDto } from '../application/dto/update-profile.dto';
import { UserResponseDto } from '../application/dto/user-response.dto';
import { AuthService, ClientContext } from '../application/services/auth.service';
import { AccountRecoveryService } from '../application/services/account-recovery.service';
import {
  CompleteFirstLoginDto,
  ConfirmPasswordResetDto,
  RequestFirstLoginOtpDto,
  RequestPasswordResetDto,
} from '../application/dto/account-recovery.dto';

@ApiTags('Authentication')
@Controller('auth')
export class AuthController {
  constructor(
    private readonly authService: AuthService,
    private readonly configService: ConfigService,
    private readonly recovery: AccountRecoveryService,
  ) {}

  @Public()
  @Post(':portal/password-reset/request')
  @HttpCode(HttpStatus.OK)
  @Throttle({ default: { limit: 5, ttl: 60_000 } })
  async requestPasswordReset(
    @Param('portal', new ParseEnumPipe(AuthPortal)) portal: AuthPortal,
    @Body() dto: RequestPasswordResetDto,
  ) {
    return {
      message: 'Nếu tài khoản có email khôi phục, mã xác thực sẽ được gửi đến email đó.',
      data: await this.recovery.requestPasswordReset(portal, dto.accountName),
    };
  }

  @Public()
  @Post(':portal/password-reset/confirm')
  @HttpCode(HttpStatus.OK)
  @Throttle({ default: { limit: 10, ttl: 60_000 } })
  async resetPassword(
    @Param('portal', new ParseEnumPipe(AuthPortal)) portal: AuthPortal,
    @Body() dto: ConfirmPasswordResetDto,
    @Res({ passthrough: true }) response: Response,
  ) {
    await this.recovery.resetPassword(portal, dto);
    this.clearRefreshCookie(response, portal);
    return { message: 'Đã đặt lại mật khẩu. Vui lòng đăng nhập bằng mật khẩu mới.', data: {} };
  }

  @Post('student/first-login/request-otp')
  @HttpCode(HttpStatus.OK)
  @Throttle({ default: { limit: 5, ttl: 60_000 } })
  async requestFirstLoginOtp(
    @CurrentUser('id') userId: string,
    @Body() dto: RequestFirstLoginOtpDto,
  ) {
    return {
      message: 'Đã gửi mã xác thực đến email khôi phục.',
      data: await this.recovery.requestFirstLoginOtp(userId, dto.email),
    };
  }

  @Post('student/first-login/complete')
  @HttpCode(HttpStatus.OK)
  @Throttle({ default: { limit: 10, ttl: 60_000 } })
  async completeFirstLogin(
    @CurrentUser('id') userId: string,
    @Body() dto: CompleteFirstLoginDto,
    @Res({ passthrough: true }) response: Response,
  ) {
    await this.recovery.completeFirstLogin(userId, dto);
    this.clearRefreshCookie(response, AuthPortal.STUDENT);
    return { message: 'Đã đổi mật khẩu và xác thực email. Vui lòng đăng nhập lại.', data: {} };
  }

  @Public()
  @Post(`${AuthPortal.STUDENT}/register`)
  @Throttle({ default: { limit: 5, ttl: 60_000 } })
  @ApiOperation({ summary: 'Tự đăng ký học sinh đã bị vô hiệu hóa' })
  @ApiForbiddenResponse({ description: 'Tài khoản học sinh do nhà trường cấp' })
  register(): never {
    return this.authService.register();
  }

  @Public()
  @Post(':portal/login')
  @HttpCode(HttpStatus.OK)
  @Throttle({ default: { limit: 5, ttl: 60_000 } })
  @ApiOperation({ summary: 'Đăng nhập' })
  @ApiOkResponse({ type: LoginResponseDto })
  @ApiBadRequestResponse({ description: 'Dữ liệu không hợp lệ' })
  @ApiUnauthorizedResponse({ description: 'Tên tài khoản hoặc mật khẩu không chính xác' })
  async login(
    @Param('portal', new ParseEnumPipe(AuthPortal)) portal: AuthPortal,
    @Body() dto: LoginDto,
    @Req() request: Request,
    @Res({ passthrough: true }) response: Response,
  ): Promise<ApplicationResponse<LoginResponseDto>> {
    const session = await this.authService.login(
      dto,
      AUTH_PORTAL_ROLES[portal],
      this.getClientContext(request),
    );
    this.setRefreshCookie(response, portal, session.refreshToken, session.refreshExpiresAt);
    const data: LoginResponseDto = { accessToken: session.accessToken, user: session.user };
    return { message: 'Đăng nhập thành công', data };
  }

  @Public()
  @Post(':portal/refresh-token')
  @HttpCode(HttpStatus.OK)
  @ApiOperation({ summary: 'Xoay vòng access token và refresh token' })
  @ApiOkResponse({ type: AccessTokenResponseDto })
  @ApiUnauthorizedResponse({ description: 'Refresh token không hợp lệ hoặc đã bị thu hồi' })
  async refresh(
    @Param('portal', new ParseEnumPipe(AuthPortal)) portal: AuthPortal,
    @Req() request: Request,
    @Res({ passthrough: true }) response: Response,
  ): Promise<ApplicationResponse<AccessTokenResponseDto>> {
    const session = await this.authService.refresh(
      this.getRefreshToken(request, portal),
      AUTH_PORTAL_ROLES[portal],
      this.getClientContext(request),
    );
    this.setRefreshCookie(response, portal, session.refreshToken, session.refreshExpiresAt);
    const data: AccessTokenResponseDto = { accessToken: session.accessToken };
    return { message: 'Làm mới token thành công', data };
  }

  @Post(':portal/logout')
  @HttpCode(HttpStatus.OK)
  @ApiBearerAuth('access-token')
  @ApiOperation({ summary: 'Đăng xuất phiên hiện tại' })
  @ApiOkResponse({ description: 'Refresh session hiện tại đã bị thu hồi' })
  @ApiUnauthorizedResponse({ description: 'Phiên đăng nhập không hợp lệ' })
  async logout(
    @Param('portal', new ParseEnumPipe(AuthPortal)) portal: AuthPortal,
    @CurrentUser('id') userId: string,
    @CurrentUser('sessionId') sessionId: string,
    @CurrentUser('role') role: UserRole,
    @Res({ passthrough: true }) response: Response,
  ): Promise<ApplicationResponse<Record<string, never>>> {
    this.assertPortalRole(portal, role);
    await this.authService.logout(userId, sessionId);
    this.clearRefreshCookie(response, portal);
    return { message: 'Đăng xuất thành công', data: {} };
  }

  @Post(':portal/logout-all')
  @HttpCode(HttpStatus.OK)
  @ApiBearerAuth('access-token')
  @ApiOperation({ summary: 'Đăng xuất tất cả thiết bị' })
  @ApiOkResponse({ description: 'Tất cả phiên đăng nhập đã bị thu hồi' })
  async logoutAll(
    @Param('portal', new ParseEnumPipe(AuthPortal)) portal: AuthPortal,
    @CurrentUser('id') userId: string,
    @CurrentUser('role') role: UserRole,
    @Res({ passthrough: true }) response: Response,
  ): Promise<ApplicationResponse<Record<string, never>>> {
    this.assertPortalRole(portal, role);
    await this.authService.logoutAll(userId);
    this.clearRefreshCookie(response, portal);
    return { message: 'Đã đăng xuất khỏi tất cả thiết bị', data: {} };
  }

  @Get('sessions')
  @ApiBearerAuth('access-token')
  @ApiOperation({ summary: 'Liệt kê các phiên đăng nhập đang hoạt động' })
  @ApiOkResponse({ type: SessionResponseDto, isArray: true })
  async sessions(
    @CurrentUser('id') userId: string,
    @CurrentUser('sessionId') sessionId: string,
  ): Promise<ApplicationResponse<SessionResponseDto[]>> {
    return {
      message: 'Lấy danh sách phiên đăng nhập thành công',
      data: await this.authService.listSessions(userId, sessionId),
    };
  }

  @Delete(':portal/sessions/:sessionId')
  @ApiBearerAuth('access-token')
  @ApiOperation({ summary: 'Thu hồi một phiên đăng nhập' })
  @ApiOkResponse({ description: 'Phiên đăng nhập đã bị thu hồi' })
  async revokeSession(
    @Param('portal', new ParseEnumPipe(AuthPortal)) portal: AuthPortal,
    @CurrentUser('id') userId: string,
    @CurrentUser('sessionId') currentSessionId: string,
    @CurrentUser('role') role: UserRole,
    @Param('sessionId') sessionId: string,
    @Res({ passthrough: true }) response: Response,
  ): Promise<ApplicationResponse<Record<string, never>>> {
    this.assertPortalRole(portal, role);
    const revokedCurrentSession = await this.authService.revokeSession(
      userId,
      currentSessionId,
      sessionId,
    );
    if (revokedCurrentSession) {
      this.clearRefreshCookie(response, portal);
    }
    return { message: 'Đã thu hồi phiên đăng nhập', data: {} };
  }

  @Get('me')
  @ApiBearerAuth('access-token')
  @ApiOperation({ summary: 'Lấy thông tin người dùng hiện tại' })
  @ApiOkResponse({ type: UserResponseDto })
  @ApiUnauthorizedResponse({ description: 'Phiên đăng nhập không hợp lệ' })
  async me(@CurrentUser('id') userId: string): Promise<ApplicationResponse<UserResponseDto>> {
    return {
      message: 'Lấy thông tin người dùng thành công',
      data: await this.authService.me(userId),
    };
  }

  @Patch('profile')
  @ApiBearerAuth('access-token')
  @ApiOperation({ summary: 'Cập nhật hồ sơ người dùng hiện tại' })
  @ApiOkResponse({ type: UserResponseDto })
  @ApiBadRequestResponse({ description: 'Thông tin hồ sơ không hợp lệ' })
  async updateProfile(
    @CurrentUser('id') userId: string,
    @Body() dto: UpdateProfileDto,
  ): Promise<ApplicationResponse<UserResponseDto>> {
    return {
      message: 'Cập nhật hồ sơ thành công',
      data: await this.authService.updateProfile(userId, dto),
    };
  }

  @Post('profile/avatar')
  @ApiBearerAuth('access-token')
  @UseInterceptors(FileInterceptor('file', { limits: { fileSize: 2 * 1024 * 1024 } }))
  @ApiConsumes('multipart/form-data')
  @ApiBody({
    schema: {
      type: 'object',
      required: ['file'],
      properties: { file: { type: 'string', format: 'binary' } },
    },
  })
  @ApiOperation({ summary: 'Cập nhật ảnh đại diện của người dùng hiện tại' })
  @ApiOkResponse({ type: UserResponseDto })
  async updateAvatar(
    @CurrentUser('id') userId: string,
    @UploadedFile() file: Express.Multer.File | undefined,
    @Req() request: Request,
  ): Promise<ApplicationResponse<UserResponseDto>> {
    const forwardedProtocol = request.get('x-forwarded-proto')?.split(',')[0]?.trim();
    const protocol = forwardedProtocol || request.protocol;
    const host = request.get('host');
    const publicUrl = `${protocol}://${host}/api/v1/auth/avatars/${userId}?v=${Date.now()}`;
    return {
      message: 'Cập nhật ảnh đại diện thành công',
      data: await this.authService.updateAvatar(userId, file, publicUrl),
    };
  }

  @Delete('profile/avatar')
  @ApiBearerAuth('access-token')
  @ApiOperation({ summary: 'Xóa ảnh đại diện của người dùng hiện tại' })
  @ApiOkResponse({ type: UserResponseDto })
  async removeAvatar(
    @CurrentUser('id') userId: string,
  ): Promise<ApplicationResponse<UserResponseDto>> {
    return {
      message: 'Xóa ảnh đại diện thành công',
      data: await this.authService.removeAvatar(userId),
    };
  }

  @Public()
  @Get('avatars/:userId')
  @Header('Cross-Origin-Resource-Policy', 'cross-origin')
  @Header('Cache-Control', 'public, max-age=31536000, immutable')
  @ApiOperation({ summary: 'Lấy ảnh đại diện của người dùng' })
  async avatar(@Param('userId', ParseObjectIdPipe) userId: string): Promise<StreamableFile> {
    const avatar = await this.authService.getAvatar(userId);
    return new StreamableFile(avatar.buffer, {
      type: avatar.contentType,
      disposition: 'inline',
    });
  }

  @Patch(':portal/change-password')
  @ApiBearerAuth('access-token')
  @ApiOperation({ summary: 'Đổi mật khẩu và thu hồi toàn bộ refresh session' })
  @ApiOkResponse({ description: 'Đổi mật khẩu thành công' })
  @ApiBadRequestResponse({ description: 'Mật khẩu hiện tại hoặc mật khẩu mới không hợp lệ' })
  async changePassword(
    @Param('portal', new ParseEnumPipe(AuthPortal)) portal: AuthPortal,
    @CurrentUser('id') userId: string,
    @CurrentUser('role') role: UserRole,
    @Body() dto: ChangePasswordDto,
    @Res({ passthrough: true }) response: Response,
  ): Promise<ApplicationResponse<Record<string, never>>> {
    this.assertPortalRole(portal, role);
    await this.authService.changePassword(userId, dto);
    this.clearRefreshCookie(response, portal);
    return { message: 'Đổi mật khẩu thành công, vui lòng đăng nhập lại', data: {} };
  }

  private getRefreshToken(request: Request, portal: AuthPortal): string {
    const token = request.cookies?.[REFRESH_COOKIE_NAMES[portal]] as unknown;
    if (!token) {
      throw new UnauthorizedException('Không tìm thấy refresh token trong cookie');
    }
    if (typeof token !== 'string') {
      throw new UnauthorizedException('Refresh token không hợp lệ');
    }
    return token;
  }

  private getClientContext(request: Request): ClientContext {
    return {
      userAgent: request.get('user-agent') ?? null,
      ipAddress: request.ip || request.socket.remoteAddress || null,
    };
  }

  private setRefreshCookie(
    response: Response,
    portal: AuthPortal,
    refreshToken: string,
    expiresAt: Date,
  ): void {
    response.cookie(REFRESH_COOKIE_NAMES[portal], refreshToken, {
      httpOnly: true,
      secure: this.configService.get<boolean>('app.refreshCookieSecure') ?? false,
      sameSite: 'strict',
      path: REFRESH_COOKIE_PATH,
      expires: expiresAt,
      maxAge: Math.max(0, expiresAt.getTime() - Date.now()),
    });
  }

  private clearRefreshCookie(response: Response, portal: AuthPortal): void {
    response.clearCookie(REFRESH_COOKIE_NAMES[portal], {
      httpOnly: true,
      secure: this.configService.get<boolean>('app.refreshCookieSecure') ?? false,
      sameSite: 'strict',
      path: REFRESH_COOKIE_PATH,
    });
  }

  private assertPortalRole(portal: AuthPortal, role: UserRole): void {
    if (AUTH_PORTAL_ROLES[portal] !== role) {
      throw new ForbiddenException('Phiên đăng nhập không thuộc portal này');
    }
  }
}

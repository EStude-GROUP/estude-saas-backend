import {
  BadRequestException,
  ForbiddenException,
  Injectable,
  NotFoundException,
  Optional,
  ServiceUnavailableException,
  UnauthorizedException,
} from '@nestjs/common';
import { randomBytes } from 'node:crypto';
import { INVALID_CREDENTIALS_MESSAGE } from '../../../../common/constants/security.constants';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { UserRecord } from '../../../../common/interfaces/user-record.interface';
import { AuthRepository, CreateSessionInput } from '../../domain/repositories/auth.repository';
import { PasswordHasher } from '../../domain/services/password-hasher';
import { TokenService } from '../../domain/services/token.service';
import { ChangePasswordDto } from '../dto/change-password.dto';
import { LoginDto } from '../dto/login.dto';
import { SessionResponseDto } from '../dto/session-response.dto';
import { AccessTokenResponseDto, LoginResponseDto } from '../dto/token-response.dto';
import { UserResponseDto } from '../dto/user-response.dto';
import { UpdateProfileDto } from '../dto/update-profile.dto';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';

export interface ClientContext {
  userAgent: string | null;
  ipAddress: string | null;
}

export interface AuthenticatedSessionResult extends LoginResponseDto {
  refreshToken: string;
  refreshExpiresAt: Date;
}

export interface RefreshedSessionResult extends AccessTokenResponseDto {
  refreshToken: string;
  refreshExpiresAt: Date;
}

@Injectable()
export class AuthService {
  constructor(
    private readonly authRepository: AuthRepository,
    private readonly passwordHasher: PasswordHasher,
    private readonly tokenService: TokenService,
    @Optional() private readonly storage?: S3StorageService,
  ) {}

  register(): never {
    throw new ForbiddenException(
      'Học sinh không được tự đăng ký. Vui lòng sử dụng tài khoản do nhà trường cấp.',
    );
  }

  async login(
    dto: LoginDto,
    expectedRole: UserRole,
    client: ClientContext,
  ): Promise<AuthenticatedSessionResult> {
    const user = await this.authRepository.findUserByAccountName(
      this.normalizeAccountName(dto.accountName),
    );
    if (!user || user.deletedAt) {
      await this.passwordHasher.hash(dto.password);
      throw new UnauthorizedException(INVALID_CREDENTIALS_MESSAGE);
    }

    const passwordMatches = await this.passwordHasher.verify(user.passwordHash, dto.password);
    const canLogin = user.status === UserStatus.ACTIVE || user.status === UserStatus.PENDING;
    if (!passwordMatches || !canLogin) {
      throw new UnauthorizedException(INVALID_CREDENTIALS_MESSAGE);
    }
    if (user.role !== expectedRole) {
      throw new ForbiddenException('Tài khoản không có quyền truy cập portal này');
    }

    return this.createAuthenticatedSession(user, client, user.status === UserStatus.PENDING);
  }

  async refresh(
    refreshToken: string,
    expectedRole: UserRole,
    client: ClientContext,
  ): Promise<RefreshedSessionResult> {
    let payload;
    try {
      payload = await this.tokenService.verifyRefreshToken(refreshToken);
    } catch {
      await this.revokeAuthenticExpiredSession(refreshToken);
      throw new UnauthorizedException('Refresh token không hợp lệ hoặc đã hết hạn');
    }

    const session = await this.authRepository.findSessionById(payload.sessionId);
    if (
      !session ||
      session.userId !== payload.sub ||
      session.revokedAt ||
      session.expiresAt.getTime() <= Date.now()
    ) {
      if (session && !session.revokedAt) {
        await this.authRepository.revokeSession(session.id, new Date());
      }
      throw new UnauthorizedException('Refresh token không hợp lệ hoặc đã bị thu hồi');
    }

    const tokenMatches = await this.passwordHasher.verify(session.refreshTokenHash, refreshToken);
    if (!tokenMatches) {
      await this.authRepository.revokeSession(session.id, new Date());
      throw new UnauthorizedException('Refresh token không hợp lệ hoặc đã bị thu hồi');
    }

    const user = await this.authRepository.findUserById(payload.sub);
    if (!user || user.deletedAt || user.status !== UserStatus.ACTIVE) {
      await this.authRepository.revokeSession(session.id, new Date());
      throw new UnauthorizedException('Tài khoản không còn khả dụng');
    }
    if (user.role !== expectedRole) {
      throw new ForbiddenException('Phiên đăng nhập không thuộc portal này');
    }

    const now = new Date();
    const newSessionId = this.createSessionId();
    const newRefresh = await this.tokenService.signRefreshToken(user.id, newSessionId);
    const newSession = await this.buildSession(
      newSessionId,
      user.id,
      newRefresh.token,
      newRefresh.expiresAt,
      client,
    );
    const rotated = await this.authRepository.rotateRefreshSession({
      oldSessionId: session.id,
      oldRefreshTokenHash: session.refreshTokenHash,
      userId: user.id,
      now,
      newSession,
    });
    if (!rotated) {
      throw new UnauthorizedException('Refresh token đã được sử dụng hoặc bị thu hồi');
    }

    return {
      accessToken: await this.tokenService.signAccessToken(user, newSessionId),
      refreshToken: newRefresh.token,
      refreshExpiresAt: newRefresh.expiresAt,
    };
  }

  async logout(userId: string, sessionId: string): Promise<void> {
    await this.authRepository.revokeUserSession(userId, sessionId, new Date());
  }

  async logoutAll(userId: string): Promise<void> {
    await this.authRepository.revokeAllSessions(userId, new Date());
  }

  async listSessions(userId: string, currentSessionId: string): Promise<SessionResponseDto[]> {
    const sessions = await this.authRepository.findActiveSessionsByUserId(userId, new Date());
    return sessions.map((session) => SessionResponseDto.fromRecord(session, currentSessionId));
  }

  async revokeSession(
    userId: string,
    currentSessionId: string,
    sessionId: string,
  ): Promise<boolean> {
    const revoked = await this.authRepository.revokeUserSession(userId, sessionId, new Date());
    if (!revoked) {
      throw new NotFoundException('Không tìm thấy phiên đăng nhập đang hoạt động');
    }
    return sessionId === currentSessionId;
  }

  async me(userId: string): Promise<UserResponseDto> {
    const user = await this.authRepository.findUserById(userId);
    if (!user || user.deletedAt) {
      throw new NotFoundException('Không tìm thấy người dùng');
    }
    return UserResponseDto.fromRecord(user);
  }

  async updateProfile(userId: string, dto: UpdateProfileDto): Promise<UserResponseDto> {
    const user = await this.requireUser(userId);
    const updated = await this.authRepository.updateProfile(userId, {
      ...(dto.email !== undefined
        ? { email: dto.email, ...(dto.email !== user.email ? { emailVerifiedAt: null } : {}) }
        : {}),
      ...(dto.phoneNumber !== undefined ? { phoneNumber: dto.phoneNumber } : {}),
    });
    return UserResponseDto.fromRecord(updated);
  }

  async updateAvatar(
    userId: string,
    file: Express.Multer.File | undefined,
    publicUrl: string,
  ): Promise<UserResponseDto> {
    if (!file) throw new BadRequestException('Vui lòng chọn ảnh đại diện');
    const imageType = this.validateAvatar(file);
    const current = await this.requireUser(userId);
    const storage = this.requireStorage();
    const key = storage.buildAvatarKey(userId, imageType.extension);
    await storage.putObject(key, file.buffer, imageType.contentType);
    let updated: UserRecord;
    try {
      updated = await this.authRepository.updateProfile(userId, {
        avatarKey: key,
        avatarUrl: publicUrl,
      });
    } catch (error) {
      await storage.deleteObject(key).catch(() => undefined);
      throw error;
    }
    if (current.avatarKey && current.avatarKey !== key) {
      await storage.deleteObject(current.avatarKey).catch(() => undefined);
    }
    return UserResponseDto.fromRecord(updated);
  }

  async removeAvatar(userId: string): Promise<UserResponseDto> {
    const current = await this.requireUser(userId);
    const updated = await this.authRepository.updateProfile(userId, {
      avatarKey: null,
      avatarUrl: null,
    });
    if (current.avatarKey) {
      await this.requireStorage()
        .deleteObject(current.avatarKey)
        .catch(() => undefined);
    }
    return UserResponseDto.fromRecord(updated);
  }

  async getAvatar(userId: string): Promise<{ buffer: Buffer; contentType: string }> {
    const user = await this.requireUser(userId);
    if (!user.avatarKey) throw new NotFoundException('Người dùng chưa có ảnh đại diện');
    const contentType = user.avatarKey.endsWith('.png')
      ? 'image/png'
      : user.avatarKey.endsWith('.webp')
        ? 'image/webp'
        : 'image/jpeg';
    return {
      buffer: await this.requireStorage().getObjectBuffer(user.avatarKey),
      contentType,
    };
  }

  async changePassword(userId: string, dto: ChangePasswordDto): Promise<void> {
    const user = await this.authRepository.findUserById(userId);
    if (!user || user.deletedAt) {
      throw new NotFoundException('Không tìm thấy người dùng');
    }
    const currentPasswordMatches = await this.passwordHasher.verify(
      user.passwordHash,
      dto.currentPassword,
    );
    if (!currentPasswordMatches) {
      throw new BadRequestException('Mật khẩu hiện tại không chính xác');
    }
    if (await this.passwordHasher.verify(user.passwordHash, dto.newPassword)) {
      throw new BadRequestException('Mật khẩu mới phải khác mật khẩu hiện tại');
    }

    await this.authRepository.updatePasswordAndRevokeSessions(
      user.id,
      await this.passwordHasher.hash(dto.newPassword),
      new Date(),
    );
  }

  private async requireUser(userId: string): Promise<UserRecord> {
    const user = await this.authRepository.findUserById(userId);
    if (!user || user.deletedAt) {
      throw new NotFoundException('Không tìm thấy người dùng');
    }
    return user;
  }

  private requireStorage(): S3StorageService {
    if (!this.storage) {
      throw new ServiceUnavailableException('Dịch vụ lưu ảnh chưa sẵn sàng');
    }
    return this.storage;
  }

  private validateAvatar(file: Express.Multer.File): {
    extension: 'jpg' | 'png' | 'webp';
    contentType: string;
  } {
    const bytes = file.buffer;
    if (
      file.mimetype === 'image/jpeg' &&
      bytes[0] === 0xff &&
      bytes[1] === 0xd8 &&
      bytes[2] === 0xff
    ) {
      return { extension: 'jpg', contentType: 'image/jpeg' };
    }
    if (
      file.mimetype === 'image/png' &&
      bytes.subarray(0, 8).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]))
    ) {
      return { extension: 'png', contentType: 'image/png' };
    }
    if (
      file.mimetype === 'image/webp' &&
      bytes.subarray(0, 4).toString('ascii') === 'RIFF' &&
      bytes.subarray(8, 12).toString('ascii') === 'WEBP'
    ) {
      return { extension: 'webp', contentType: 'image/webp' };
    }
    throw new BadRequestException('Ảnh đại diện chỉ hỗ trợ JPG, PNG hoặc WebP hợp lệ');
  }

  private normalizeAccountName(accountName: string): string {
    return accountName.trim().toLowerCase();
  }

  private createSessionId(): string {
    return randomBytes(12).toString('hex');
  }

  private async createAuthenticatedSession(
    user: UserRecord,
    client: ClientContext,
    activatePendingUser = false,
  ): Promise<AuthenticatedSessionResult> {
    const now = new Date();
    const sessionId = this.createSessionId();
    const refresh = await this.tokenService.signRefreshToken(user.id, sessionId);
    const session = await this.buildSession(
      sessionId,
      user.id,
      refresh.token,
      refresh.expiresAt,
      client,
    );
    const [accessToken, updatedUser] = await Promise.all([
      this.tokenService.signAccessToken(user, sessionId),
      this.authRepository.createLoginSession(session, now, activatePendingUser),
    ]);

    return {
      accessToken,
      refreshToken: refresh.token,
      refreshExpiresAt: refresh.expiresAt,
      user: UserResponseDto.fromRecord(updatedUser),
    };
  }

  private async buildSession(
    id: string,
    userId: string,
    refreshToken: string,
    expiresAt: Date,
    client: ClientContext,
  ): Promise<CreateSessionInput> {
    return {
      id,
      userId,
      refreshTokenHash: await this.passwordHasher.hash(refreshToken),
      userAgent: client.userAgent?.slice(0, 512) ?? null,
      ipAddress: client.ipAddress?.slice(0, 64) ?? null,
      expiresAt,
    };
  }

  private async revokeAuthenticExpiredSession(refreshToken: string): Promise<void> {
    try {
      const payload = await this.tokenService.verifyRefreshTokenIgnoringExpiration(refreshToken);
      await this.authRepository.revokeSession(payload.sessionId, new Date());
    } catch {
      return;
    }
  }
}

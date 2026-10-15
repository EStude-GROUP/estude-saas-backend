import { BadRequestException, ForbiddenException, HttpException, Logger, UnauthorizedException } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { JwtService } from '@nestjs/jwt';
import { ConnectedSocket, MessageBody, SubscribeMessage, WebSocketGateway, WebSocketServer } from '@nestjs/websockets';
import { DefaultEventsMap, Namespace, Socket } from 'socket.io';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { PrismaService } from '../../../database/prisma.service';
import { AccessTokenPayload } from '../../auth/domain/services/token.service';
import { PermissionsService } from '../../permissions/permissions.service';
import { ClassChatService } from '../application/services/class-chat.service';

type ChatSocket = Socket<DefaultEventsMap, DefaultEventsMap, DefaultEventsMap, { user?: AuthenticatedUser; expiresAt?: number; expiryTimer?: ReturnType<typeof setTimeout>; rate?: { start: number; count: number } }>;

@WebSocketGateway({
  namespace: '/class-chat',
  cors: {
    origin: (origin: string | undefined, callback: (error: Error | null, allowed: boolean) => void) => {
      // Read at request time, after ConfigModule has loaded .env.
      const allowed = (process.env.CORS_ORIGINS ?? 'http://localhost:3000,http://localhost:3001,http://localhost:3002,http://localhost:3003').split(',').map((value) => value.trim()).filter(Boolean);
      callback(null, !origin || allowed.includes(origin));
    },
    credentials: true,
  },
})
export class ClassChatGateway {
  @WebSocketServer()
  server!: Namespace;

  private readonly logger = new Logger(ClassChatGateway.name);

  constructor(
    private readonly jwtService: JwtService,
    private readonly config: ConfigService,
    private readonly prisma: PrismaService,
    private readonly classChatService: ClassChatService,
    private readonly permissionsService: PermissionsService,
  ) {}

  afterInit(server: Namespace): void {
    // Namespace middleware completes before Socket.IO accepts the connection.
    server.use((client: ChatSocket, next) => {
      void this.authenticate(client).then(() => next()).catch((error: unknown) => {
        const failure = this.failure(error);
        next(Object.assign(new Error(failure.message), { data: { code: failure.code } }));
      });
    });
  }

  handleConnection(client: ChatSocket): void {
    const remaining = (client.data.expiresAt ?? Date.now()) - Date.now();
    client.data.expiryTimer = setTimeout(() => {
      client.emit('chat:error', { code: 'AUTH_REQUIRED', message: 'Phiên chat cần được làm mới' });
      client.disconnect(true);
    }, Math.max(0, Math.min(remaining, 2_147_483_647)));
    client.data.expiryTimer.unref();
  }

  handleDisconnect(client: ChatSocket): void {
    clearTimeout(client.data.expiryTimer);
  }

  @SubscribeMessage('class:join')
  async joinClass(@ConnectedSocket() client: ChatSocket, @MessageBody() payload: unknown) {
    try {
      this.checkRate(client);
      const classId = this.requireClassId(this.requirePayload(payload).classId);
      const user = await this.authenticate(client);
      this.requirePermission(user, 'class_chat.read');
      await this.classChatService.requireParticipant(user, classId);
      await client.join(this.roomName(classId));
      return { ok: true as const, classId };
    } catch (error) {
      return this.failure(error);
    }
  }

  @SubscribeMessage('class:leave')
  async leaveClass(@ConnectedSocket() client: ChatSocket, @MessageBody() payload: unknown) {
    try {
      const classId = this.requireClassId(this.requirePayload(payload).classId);
      await client.leave(this.roomName(classId));
      return { ok: true as const };
    } catch (error) {
      return this.failure(error);
    }
  }

  @SubscribeMessage('class:message')
  async sendMessage(@ConnectedSocket() client: ChatSocket, @MessageBody() payload: unknown) {
    try {
      this.checkRate(client);
      const input = this.requirePayload(payload);
      const classId = this.requireClassId(input.classId);
      const user = await this.authenticate(client);
      this.requirePermission(user, 'class_chat.read');
      this.requirePermission(user, 'class_chat.send');
      if (!client.rooms.has(this.roomName(classId))) throw new ForbiddenException('Bạn chưa tham gia kênh trò chuyện');
      const message = await this.classChatService.sendMessage(user, classId, input);
      // Recheck recipients so revoked sessions/enrollments cannot keep receiving via a stale room.
      await Promise.all([...this.server.sockets.values()].filter((peer) => peer.rooms.has(this.roomName(classId))).map(async (peer: ChatSocket) => {
        try {
          const recipient = await this.authenticate(peer);
          this.requirePermission(recipient, 'class_chat.read');
          await this.classChatService.requireParticipant(recipient, classId);
          if (peer.rooms.has(this.roomName(classId))) peer.emit('class:message', message);
        } catch (error) {
          await peer.leave(this.roomName(classId));
          peer.emit('chat:error', { ...this.failure(error), classId });
        }
      }));
      return { ok: true as const, message };
    } catch (error) {
      return this.failure(error);
    }
  }

  private async authenticate(client: ChatSocket): Promise<AuthenticatedUser> {
    let payload: AccessTokenPayload & { exp?: number };
    try {
      payload = await this.jwtService.verifyAsync<AccessTokenPayload & { exp?: number }>(this.extractToken(client), {
        secret: this.config.getOrThrow<string>('jwt.accessSecret'),
        algorithms: [this.config.getOrThrow<'HS256'>('jwt.algorithm')],
        issuer: this.config.getOrThrow<string>('jwt.issuer'),
        audience: this.config.getOrThrow<string>('jwt.audience'),
      });
    } catch {
      throw new UnauthorizedException('Phiên đăng nhập không hợp lệ hoặc đã hết hạn');
    }
    if (payload.tokenType !== 'access' || !payload.sub || !payload.sessionId || !payload.exp || payload.exp * 1000 <= Date.now()) {
      throw new UnauthorizedException('Phiên đăng nhập không hợp lệ hoặc đã hết hạn');
    }
    const [user, session] = await Promise.all([
      this.prisma.user.findUnique({ where: { id: payload.sub }, select: { id: true, accountName: true, role: true, status: true, deletedAt: true, mustChangePassword: true, lastLoginAt: true } }),
      this.prisma.refreshSession.findUnique({ where: { id: payload.sessionId }, select: { userId: true, revokedAt: true, expiresAt: true } }),
    ]);
    if (!user || (user.role === 'STUDENT' && (user.mustChangePassword === true || (user.mustChangePassword == null && user.lastLoginAt == null))) || user.deletedAt || user.status !== 'ACTIVE' || !session || session.userId !== user.id || session.revokedAt || session.expiresAt <= new Date()) {
      throw new UnauthorizedException('Phiên đăng nhập không hợp lệ hoặc đã hết hạn');
    }
    const authenticatedUser: AuthenticatedUser = {
      id: user.id, sessionId: payload.sessionId, accountName: user.accountName,
      role: user.role as AuthenticatedUser['role'], status: user.status as AuthenticatedUser['status'],
    };
    const { permissions } = await this.permissionsService.effective(authenticatedUser);
    client.data.user = { ...authenticatedUser, permissions };
    client.data.expiresAt = Math.min(payload.exp * 1000, session.expiresAt.getTime());
    return client.data.user;
  }

  private requirePayload(value: unknown): Record<string, unknown> {
    if (!value || typeof value !== 'object' || Array.isArray(value)) throw new BadRequestException('Dữ liệu trò chuyện không hợp lệ');
    return value as Record<string, unknown>;
  }

  private checkRate(client: ChatSocket): void {
    const now = Date.now();
    if (!client.data.rate || now - client.data.rate.start >= 60_000) client.data.rate = { start: now, count: 0 };
    if (++client.data.rate.count > 60) throw new HttpException('Bạn gửi quá nhanh. Vui lòng thử lại sau giây lát.', 429);
  }

  private failure(error: unknown) {
    const status = error instanceof HttpException ? error.getStatus() : 500;
    if (status >= 500) this.logger.error('Class chat operation failed', error instanceof Error ? error.stack : undefined);
    return {
      ok: false as const,
      code: status === 401 ? 'AUTH_REQUIRED' : status === 403 ? 'FORBIDDEN' : status === 429 ? 'RATE_LIMITED' : status >= 500 ? 'INTERNAL_ERROR' : 'INVALID_REQUEST',
      message: status < 500 && error instanceof Error ? error.message : 'Không thể xử lý trò chuyện. Vui lòng thử lại.',
    };
  }

  private extractToken(client: ChatSocket): string {
    const auth = client.handshake.auth as unknown;
    const authToken = auth && typeof auth === 'object' && 'token' in auth
      ? (auth as { token?: unknown }).token
      : undefined;
    const authorization = client.handshake.headers.authorization;
    const raw = typeof authToken === 'string' ? authToken : typeof authorization === 'string' ? authorization.replace(/^Bearer\s+/i, '') : '';
    if (!raw) throw new Error('Missing token');
    return raw;
  }

  private requireClassId(value: unknown): string {
    if (typeof value !== 'string' || !/^[a-f\d]{24}$/i.test(value)) throw new BadRequestException('Lớp học không hợp lệ');
    return value.toLowerCase();
  }

  private requirePermission(user: AuthenticatedUser, permission: string): void {
    if (!user.permissions?.includes(permission)) {
      throw new ForbiddenException('Bạn chưa được cấp quyền sử dụng kênh trò chuyện');
    }
  }

  private roomName(classId: string): string {
    return `class:${classId}`;
  }
}

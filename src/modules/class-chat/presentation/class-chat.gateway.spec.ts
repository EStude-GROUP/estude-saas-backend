import { AddressInfo, Server } from 'node:net';
import { ForbiddenException, INestApplication } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { JwtService } from '@nestjs/jwt';
import { Test } from '@nestjs/testing';
import { io, Socket } from 'socket.io-client';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { PrismaService } from '../../../database/prisma.service';
import { PermissionsService } from '../../permissions/permissions.service';
import { ClassChatService } from '../application/services/class-chat.service';
import { ClassChatGateway } from './class-chat.gateway';

type Ack = { ok: boolean; code?: string; message?: { id: string } | string };
const classId = '66c9f848f3512d670b292003';
const teacherId = '66c9f848f3512d670b292001';
const studentId = '66c9f848f3512d670b292002';

describe('ClassChatGateway over Socket.IO', () => {
  let app: INestApplication;
  let url: string;
  const jwt = new JwtService();
  const sockets: Socket[] = [];
  const revoked = new Set<string>();
  const removed = new Set<string>();
  const readDenied = new Set<string>();
  const sendDenied = new Set<string>();
  const sendMessage = jest.fn();
  const config: Record<string, string> = { 'jwt.accessSecret': 'chat-test-secret', 'jwt.algorithm': 'HS256', 'jwt.issuer': 'test', 'jwt.audience': 'test' };

  function token(userId: string, expiresIn = 60) {
    return jwt.sign({ sub: userId, sessionId: userId, tokenType: 'access' }, {
      secret: config['jwt.accessSecret'], algorithm: 'HS256', issuer: 'test', audience: 'test', expiresIn,
    });
  }
  function client(userId: string, accessToken = token(userId)) {
    const socket = io(url, { auth: { token: accessToken }, transports: ['websocket'], autoConnect: false, reconnection: false, forceNew: true });
    sockets.push(socket);
    return socket;
  }
  async function connect(socket: Socket) {
    await new Promise<void>((resolve, reject) => {
      socket.once('connect', resolve);
      socket.once('connect_error', reject);
      socket.connect();
    });
  }
  function emit(socket: Socket, event: string, payload: unknown): Promise<Ack> {
    return new Promise((resolve, reject) => {
      socket.timeout(2000).emit(event, payload, (error: Error | null, ack: Ack) => error ? reject(error) : resolve(ack));
    });
  }

  beforeAll(async () => {
    const module = await Test.createTestingModule({ providers: [
      ClassChatGateway,
      { provide: JwtService, useValue: jwt },
      { provide: ConfigService, useValue: { getOrThrow: (key: string) => config[key] } },
      { provide: PrismaService, useValue: {
        user: { findUnique: ({ where }: { where: { id: string } }) => Promise.resolve({ id: where.id, accountName: 'test', role: where.id === teacherId ? 'TEACHER' : 'STUDENT', status: 'ACTIVE', deletedAt: null, mustChangePassword: false, lastLoginAt: new Date() }) },
        refreshSession: { findUnique: ({ where }: { where: { id: string } }) => Promise.resolve({ userId: where.id, revokedAt: revoked.has(where.id) ? new Date() : null, expiresAt: new Date(Date.now() + 60_000) }) },
      } },
      { provide: PermissionsService, useValue: { effective: async (user: AuthenticatedUser) => {
        // Deliberately slow authorization reproduces the original connection race.
        await new Promise((resolve) => setTimeout(resolve, 20));
        return { permissions: [...(readDenied.has(user.id) ? [] : ['class_chat.read']), ...(sendDenied.has(user.id) ? [] : ['class_chat.send'])] };
      } } },
      { provide: ClassChatService, useValue: {
        requireParticipant: (user: AuthenticatedUser, id: string) => {
          if (removed.has(user.id) || id !== classId) return Promise.reject(new ForbiddenException('Bạn không thuộc lớp học này'));
          return Promise.resolve();
        }, sendMessage,
      } },
    ] }).compile();
    app = module.createNestApplication();
    await app.listen(0, '127.0.0.1');
    const address = (app.getHttpServer() as Server).address() as AddressInfo;
    url = `http://127.0.0.1:${address.port}/class-chat`;
  });
  beforeEach(() => {
    revoked.clear(); removed.clear(); readDenied.clear(); sendDenied.clear();
    sendMessage.mockReset().mockImplementation((_user: AuthenticatedUser, _classId: string, input: { clientMessageId?: string }) => Promise.resolve({ id: input.clientMessageId ?? 'message', content: 'hello' }));
  });
  afterEach(() => { for (const socket of sockets.splice(0)) socket.disconnect(); });
  afterAll(async () => { await app?.close(); });

  it('joins immediately after asynchronous authentication completes', async () => {
    const socket = client(teacherId);
    const result = new Promise<Ack>((resolve, reject) => {
      socket.once('connect', () => { void emit(socket, 'class:join', { classId }).then(resolve, reject); });
      socket.once('connect_error', reject);
    });
    socket.connect();
    await expect(result).resolves.toMatchObject({ ok: true });
  });
  it('rejects invalid credentials before connecting', async () => {
    const socket = client(teacherId, 'invalid');
    await expect(connect(socket)).rejects.toMatchObject({ data: { code: 'AUTH_REQUIRED' } });
    expect(socket.connected).toBe(false);
  });
  it('delivers teacher and student messages in both directions with acknowledgements', async () => {
    const teacher = client(teacherId), student = client(studentId);
    await Promise.all([connect(teacher), connect(student)]);
    await Promise.all([emit(teacher, 'class:join', { classId }), emit(student, 'class:join', { classId })]);
    for (const [sender, receiver] of [[teacher, student], [student, teacher]]) {
      const incoming = new Promise((resolve) => receiver.once('class:message', resolve));
      await expect(emit(sender, 'class:message', { classId, content: 'hello', clientMessageId: '66c9f848f3512d670b292005' })).resolves.toMatchObject({ ok: true, message: { id: '66c9f848f3512d670b292005' } });
      await expect(incoming).resolves.toMatchObject({ id: '66c9f848f3512d670b292005' });
    }
  });
  it.each([null, [], 'bad', {}, { classId: 'invalid' }])('acknowledges malformed payload without timing out: %j', async (payload) => {
    const socket = client(teacherId);
    await connect(socket);
    for (const event of ['class:join', 'class:leave', 'class:message']) {
      await expect(emit(socket, event, payload)).resolves.toMatchObject({ ok: false, code: 'INVALID_REQUEST' });
    }
  });
  it('rejects sending before joining and joining another class', async () => {
    const socket = client(teacherId);
    await connect(socket);
    await expect(emit(socket, 'class:message', { classId, content: 'hello' })).resolves.toMatchObject({ ok: false, code: 'FORBIDDEN' });
    await expect(emit(socket, 'class:join', { classId: '66c9f848f3512d670b292009' })).resolves.toMatchObject({ ok: false, code: 'FORBIDDEN' });
    expect(sendMessage).not.toHaveBeenCalled();
  });
  it('rechecks send permission on an existing connection', async () => {
    const socket = client(teacherId);
    await connect(socket);
    await emit(socket, 'class:join', { classId });
    sendDenied.add(teacherId);
    await expect(emit(socket, 'class:message', { classId, content: 'hello' })).resolves.toMatchObject({ ok: false, code: 'FORBIDDEN' });
    expect(sendMessage).not.toHaveBeenCalled();
  });
  it.each(['session', 'enrollment', 'permission'])('stops delivery after recipient loses %s', async (reason) => {
    const teacher = client(teacherId), student = client(studentId);
    await Promise.all([connect(teacher), connect(student)]);
    await Promise.all([emit(teacher, 'class:join', { classId }), emit(student, 'class:join', { classId })]);
    if (reason === 'session') revoked.add(studentId);
    if (reason === 'enrollment') removed.add(studentId);
    if (reason === 'permission') readDenied.add(studentId);
    const received = jest.fn();
    student.on('class:message', received);
    const denied = new Promise((resolve) => student.once('chat:error', resolve));
    await expect(emit(teacher, 'class:message', { classId, content: 'hello' })).resolves.toMatchObject({ ok: true });
    await expect(denied).resolves.toMatchObject({ classId, ok: false });
    expect(received).not.toHaveBeenCalled();
  });
  it('disconnects when the token expires', async () => {
    const socket = client(teacherId, token(teacherId, 2));
    await connect(socket);
    await expect(new Promise((resolve) => socket.once('disconnect', resolve))).resolves.toBe('io server disconnect');
  });
  it('limits repeated events with an explicit error', async () => {
    const socket = client(teacherId);
    await connect(socket);
    for (let index = 0; index < 60; index++) await emit(socket, 'class:message', null);
    await expect(emit(socket, 'class:message', null)).resolves.toMatchObject({ ok: false, code: 'RATE_LIMITED' });
  });
});

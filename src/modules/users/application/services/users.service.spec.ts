import { Workbook } from 'exceljs';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import type { UserRecord } from '../../../../common/interfaces/user-record.interface';
import type { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { PasswordHasher } from '../../../auth/domain/services/password-hasher';
import { UsersRepository } from '../../domain/repositories/users.repository';
import { UsersService } from './users.service';
import { plainToInstance } from 'class-transformer';
import { validateSync } from 'class-validator';
import { CreateUserDto } from '../dto/create-user.dto';

describe('UsersService create with system defaults', () => {
  const actor: AuthenticatedUser = {
    id: '507f1f77bcf86cd799439011', sessionId: '507f1f77bcf86cd799439012',
    accountName: 'admin', role: UserRole.ADMIN, status: UserStatus.ACTIVE,
  };
  const roles = [
    [UserRole.TEACHER, 'teacherDefaultPasswordHash'],
    [UserRole.STUDENT, 'studentDefaultPasswordHash'],
    [UserRole.PARENT, 'parentDefaultPasswordHash'],
  ] as const;

  it.each(roles)('uses the configured hash for %s without hashing it again', async (role, key) => {
    const settings = { teacherDefaultPasswordHash: 'teacher-hash', studentDefaultPasswordHash: 'student-hash', parentDefaultPasswordHash: 'parent-hash' };
    const create = jest.fn().mockResolvedValue({ ...createUserRecord('newuser'), role });
    const hash = jest.fn();
    const service = new UsersService({
      findByAccountName: jest.fn().mockResolvedValue(null),
      findDefaultPasswordSettings: jest.fn().mockResolvedValue(settings), create,
    } as unknown as UsersRepository, { hash } as unknown as PasswordHasher);
    const result = await service.create({ fullName: 'Nguyễn An', accountName: 'newuser', role }, actor);
    expect(create).toHaveBeenCalledWith(expect.objectContaining({ passwordHash: settings[key], role }));
    expect(hash).not.toHaveBeenCalled();
    expect(result).not.toHaveProperty('passwordHash');
  });

  it.each(roles)('rejects %s when its default is missing, even if other roles are configured', async (role, key) => {
    const create = jest.fn();
    const service = new UsersService({
      findByAccountName: jest.fn().mockResolvedValue(null),
      findDefaultPasswordSettings: jest.fn().mockResolvedValue({
        teacherDefaultPasswordHash: 'teacher-hash', studentDefaultPasswordHash: 'student-hash', parentDefaultPasswordHash: 'parent-hash', [key]: null,
      }), create,
    } as unknown as UsersRepository, {} as PasswordHasher);
    await expect(service.create({ fullName: 'Nguyễn An', accountName: 'newuser', role }, actor)).rejects.toThrow('Chưa cấu hình mật khẩu mặc định');
    expect(create).not.toHaveBeenCalled();
  });

  it('accepts a create request without password fields', () => {
    const dto = plainToInstance(CreateUserDto, { fullName: 'Nguyễn An', accountName: 'newuser', role: UserRole.PARENT });
    expect(validateSync(dto, { whitelist: true, forbidNonWhitelisted: true })).toHaveLength(0);
  });
});

describe('UsersService import', () => {
  const adminActor: AuthenticatedUser = {
    id: '507f1f77bcf86cd799439011',
    sessionId: '507f1f77bcf86cd799439012',
    accountName: 'admin',
    role: UserRole.ADMIN,
    status: UserStatus.ACTIVE,
  };

  it('creates active accounts and reports existing account names by row', async () => {
    const workbook = new Workbook();
    const worksheet = workbook.addWorksheet('Giáo viên');
    worksheet.addRow([
      'TEACHER_CODE',
      'TEACHER_NAME',
      'PHONE_NUMBER',
      'EMAIL',
      'GENDER',
      'BIRTHDAY',
      'PROVINCE_CITY',
      'SPECIFIC_ADDRESS',
      'CCCD',
      'DEGREE',
      'ISSUE_DATE',
      'JOIN_DATE',
    ]);
    worksheet.addRow([
      'GV001',
      'Nguyễn Văn Giảng',
      '0345295203',
      'gv001@gmail.com',
      'M',
      '14/06/1979',
      'Cần Thơ',
      'Khu phố 4, Phường Tân Phú, Cần Thơ',
      '388171183940',
      'Bachelor',
      '22/11/2018',
      '14/12/2016',
    ]);
    worksheet.addRow(['GV002', 'Trần Thị Dạy']);
    const excelBuffer = Buffer.from(await workbook.xlsx.writeBuffer());
    const existingUser = createUserRecord('gv002');
    const createdUser = createUserRecord('gv001', UserStatus.ACTIVE);
    const create = jest.fn().mockResolvedValue(createdUser);
    const usersRepository = {
      create,
      findById: jest.fn(),
      findByAccountName: jest.fn(),
      findByAccountNames: jest.fn().mockResolvedValue([existingUser]),
      findPage: jest.fn(),
      findForExport: jest.fn(),
      findDefaultPasswordSettings: jest.fn().mockResolvedValue({
        teacherDefaultPasswordHash: 'teacher-password-hash',
        studentDefaultPasswordHash: 'student-password-hash',
        parentDefaultPasswordHash: 'parent-password-hash',
        updatedAt: new Date('2026-09-01T00:00:00.000Z'),
      }),
      upsertDefaultPasswordSettings: jest.fn(),
      update: jest.fn(),
      updateStatusAndRevokeSessions: jest.fn(),
      updateRole: jest.fn(),
      findChildrenByParentId: jest.fn(),
      findParentStudentLinks: jest.fn(),
      findParentLinkSettings: jest.fn(),
      upsertParentLinkSettings: jest.fn(),
      createParentStudentLinks: jest.fn(),
      updateParentStudentLinkStatus: jest.fn(),
      updateParentStudentLinkMetadata: jest.fn(),
      linkParentToStudent: jest.fn(),
      unlinkParentFromStudent: jest.fn(),
    } as jest.Mocked<UsersRepository>;
    const hash = jest.fn().mockResolvedValue('password-hash');
    const passwordHasher = {
      hash,
      verify: jest.fn(),
    } as jest.Mocked<PasswordHasher>;
    const service = new UsersService(usersRepository, passwordHasher);

    const result = await service.importUsers(
      {
        originalname: 'giao-vien.xlsx',
        buffer: excelBuffer,
      } as Express.Multer.File,
      { role: UserRole.TEACHER },
      adminActor,
    );

    expect(result).toEqual({
      totalRows: 2,
      createdCount: 1,
      failedCount: 1,
      errors: [{ row: 3, accountName: 'gv002', message: 'Tên tài khoản đã tồn tại' }],
    });
    expect(create).toHaveBeenCalledWith({
      fullName: 'Nguyễn Văn Giảng',
      accountName: 'gv001',
      passwordHash: 'teacher-password-hash',
      role: UserRole.TEACHER,
      status: UserStatus.ACTIVE,
      phoneNumber: '0345295203',
      email: 'gv001@gmail.com',
      gender: 'M',
      birthday: new Date('1979-06-14T00:00:00.000Z'),
      provinceCity: 'Cần Thơ',
      specificAddress: 'Khu phố 4, Phường Tân Phú, Cần Thơ',
      cccd: '388171183940',
      degree: 'Bachelor',
      issueDate: new Date('2018-11-22T00:00:00.000Z'),
      joinDate: new Date('2016-12-14T00:00:00.000Z'),
      course: null,
      grade: null,
      updatedById: adminActor.id,
      updatedByAccountName: adminActor.accountName,
      updatedByAt: expect.any(Date) as Date,
    });
    expect(hash).not.toHaveBeenCalled();
  });

  it('imports 4,000 students with the configured hash and chunked account lookups', async () => {
    const workbook = new Workbook();
    const worksheet = workbook.addWorksheet('Sinh viên');
    worksheet.addRow([
      'STUDENT_CODE',
      'STUDENT_NAME',
      'BIRTHDAY',
      'GENDER',
      'PROVINCE_CITY',
      'SPECIFIC_ADDRESS',
      'CCCD',
      'EMAIL',
      'PHONE_NUMBER',
      'COURSE',
      'GRADE',
    ]);
    for (let index = 1; index <= 4_000; index += 1) {
      const accountName = String(64_000_000 + index);
      worksheet.addRow([
        accountName,
        `Học sinh ${index}`,
        '04/09/2009',
        index % 2 === 0 ? 'F' : 'M',
        'Hà Nội',
        `Số ${index} Đường Lê Lợi`,
        String(100_000_000_000 + index),
        `${accountName}@student.edu.vn`,
        `09${String(index).padStart(8, '0')}`,
        '2024-2027',
        '12',
      ]);
    }

    const excelBuffer = Buffer.from(await workbook.xlsx.writeBuffer());
    const create = jest.fn().mockResolvedValue(createUserRecord('64000001'));
    const findByAccountNames = jest.fn().mockResolvedValue([]);
    const usersRepository = {
      create,
      findById: jest.fn(),
      findByAccountName: jest.fn(),
      findByAccountNames,
      findPage: jest.fn(),
      findForExport: jest.fn(),
      findDefaultPasswordSettings: jest.fn().mockResolvedValue({
        teacherDefaultPasswordHash: 'teacher-password-hash',
        studentDefaultPasswordHash: 'student-password-hash',
        parentDefaultPasswordHash: 'parent-password-hash',
        updatedAt: new Date('2026-09-01T00:00:00.000Z'),
      }),
      upsertDefaultPasswordSettings: jest.fn(),
      update: jest.fn(),
      updateStatusAndRevokeSessions: jest.fn(),
      updateRole: jest.fn(),
      findChildrenByParentId: jest.fn(),
      findParentStudentLinks: jest.fn(),
      findParentLinkSettings: jest.fn(),
      upsertParentLinkSettings: jest.fn(),
      createParentStudentLinks: jest.fn(),
      updateParentStudentLinkStatus: jest.fn(),
      updateParentStudentLinkMetadata: jest.fn(),
      linkParentToStudent: jest.fn(),
      unlinkParentFromStudent: jest.fn(),
    } as jest.Mocked<UsersRepository>;
    const hash = jest.fn().mockResolvedValue('password-hash');
    const passwordHasher = {
      hash,
      verify: jest.fn(),
    } as jest.Mocked<PasswordHasher>;
    const service = new UsersService(usersRepository, passwordHasher);

    const result = await service.importUsers(
      {
        originalname: 'hoc-sinh.xlsx',
        buffer: excelBuffer,
      } as Express.Multer.File,
      { role: UserRole.STUDENT },
      adminActor,
    );

    expect(result).toEqual({
      totalRows: 4_000,
      createdCount: 4_000,
      failedCount: 0,
      errors: [],
    });
    expect(findByAccountNames).toHaveBeenCalledTimes(4);
    expect(create).toHaveBeenCalledTimes(4_000);
    expect(hash).not.toHaveBeenCalled();
  });

  it('hashes and stores default passwords separately for every managed role', async () => {
    const updatedAt = new Date('2026-09-01T08:00:00.000Z');
    const upsertDefaultPasswordSettings = jest.fn().mockResolvedValue({
      teacherDefaultPasswordHash: 'teacher-hash',
      studentDefaultPasswordHash: 'student-hash',
      parentDefaultPasswordHash: 'parent-hash',
      updatedAt,
    });
    const usersRepository = {
      create: jest.fn(),
      findById: jest.fn(),
      findByAccountName: jest.fn(),
      findByAccountNames: jest.fn(),
      findPage: jest.fn(),
      findForExport: jest.fn(),
      findDefaultPasswordSettings: jest.fn(),
      upsertDefaultPasswordSettings,
      update: jest.fn(),
      updateStatusAndRevokeSessions: jest.fn(),
      updateRole: jest.fn(),
      findChildrenByParentId: jest.fn(),
      findParentStudentLinks: jest.fn(),
      findParentLinkSettings: jest.fn(),
      upsertParentLinkSettings: jest.fn(),
      createParentStudentLinks: jest.fn(),
      updateParentStudentLinkStatus: jest.fn(),
      updateParentStudentLinkMetadata: jest.fn(),
      linkParentToStudent: jest.fn(),
      unlinkParentFromStudent: jest.fn(),
    } as jest.Mocked<UsersRepository>;
    const hash = jest
      .fn()
      .mockResolvedValueOnce('teacher-hash')
      .mockResolvedValueOnce('student-hash')
      .mockResolvedValueOnce('parent-hash');
    const passwordHasher = { hash, verify: jest.fn() } as jest.Mocked<PasswordHasher>;
    const service = new UsersService(usersRepository, passwordHasher);

    const result = await service.updateDefaultPasswordSettings(
      {
        teacherDefaultPassword: 'Teacher@123',
        studentDefaultPassword: 'Student@123',
        parentDefaultPassword: 'Parent@123',
      },
      '507f1f77bcf86cd799439011',
    );

    expect(upsertDefaultPasswordSettings).toHaveBeenCalledWith({
      teacherDefaultPasswordHash: 'teacher-hash',
      studentDefaultPasswordHash: 'student-hash',
      parentDefaultPasswordHash: 'parent-hash',
      updatedById: '507f1f77bcf86cd799439011',
    });
    expect(result).toEqual({
      teacherConfigured: true,
      studentConfigured: true,
      parentConfigured: true,
      updatedAt,
    });
  });
});

function createUserRecord(accountName: string, status = UserStatus.ACTIVE): UserRecord {
  const now = new Date('2026-08-16T10:00:00.000Z');
  return {
    id: accountName === 'gv001' ? '507f1f77bcf86cd799439011' : '507f1f77bcf86cd799439012',
    fullName: 'Test User',
    accountName,
    passwordHash: 'password-hash',
    role: UserRole.TEACHER,
    status,
    avatarUrl: null,
    lastLoginAt: null,
    createdAt: now,
    updatedAt: now,
    deletedAt: null,
  };
}

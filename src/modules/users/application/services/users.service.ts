import {
  BadRequestException,
  ConflictException,
  Injectable,
  NotFoundException,
} from '@nestjs/common';
import { Workbook, type Cell, type Row } from 'exceljs';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import {
  ACCOUNT_NAME_MESSAGE,
  ACCOUNT_NAME_REGEX,
} from '../../../../common/constants/security.constants';
import { PasswordHasher } from '../../../auth/domain/services/password-hasher';
import { UserResponseDto } from '../../../auth/application/dto/user-response.dto';
import { UsersRepository } from '../../domain/repositories/users.repository';
import { CreateUserDto } from '../dto/create-user.dto';
import {
  DefaultPasswordSettingsResponseDto,
  UpdateDefaultPasswordSettingsDto,
} from '../dto/default-password-settings.dto';
import { ImportUserErrorDto, ImportUsersResponseDto } from '../dto/import-users-response.dto';
import { ImportUsersDto } from '../dto/import-users.dto';
import { ListUsersQueryDto } from '../dto/list-users-query.dto';
import { UpdateUserDto } from '../dto/update-user.dto';
import { UsersPageResponseDto } from '../dto/users-page-response.dto';
import { ListParentStudentLinksQueryDto } from '../dto/list-parent-student-links-query.dto';
import { ParentStudentLinksPageResponseDto } from '../dto/parent-student-links-page-response.dto';
import {
  CreateParentStudentLinksDto,
} from '../dto/create-parent-student-links.dto';
import { UpdateParentLinkSettingsDto } from '../dto/update-parent-link-settings.dto';
import { UpdateParentStudentLinkDto } from '../dto/update-parent-student-link.dto';

const MAX_IMPORT_ROWS = 10_000;
const IMPORT_BATCH_SIZE = 50;
const ACCOUNT_LOOKUP_BATCH_SIZE = 1_000;

interface ImportColumns {
  accountName?: number;
  fullName?: number;
  phoneNumber?: number;
  email?: number;
  gender?: number;
  birthday?: number;
  provinceCity?: number;
  specificAddress?: number;
  cccd?: number;
  degree?: number;
  issueDate?: number;
  joinDate?: number;
  course?: number;
  grade?: number;
}

interface ImportCandidate {
  row: number;
  accountName: string;
  fullName: string;
  phoneNumber: string | null;
  email: string | null;
  gender: string | null;
  birthday: Date | null;
  provinceCity: string | null;
  specificAddress: string | null;
  cccd: string | null;
  degree: string | null;
  issueDate: Date | null;
  joinDate: Date | null;
  course: string | null;
  grade: string | null;
}

@Injectable()
export class UsersService {
  constructor(
    private readonly usersRepository: UsersRepository,
    private readonly passwordHasher: PasswordHasher,
  ) {}

  async create(dto: CreateUserDto, actor: AuthenticatedUser): Promise<UserResponseDto> {
    const accountName = this.normalizeAccountName(dto.accountName);
    if (await this.usersRepository.findByAccountName(accountName)) {
      throw new ConflictException('Tên tài khoản đã tồn tại');
    }
    const user = await this.usersRepository.create({
      fullName: dto.fullName.trim(),
      accountName,
      passwordHash: await this.getConfiguredPasswordHash(dto.role),
      role: dto.role,
      status: dto.status ?? UserStatus.ACTIVE,
      ...this.auditActor(actor),
    });
    return UserResponseDto.fromRecord(user);
  }

  async findAll(query: ListUsersQueryDto): Promise<UsersPageResponseDto> {
    this.validateDateRange(query);
    const result = await this.usersRepository.findPage(query);
    return {
      items: result.items.map((user) => UserResponseDto.fromRecord(user)),
      meta: {
        page: query.page,
        limit: query.limit,
        total: result.total,
        totalPages: Math.ceil(result.total / query.limit),
      },
    };
  }

  async findOne(id: string): Promise<UserResponseDto> {
    return UserResponseDto.fromRecord(await this.getUserOrThrow(id));
  }

  async getDefaultPasswordSettings(): Promise<DefaultPasswordSettingsResponseDto> {
    const settings = await this.usersRepository.findDefaultPasswordSettings();
    return {
      teacherConfigured: Boolean(settings?.teacherDefaultPasswordHash),
      studentConfigured: Boolean(settings?.studentDefaultPasswordHash),
      parentConfigured: Boolean(settings?.parentDefaultPasswordHash),
      updatedAt: settings?.updatedAt ?? null,
    };
  }

  private async getConfiguredPasswordHash(role: CreateUserDto['role']): Promise<string> {
    const settings = await this.usersRepository.findDefaultPasswordSettings();
    const passwordHash =
      role === UserRole.TEACHER
        ? settings?.teacherDefaultPasswordHash
        : role === UserRole.PARENT
          ? settings?.parentDefaultPasswordHash
          : settings?.studentDefaultPasswordHash;
    if (!passwordHash) {
      const roleLabel = role === UserRole.TEACHER ? 'giáo viên' : role === UserRole.PARENT ? 'phụ huynh' : 'học sinh';
      throw new BadRequestException(
        `Chưa cấu hình mật khẩu mặc định cho ${roleLabel}. Vui lòng thiết lập trong Cấu hình hệ thống trước khi tạo tài khoản.`,
      );
    }
    return passwordHash;
  }

  async updateDefaultPasswordSettings(
    dto: UpdateDefaultPasswordSettingsDto,
    adminId: string,
  ): Promise<DefaultPasswordSettingsResponseDto> {
    if (
      !dto.teacherDefaultPassword &&
      !dto.studentDefaultPassword &&
      !dto.parentDefaultPassword
    ) {
      throw new BadRequestException('Vui lòng nhập ít nhất một mật khẩu mặc định cần cập nhật');
    }
    const [teacherDefaultPasswordHash, studentDefaultPasswordHash, parentDefaultPasswordHash] =
      await Promise.all([
      dto.teacherDefaultPassword
        ? this.passwordHasher.hash(dto.teacherDefaultPassword)
        : Promise.resolve(undefined),
      dto.studentDefaultPassword
        ? this.passwordHasher.hash(dto.studentDefaultPassword)
        : Promise.resolve(undefined),
      dto.parentDefaultPassword
        ? this.passwordHasher.hash(dto.parentDefaultPassword)
        : Promise.resolve(undefined),
      ]);
    const settings = await this.usersRepository.upsertDefaultPasswordSettings({
      ...(teacherDefaultPasswordHash ? { teacherDefaultPasswordHash } : {}),
      ...(studentDefaultPasswordHash ? { studentDefaultPasswordHash } : {}),
      ...(parentDefaultPasswordHash ? { parentDefaultPasswordHash } : {}),
      updatedById: adminId,
    });
    return {
      teacherConfigured: Boolean(settings.teacherDefaultPasswordHash),
      studentConfigured: Boolean(settings.studentDefaultPasswordHash),
      parentConfigured: Boolean(settings.parentDefaultPasswordHash),
      updatedAt: settings.updatedAt,
    };
  }

  async importUsers(
    file: Express.Multer.File | undefined,
    dto: ImportUsersDto,
    actor: AuthenticatedUser,
  ): Promise<ImportUsersResponseDto> {
    if (!file) {
      throw new BadRequestException('Vui lòng chọn tệp Excel để import');
    }
    if (!file.originalname.toLowerCase().endsWith('.xlsx')) {
      throw new BadRequestException('Chỉ hỗ trợ tệp Excel định dạng .xlsx');
    }

    const workbook = new Workbook();
    try {
      await workbook.xlsx.load(file.buffer as unknown as ArrayBuffer);
    } catch {
      throw new BadRequestException('Không thể đọc tệp Excel. Vui lòng dùng đúng định dạng .xlsx');
    }

    const worksheet = workbook.worksheets[0];
    if (!worksheet || worksheet.rowCount < 2) {
      throw new BadRequestException('Tệp Excel không có dữ liệu tài khoản');
    }

    const headerColumns = this.resolveImportColumns(worksheet.getRow(1).values);
    if (!headerColumns.accountName || !headerColumns.fullName) {
      throw new BadRequestException(
        'Thiếu cột mã tài khoản hoặc họ và tên. Hãy tải và sử dụng tệp mẫu',
      );
    }

    const candidates: ImportCandidate[] = [];
    const errors: ImportUserErrorDto[] = [];
    const accountNamesInFile = new Set<string>();
    let totalRows = 0;

    for (let rowNumber = 2; rowNumber <= worksheet.rowCount; rowNumber += 1) {
      const row = worksheet.getRow(rowNumber);
      if (!this.rowHasImportData(row, headerColumns)) continue;

      totalRows += 1;
      if (totalRows > MAX_IMPORT_ROWS) {
        throw new BadRequestException(
          `Mỗi lần chỉ được import tối đa ${MAX_IMPORT_ROWS} tài khoản`,
        );
      }

      const parsed = this.parseImportCandidate(row, rowNumber, headerColumns, dto.role);
      if (parsed.error) {
        errors.push(parsed.error);
        continue;
      }

      const candidate = parsed.candidate!;
      if (accountNamesInFile.has(candidate.accountName)) {
        errors.push({
          row: rowNumber,
          accountName: candidate.accountName,
          message: 'Mã tài khoản bị trùng trong tệp Excel',
        });
        continue;
      }

      accountNamesInFile.add(candidate.accountName);
      candidates.push(candidate);
    }

    if (totalRows === 0) {
      throw new BadRequestException('Tệp Excel không có dữ liệu tài khoản');
    }

    const existingAccountNames = new Set<string>();
    for (let offset = 0; offset < candidates.length; offset += ACCOUNT_LOOKUP_BATCH_SIZE) {
      const accountNames = candidates
        .slice(offset, offset + ACCOUNT_LOOKUP_BATCH_SIZE)
        .map((candidate) => candidate.accountName);
      const existingUsers = await this.usersRepository.findByAccountNames(accountNames);
      existingUsers.forEach((user) => existingAccountNames.add(user.accountName));
    }

    const candidatesToCreate = candidates.filter((candidate) => {
      if (!existingAccountNames.has(candidate.accountName)) return true;
      errors.push({
        row: candidate.row,
        accountName: candidate.accountName,
        message: 'Tên tài khoản đã tồn tại',
      });
      return false;
    });
    let createdCount = 0;

    if (candidatesToCreate.length > 0) {
      const passwordHash = await this.getConfiguredPasswordHash(dto.role);
      for (let offset = 0; offset < candidatesToCreate.length; offset += IMPORT_BATCH_SIZE) {
        const batch = candidatesToCreate.slice(offset, offset + IMPORT_BATCH_SIZE);
        const results = await Promise.all(
          batch.map(async (candidate) => {
            try {
              await this.usersRepository.create({
                fullName: candidate.fullName,
                accountName: candidate.accountName,
                passwordHash,
                role: dto.role,
                status: UserStatus.ACTIVE,
                phoneNumber: candidate.phoneNumber,
                email: candidate.email,
                gender: candidate.gender,
                birthday: candidate.birthday,
                provinceCity: candidate.provinceCity,
                specificAddress: candidate.specificAddress,
                cccd: candidate.cccd,
                degree: candidate.degree,
                issueDate: candidate.issueDate,
                joinDate: candidate.joinDate,
                course: candidate.course,
                grade: candidate.grade,
                ...this.auditActor(actor),
              });
              return true;
            } catch {
              errors.push({
                row: candidate.row,
                accountName: candidate.accountName,
                message: 'Không thể tạo tài khoản hoặc tên tài khoản đã tồn tại',
              });
              return false;
            }
          }),
        );
        createdCount += results.filter(Boolean).length;
      }
    }

    errors.sort((left, right) => left.row - right.row);
    return {
      totalRows,
      createdCount,
      failedCount: errors.length,
      errors,
    };
  }

  async createImportTemplate(
    role: UserRole.TEACHER | UserRole.STUDENT | UserRole.PARENT,
  ): Promise<Buffer> {
    const workbook = new Workbook();
    const worksheet = workbook.addWorksheet(
      role === UserRole.TEACHER
        ? 'Giáo viên'
        : role === UserRole.PARENT
          ? 'Phụ huynh'
          : 'Sinh viên',
    );

    if (role === UserRole.TEACHER) {
      worksheet.columns = [
        { header: 'TEACHER_CODE', key: 'accountName', width: 18 },
        { header: 'TEACHER_NAME', key: 'fullName', width: 30 },
        { header: 'PHONE_NUMBER', key: 'phoneNumber', width: 18 },
        { header: 'EMAIL', key: 'email', width: 28 },
        { header: 'GENDER', key: 'gender', width: 12 },
        { header: 'BIRTHDAY', key: 'birthday', width: 16 },
        { header: 'PROVINCE_CITY', key: 'provinceCity', width: 22 },
        { header: 'SPECIFIC_ADDRESS', key: 'specificAddress', width: 40 },
        { header: 'CCCD', key: 'cccd', width: 18 },
        { header: 'DEGREE', key: 'degree', width: 18 },
        { header: 'ISSUE_DATE', key: 'issueDate', width: 16 },
        { header: 'JOIN_DATE', key: 'joinDate', width: 16 },
      ];
    } else if (role === UserRole.STUDENT) {
      worksheet.columns = [
        { header: 'STUDENT_CODE', key: 'accountName', width: 18 },
        { header: 'STUDENT_NAME', key: 'fullName', width: 30 },
        { header: 'BIRTHDAY', key: 'birthday', width: 16 },
        { header: 'GENDER', key: 'gender', width: 12 },
        { header: 'PROVINCE_CITY', key: 'provinceCity', width: 22 },
        { header: 'SPECIFIC_ADDRESS', key: 'specificAddress', width: 40 },
        { header: 'CCCD', key: 'cccd', width: 18 },
        { header: 'EMAIL', key: 'email', width: 32 },
        { header: 'PHONE_NUMBER', key: 'phoneNumber', width: 18 },
        { header: 'COURSE', key: 'course', width: 16 },
        { header: 'GRADE', key: 'grade', width: 12 },
      ];
    } else {
      worksheet.columns = [
        { header: 'PARENT_CODE', key: 'accountName', width: 18 },
        { header: 'PARENT_NAME', key: 'fullName', width: 30 },
        { header: 'PHONE_NUMBER', key: 'phoneNumber', width: 18 },
        { header: 'EMAIL', key: 'email', width: 30 },
        { header: 'GENDER', key: 'gender', width: 12 },
        { header: 'BIRTHDAY', key: 'birthday', width: 16 },
      ];
    }
    worksheet.getRow(1).font = { bold: true, color: { argb: 'FFFFFFFF' } };
    worksheet.getRow(1).fill = {
      type: 'pattern',
      pattern: 'solid',
      fgColor: { argb: 'FF2269EF' },
    };
    worksheet.views = [{ state: 'frozen', ySplit: 1 }];
    worksheet.autoFilter = {
      from: { row: 1, column: 1 },
      to: { row: 1, column: worksheet.columnCount },
    };
    ['accountName', 'phoneNumber', 'cccd'].forEach((key) => {
      worksheet.getColumn(key).numFmt = '@';
    });
    ['birthday', 'issueDate', 'joinDate'].forEach((key) => {
      const column = worksheet.columns.find((item) => item.key === key);
      if (column) column.numFmt = 'dd/mm/yyyy';
    });
    if (role === UserRole.STUDENT) {
      worksheet.getColumn('course').numFmt = '@';
      worksheet.getColumn('grade').numFmt = '@';
    }

    const buffer = await workbook.xlsx.writeBuffer();
    return Buffer.from(buffer);
  }

  async exportUsers(query: ListUsersQueryDto): Promise<Buffer> {
    this.validateDateRange(query);
    const users = await this.usersRepository.findForExport(query);
    const workbook = new Workbook();
    const worksheet = workbook.addWorksheet('Tài khoản');
    worksheet.columns = [
      { header: 'Tên đăng nhập', key: 'accountName', width: 24 },
      { header: 'Họ và tên', key: 'fullName', width: 32 },
      { header: 'Số điện thoại', key: 'phoneNumber', width: 18 },
      { header: 'Email', key: 'email', width: 30 },
      { header: 'Giới tính', key: 'gender', width: 12 },
      { header: 'Ngày sinh', key: 'birthday', width: 16 },
      { header: 'Tỉnh/thành phố', key: 'provinceCity', width: 22 },
      { header: 'Địa chỉ cụ thể', key: 'specificAddress', width: 40 },
      { header: 'CCCD', key: 'cccd', width: 18 },
      { header: 'Bằng cấp', key: 'degree', width: 18 },
      { header: 'Ngày cấp CCCD', key: 'issueDate', width: 18 },
      { header: 'Ngày vào làm', key: 'joinDate', width: 18 },
      { header: 'Niên khóa', key: 'course', width: 16 },
      { header: 'Khối/lớp', key: 'grade', width: 14 },
      { header: 'Vai trò', key: 'role', width: 16 },
      { header: 'Trạng thái', key: 'status', width: 20 },
      { header: 'Ngày tạo', key: 'createdAt', width: 22 },
      { header: 'Cập nhật bởi', key: 'updatedByAccountName', width: 22 },
      { header: 'Cập nhật lúc', key: 'updatedByAt', width: 22 },
      { header: 'Lần đăng nhập cuối', key: 'lastLoginAt', width: 24 },
    ];
    users.forEach((user) => {
      worksheet.addRow({
        fullName: user.fullName,
        accountName: user.accountName,
        phoneNumber: user.phoneNumber,
        email: user.email,
        gender: user.gender,
        birthday: user.birthday,
        provinceCity: user.provinceCity,
        specificAddress: user.specificAddress,
        cccd: user.cccd,
        degree: user.degree,
        issueDate: user.issueDate,
        joinDate: user.joinDate,
        course: user.course,
        grade: user.grade,
        role: user.role,
        status: user.status,
        createdAt: user.createdAt,
        updatedByAccountName: user.updatedByAccountName,
        updatedByAt: user.updatedByAt,
        lastLoginAt: user.lastLoginAt,
      });
    });
    worksheet.getRow(1).font = { bold: true, color: { argb: 'FFFFFFFF' } };
    worksheet.getRow(1).fill = {
      type: 'pattern',
      pattern: 'solid',
      fgColor: { argb: 'FF2269EF' },
    };
    worksheet.views = [{ state: 'frozen', ySplit: 1 }];
    worksheet.getColumn('accountName').numFmt = '@';
    worksheet.getColumn('phoneNumber').numFmt = '@';
    worksheet.getColumn('cccd').numFmt = '@';
    worksheet.getColumn('course').numFmt = '@';
    worksheet.getColumn('grade').numFmt = '@';
    worksheet.getColumn('birthday').numFmt = 'dd/mm/yyyy';
    worksheet.getColumn('issueDate').numFmt = 'dd/mm/yyyy';
    worksheet.getColumn('joinDate').numFmt = 'dd/mm/yyyy';
    worksheet.getColumn('createdAt').numFmt = 'dd/mm/yyyy hh:mm';
    worksheet.getColumn('updatedByAt').numFmt = 'dd/mm/yyyy hh:mm';
    worksheet.getColumn('lastLoginAt').numFmt = 'dd/mm/yyyy hh:mm';

    const buffer = await workbook.xlsx.writeBuffer();
    return Buffer.from(buffer);
  }

  async update(id: string, dto: UpdateUserDto, actor: AuthenticatedUser): Promise<UserResponseDto> {
    const currentUser = await this.getUserOrThrow(id);
    const accountName = dto.accountName ? this.normalizeAccountName(dto.accountName) : undefined;
    if (accountName && accountName !== currentUser.accountName) {
      const userWithAccountName = await this.usersRepository.findByAccountName(accountName);
      if (userWithAccountName) {
        throw new ConflictException('Tên tài khoản đã tồn tại');
      }
    }
    const updated = await this.usersRepository.update(id, {
      ...(dto.fullName !== undefined ? { fullName: dto.fullName.trim() } : {}),
      ...(accountName !== undefined ? { accountName } : {}),
      ...(dto.avatarUrl !== undefined ? { avatarUrl: dto.avatarUrl } : {}),
      ...(dto.phoneNumber !== undefined ? { phoneNumber: dto.phoneNumber } : {}),
      ...(dto.email !== undefined ? { email: dto.email } : {}),
      ...(dto.gender !== undefined ? { gender: dto.gender } : {}),
      ...(dto.birthday !== undefined
        ? { birthday: dto.birthday ? new Date(dto.birthday) : null }
        : {}),
      ...this.auditActor(actor),
    });
    return UserResponseDto.fromRecord(updated);
  }

  async updateStatus(
    actor: AuthenticatedUser,
    id: string,
    status: UserStatus,
  ): Promise<UserResponseDto> {
    await this.getUserOrThrow(id);
    if (actor.id === id && status !== UserStatus.ACTIVE) {
      throw new BadRequestException('ADMIN không thể tự khóa hoặc vô hiệu hóa tài khoản của mình');
    }
    const updated = await this.usersRepository.updateStatusAndRevokeSessions(
      id,
      status,
      new Date(),
      this.auditActor(actor),
    );
    return UserResponseDto.fromRecord(updated);
  }

  async updateRole(actor: AuthenticatedUser, id: string, role: UserRole): Promise<UserResponseDto> {
    const user = await this.getUserOrThrow(id);
    if (actor.id === id && user.role === UserRole.ADMIN && role !== UserRole.ADMIN) {
      throw new BadRequestException('ADMIN không thể tự hạ quyền tài khoản của chính mình');
    }
    return UserResponseDto.fromRecord(
      await this.usersRepository.updateRole(id, role, this.auditActor(actor)),
    );
  }

  async getChildrenForParent(parentId: string): Promise<UserResponseDto[]> {
    const parent = await this.getUserOrThrow(parentId);
    if (parent.role !== UserRole.PARENT) {
      throw new NotFoundException('Không tìm thấy tài khoản phụ huynh');
    }
    const children = await this.usersRepository.findChildrenByParentId(parentId);
    return children.map((student) => UserResponseDto.forTeacherStudentView(
      UserResponseDto.fromRecord(student),
    ));
  }

  async listParentStudentLinks(
    query: ListParentStudentLinksQueryDto,
  ): Promise<ParentStudentLinksPageResponseDto> {
    const result = await this.usersRepository.findParentStudentLinks(query);
    return {
      items: result.items.map((link) => ({
        id: link.id,
        parent: UserResponseDto.fromRecord(link.parent),
        student: UserResponseDto.forTeacherStudentView(UserResponseDto.fromRecord(link.student)),
        status: link.status,
        relationshipType: link.relationshipType,
        note: link.note,
        approvedAt: link.approvedAt,
        revokedAt: link.revokedAt,
        createdAt: link.createdAt,
      })),
      meta: {
        page: query.page,
        limit: query.limit,
        total: result.total,
        totalPages: Math.ceil(result.total / query.limit),
      },
    };
  }

  async getParentLinkSettings() {
    const settings = await this.usersRepository.findParentLinkSettings();
    return {
      requireApproval: settings?.requireApproval ?? false,
      updatedAt: settings?.updatedAt ?? null,
    };
  }

  async updateParentLinkSettings(dto: UpdateParentLinkSettingsDto, actor: AuthenticatedUser) {
    return this.usersRepository.upsertParentLinkSettings(dto.requireApproval, actor.id);
  }

  async createParentStudentLinks(dto: CreateParentStudentLinksDto, actor: AuthenticatedUser) {
    const [parent, ...students] = await Promise.all([
      this.getUserOrThrow(dto.parentId),
      ...dto.studentIds.map((studentId) => this.getUserOrThrow(studentId)),
    ]);
    if (parent.role !== UserRole.PARENT || parent.status !== UserStatus.ACTIVE) {
      throw new BadRequestException('Phụ huynh phải là tài khoản đang hoạt động');
    }
    if (students.some((student) => student.role !== UserRole.STUDENT || student.status !== UserStatus.ACTIVE)) {
      throw new BadRequestException('Mỗi học sinh phải là tài khoản học sinh đang hoạt động');
    }
    const settings = await this.getParentLinkSettings();
    const result = await this.usersRepository.createParentStudentLinks({
      parentId: dto.parentId,
      studentIds: dto.studentIds,
      relationshipType: dto.relationshipType,
      note: dto.note?.trim() || undefined,
      status: settings.requireApproval ? 'PENDING' : 'ACTIVE',
      actorId: actor.id,
    });
    return { ...result, status: settings.requireApproval ? 'PENDING' : 'ACTIVE' };
  }

  async approveParentStudentLink(parentId: string, studentId: string, actor: AuthenticatedUser) {
    const changed = await this.usersRepository.updateParentStudentLinkStatus(
      parentId, studentId, 'ACTIVE', actor.id,
    );
    if (!changed) throw new ConflictException('Liên kết không ở trạng thái chờ duyệt');
  }

  async rejectParentStudentLink(parentId: string, studentId: string, actor: AuthenticatedUser) {
    const changed = await this.usersRepository.updateParentStudentLinkStatus(
      parentId, studentId, 'REJECTED', actor.id,
    );
    if (!changed) throw new ConflictException('Liên kết không ở trạng thái chờ duyệt');
  }

  async updateParentStudentLink(parentId: string, studentId: string, dto: UpdateParentStudentLinkDto, actor: AuthenticatedUser) {
    const changed = await this.usersRepository.updateParentStudentLinkMetadata(parentId, studentId, dto.relationshipType, dto.note?.trim() || undefined, actor.id);
    if (!changed) throw new NotFoundException('Không tìm thấy liên kết phụ huynh – học sinh');
  }

  async unlinkParentFromStudent(parentId: string, studentId: string, actor: AuthenticatedUser): Promise<void> {
    const changed = await this.usersRepository.updateParentStudentLinkStatus(
      parentId, studentId, 'REVOKED', actor.id,
    );
    if (!changed) throw new ConflictException('Liên kết không còn hiệu lực để hủy');
  }

  private auditActor(actor: AuthenticatedUser) {
    return {
      updatedById: actor.id,
      updatedByAccountName: actor.accountName,
      updatedByAt: new Date(),
    };
  }

  private async getUserOrThrow(id: string) {
    const user = await this.usersRepository.findById(id);
    if (!user) {
      throw new NotFoundException('Không tìm thấy người dùng');
    }
    return user;
  }

  private normalizeAccountName(accountName: string): string {
    return accountName.trim().toLowerCase();
  }

  private resolveImportColumns(values: unknown): ImportColumns {
    const columns: ImportColumns = {};
    const cells = Array.isArray(values) ? values : [];
    const aliases: Record<keyof ImportColumns, Set<string>> = {
      accountName: new Set([
        'teachercode',
        'studentcode',
        'parentcode',
        'magiaovien',
        'masinhvien',
        'ma',
        'code',
        'accountname',
        'tendangnhap',
      ]),
      fullName: new Set([
        'teachername',
        'studentname',
        'parentname',
        'hovaten',
        'hoten',
        'fullname',
        'tengiaovien',
        'tensinhvien',
      ]),
      phoneNumber: new Set(['phonenumber', 'sodienthoai', 'dienthoai', 'phone']),
      email: new Set(['email']),
      gender: new Set(['gender', 'gioitinh']),
      birthday: new Set(['birthday', 'dateofbirth', 'ngaysinh']),
      provinceCity: new Set(['provincecity', 'tinhthanhpho', 'tinh', 'thanhpho']),
      specificAddress: new Set(['specificaddress', 'diachicuthe', 'diachi', 'address']),
      cccd: new Set(['cccd', 'cancuoccongdan', 'citizenid']),
      degree: new Set(['degree', 'bangcap', 'hocvi']),
      issueDate: new Set(['issuedate', 'ngaycap']),
      joinDate: new Set(['joindate', 'ngayvaolam', 'ngaythamgia']),
      course: new Set(['course', 'nienkhoa', 'khoahoc']),
      grade: new Set(['grade', 'khoi', 'lop']),
    };

    for (let column = 1; column < cells.length; column += 1) {
      const header = this.normalizeHeader(String(cells[column] ?? ''));
      for (const [field, fieldAliases] of Object.entries(aliases) as Array<
        [keyof ImportColumns, Set<string>]
      >) {
        if (!columns[field] && fieldAliases.has(header)) {
          columns[field] = column;
          break;
        }
      }
    }
    return columns;
  }

  private rowHasImportData(row: Row, columns: ImportColumns): boolean {
    const columnNumbers = Object.values(columns) as Array<number | undefined>;
    return columnNumbers.some((column) =>
      column ? this.getCellText(row.getCell(column)).length > 0 : false,
    );
  }

  private parseImportCandidate(
    row: Row,
    rowNumber: number,
    columns: ImportColumns,
    role: UserRole.TEACHER | UserRole.STUDENT | UserRole.PARENT,
  ): { candidate?: ImportCandidate; error?: ImportUserErrorDto } {
    const accountName = this.normalizeAccountName(this.readText(row, columns.accountName));
    const fullName = this.readText(row, columns.fullName);
    if (!accountName) {
      return { error: { row: rowNumber, message: 'Mã tài khoản không được để trống' } };
    }
    if (!ACCOUNT_NAME_REGEX.test(accountName)) {
      return { error: { row: rowNumber, accountName, message: ACCOUNT_NAME_MESSAGE } };
    }
    if (fullName.length < 2 || fullName.length > 150) {
      return {
        error: { row: rowNumber, accountName, message: 'Họ và tên phải dài từ 2 đến 150 ký tự' },
      };
    }

    const email = this.readNullableText(row, columns.email);
    if (email && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) {
      return { error: { row: rowNumber, accountName, message: 'Email không hợp lệ' } };
    }

    const genderResult = this.parseGender(this.readNullableText(row, columns.gender));
    if (genderResult.error) {
      return { error: { row: rowNumber, accountName, message: genderResult.error } };
    }

    const birthdayResult = this.parseDateCell(row, columns.birthday, 'Ngày sinh');
    if (birthdayResult.error) {
      return { error: { row: rowNumber, accountName, message: birthdayResult.error } };
    }
    const issueDateResult = this.parseDateCell(row, columns.issueDate, 'Ngày cấp CCCD');
    if (issueDateResult.error) {
      return { error: { row: rowNumber, accountName, message: issueDateResult.error } };
    }
    const joinDateResult = this.parseDateCell(row, columns.joinDate, 'Ngày vào làm');
    if (joinDateResult.error) {
      return { error: { row: rowNumber, accountName, message: joinDateResult.error } };
    }

    const phoneNumber = this.readNullableText(row, columns.phoneNumber);
    if (phoneNumber && (phoneNumber.length > 20 || !/^\+?[0-9 .()-]+$/.test(phoneNumber))) {
      return { error: { row: rowNumber, accountName, message: 'Số điện thoại không hợp lệ' } };
    }
    const cccd = this.readNullableText(row, columns.cccd);
    if (cccd && !/^\d{9,20}$/.test(cccd)) {
      return {
        error: { row: rowNumber, accountName, message: 'CCCD phải gồm từ 9 đến 20 chữ số' },
      };
    }

    return {
      candidate: {
        row: rowNumber,
        accountName,
        fullName,
        phoneNumber,
        email: email?.toLowerCase() ?? null,
        gender: genderResult.value,
        birthday: birthdayResult.value,
        provinceCity: this.readLimitedText(row, columns.provinceCity, 150),
        specificAddress: this.readLimitedText(row, columns.specificAddress, 500),
        cccd,
        degree: role === UserRole.TEACHER ? this.readLimitedText(row, columns.degree, 100) : null,
        issueDate: role === UserRole.TEACHER ? issueDateResult.value : null,
        joinDate: role === UserRole.TEACHER ? joinDateResult.value : null,
        course: role === UserRole.STUDENT ? this.readLimitedText(row, columns.course, 50) : null,
        grade: role === UserRole.STUDENT ? this.readLimitedText(row, columns.grade, 30) : null,
      },
    };
  }

  private parseGender(value: string | null): { value: string | null; error?: string } {
    if (!value) return { value: null };
    const normalized = this.normalizeHeader(value);
    if (normalized === 'm' || normalized === 'male' || normalized === 'nam') {
      return { value: 'M' };
    }
    if (normalized === 'f' || normalized === 'female' || normalized === 'nu') {
      return { value: 'F' };
    }
    return { value: null, error: 'Giới tính chỉ nhận M/F hoặc Nam/Nữ' };
  }

  private parseDateCell(
    row: Row,
    column: number | undefined,
    label: string,
  ): { value: Date | null; error?: string } {
    if (!column) return { value: null };
    const cell = row.getCell(column);
    const text = this.getCellText(cell);
    if (!text) return { value: null };

    let date: Date | null = null;
    if (cell.value instanceof Date) {
      date = new Date(
        Date.UTC(cell.value.getUTCFullYear(), cell.value.getUTCMonth(), cell.value.getUTCDate()),
      );
    } else if (typeof cell.value === 'number') {
      date = new Date(Date.UTC(1899, 11, 30) + Math.floor(cell.value) * 86_400_000);
    } else {
      const match = text.match(/^(\d{1,4})[/.-](\d{1,2})[/.-](\d{1,4})$/);
      if (match) {
        const first = Number(match[1]);
        const middle = Number(match[2]);
        const last = Number(match[3]);
        const year = match[1].length === 4 ? first : last;
        const month = middle;
        const day = match[1].length === 4 ? last : first;
        const candidate = new Date(Date.UTC(year, month - 1, day));
        if (
          candidate.getUTCFullYear() === year &&
          candidate.getUTCMonth() === month - 1 &&
          candidate.getUTCDate() === day
        ) {
          date = candidate;
        }
      }
    }

    if (!date || Number.isNaN(date.getTime())) {
      return { value: null, error: `${label} không hợp lệ, cần theo định dạng dd/mm/yyyy` };
    }
    const year = date.getUTCFullYear();
    if (year < 1900 || year > 2100) {
      return { value: null, error: `${label} không hợp lệ` };
    }
    return { value: date };
  }

  private readText(row: Row, column: number | undefined): string {
    return column ? this.getCellText(row.getCell(column)) : '';
  }

  private readNullableText(row: Row, column: number | undefined): string | null {
    return this.readText(row, column) || null;
  }

  private readLimitedText(row: Row, column: number | undefined, maxLength: number): string | null {
    const value = this.readNullableText(row, column);
    return value ? value.slice(0, maxLength) : null;
  }

  private getCellText(cell: Cell): string {
    return cell.text.trim();
  }

  private normalizeHeader(value: string): string {
    return value
      .normalize('NFD')
      .replace(/[\u0300-\u036f]/g, '')
      .replace(/đ/g, 'd')
      .replace(/Đ/g, 'D')
      .toLowerCase()
      .replace(/[^a-z0-9]/g, '');
  }

  private validateDateRange(query: ListUsersQueryDto): void {
    if (query.createdFrom && query.createdTo && query.createdFrom > query.createdTo) {
      throw new BadRequestException('Ngày bắt đầu không được sau ngày kết thúc');
    }
  }
}

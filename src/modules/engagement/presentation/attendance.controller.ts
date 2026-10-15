import { Body, Controller, Get, Param, Post, Put, Query } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { ParseObjectIdPipe } from '../../../common/pipes/parse-object-id.pipe';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { AttendanceHistoryQueryDto, AttendanceSessionsQueryDto, AttendanceVersionDto, CreateAttendanceSessionDto,
  ReopenAttendanceDto, SaveAttendanceMarksDto } from '../application/dto/attendance.dto';
import { AttendanceService } from '../application/services/attendance.service';

const result = async <T>(value: Promise<T>) => ({ message: 'Đã tải dữ liệu điểm danh', data: await value });

@ApiTags('Attendance sessions')
@ApiBearerAuth('access-token')
@Controller()
export class AttendanceController {
  constructor(private readonly attendance: AttendanceService) {}

  @Get('attendance/classes/:classId/sessions')
  list(@Param('classId', ParseObjectIdPipe) classId: string,
    @Query() query: AttendanceSessionsQueryDto, @CurrentUser() actor: AuthenticatedUser) {
    return result(this.attendance.list(classId, query, actor));
  }

  @Post('attendance/classes/:classId/sessions')
  create(@Param('classId', ParseObjectIdPipe) classId: string,
    @Body() dto: CreateAttendanceSessionDto, @CurrentUser() actor: AuthenticatedUser) {
    return result(this.attendance.create(classId, dto, actor));
  }

  @Get('attendance/sessions/:id')
  detail(@Param('id', ParseObjectIdPipe) id: string, @CurrentUser() actor: AuthenticatedUser) {
    return result(this.attendance.detail(id, actor));
  }

  @Post('attendance/sessions/:id/open')
  open(@Param('id', ParseObjectIdPipe) id: string, @Body() dto: AttendanceVersionDto, @CurrentUser() actor: AuthenticatedUser) {
    return result(this.attendance.open(id, actor, dto));
  }

  @Put('attendance/sessions/:id/records')
  save(@Param('id', ParseObjectIdPipe) id: string, @Body() dto: SaveAttendanceMarksDto,
    @CurrentUser() actor: AuthenticatedUser) {
    return result(this.attendance.save(id, dto, actor));
  }

  @Post('attendance/sessions/:id/finalize')
  finalize(@Param('id', ParseObjectIdPipe) id: string, @Body() dto: AttendanceVersionDto, @CurrentUser() actor: AuthenticatedUser) {
    return result(this.attendance.finalize(id, actor, dto));
  }

  @Post('attendance/sessions/:id/reopen')
  reopen(@Param('id', ParseObjectIdPipe) id: string, @Body() dto: ReopenAttendanceDto,
    @CurrentUser() actor: AuthenticatedUser) {
    return result(this.attendance.reopen(id, dto, actor));
  }

  @Get('attendance/sessions/:id/audit')
  audit(@Param('id', ParseObjectIdPipe) id: string, @CurrentUser() actor: AuthenticatedUser) {
    return result(this.attendance.audit(id, actor));
  }

  @Get('attendance/me')
  mine(@Query() query: AttendanceHistoryQueryDto, @CurrentUser() actor: AuthenticatedUser) {
    return result(this.attendance.mine(actor, query));
  }

  @Get('attendance/children/:studentId')
  child(@Param('studentId', ParseObjectIdPipe) studentId: string,
    @Query() query: AttendanceHistoryQueryDto, @CurrentUser() actor: AuthenticatedUser) {
    return result(this.attendance.child(actor, studentId, query));
  }
}

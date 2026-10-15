import { Controller, Get, Query } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { Matches } from 'class-validator';
import { CurrentUser } from '../../common/decorators/current-user.decorator';
import { AuthenticatedUser } from '../../common/interfaces/authenticated-user.interface';
import { CalendarService } from './calendar.service';

export class StudentCalendarQueryDto {
  @Matches(/^\d{4}-\d{2}-\d{2}$/) from!: string;
  @Matches(/^\d{4}-\d{2}-\d{2}$/) to!: string;
}

@ApiTags('Student calendar')
@ApiBearerAuth('access-token')
@Controller('student/calendar')
export class CalendarController {
  constructor(private readonly service: CalendarService) {}

  @Get()
  async list(@CurrentUser() actor: AuthenticatedUser, @Query() query: StudentCalendarQueryDto) {
    return { message: 'Đã tải lịch học tập',
      data: await this.service.studentCalendar(actor, query.from, query.to) };
  }
}

import { Module } from '@nestjs/common';
import { PrismaModule } from '../../database/prisma.module';
import { CalendarController } from './calendar.controller';
import { CalendarService } from './calendar.service';

@Module({ imports: [PrismaModule], controllers: [CalendarController], providers: [CalendarService] })
export class CalendarModule {}

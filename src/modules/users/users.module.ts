import { AcademicDataModule } from '../academic-data/academic-data.module';
import { Module } from '@nestjs/common';
import { AuthModule } from '../auth/auth.module';
import { UsersService } from './application/services/users.service';
import { StudentOverviewService } from './application/services/student-overview.service';
import { UsersRepository } from './domain/repositories/users.repository';
import { PrismaUsersRepository } from './infrastructure/repositories/prisma-users.repository';
import { UsersController } from './presentation/users.controller';

@Module({
  imports: [AuthModule, AcademicDataModule],
  controllers: [UsersController],
  providers: [
    UsersService,
    StudentOverviewService,
    { provide: UsersRepository, useClass: PrismaUsersRepository },
  ],
})
export class UsersModule {}

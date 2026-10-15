import { Module } from '@nestjs/common';
import { PrismaModule } from '../../database/prisma.module';
import { AcademicDataModule } from '../academic-data/academic-data.module';
import { ASSIGNMENT_CLOCK, AssignmentService } from './application/assignment.service';
import { AssignmentController } from './presentation/assignment.controller';

@Module({
  imports: [PrismaModule, AcademicDataModule],
  controllers: [AssignmentController],
  providers: [
    AssignmentService,
    { provide: ASSIGNMENT_CLOCK, useValue: { now: () => new Date() } },
  ],
  exports: [AssignmentService],
})
export class AssignmentsModule {}

import { InternalResultsService } from './application/services/internal-results.service';
import { Module } from '@nestjs/common';
import { PrismaModule } from '../../database/prisma.module';
import { AcademicDataController } from './presentation/academic-data.controller';
import { AcademicDataService } from './application/services/academic-data.service';
import { S3StorageService } from './infrastructure/s3-storage.service';
import { GradebookController } from './presentation/gradebook.controller';
import { GradebookService } from './application/services/gradebook.service';
import { UnifiedGradebookService } from './application/services/unified-gradebook.service';
import { ContentService } from './application/services/content.service';
import { ContentController } from './presentation/content.controller';
import { ProgressService } from './application/services/progress.service';
import { ProgressController } from './presentation/progress.controller';

@Module({
  imports: [PrismaModule],
  controllers: [AcademicDataController, GradebookController, ContentController, ProgressController],
  providers: [InternalResultsService, AcademicDataService, S3StorageService, GradebookService, UnifiedGradebookService, ContentService, ProgressService],
  exports: [InternalResultsService, S3StorageService, ContentService, UnifiedGradebookService, ProgressService],
})
export class AcademicDataModule {}

import { Injectable } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { StudyCoachCapabilitiesResponseDto } from '../dto/study-coach-read.dto';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';

@Injectable()
export class StudyCoachCapabilityService {
  constructor(
    private readonly config: ConfigService,
    private readonly ownership: StudyCoachOwnershipService,
  ) {}

  get(user: AuthenticatedUser): StudyCoachCapabilitiesResponseDto {
    this.ownership.assertStudent(user);
    const enabled = () => ({ enabled: true });
    const processingEnabled = Boolean(
      this.config.get<string>('GEMINI_API_KEY')?.trim() &&
      this.config.get<string>('LLM_MODEL')?.trim() &&
      this.config.get<string>('S3_BUCKET_NAME')?.trim(),
    );
    return {
      processing: { enabled: processingEnabled },
      materials: enabled(),
      knowledgeMap: enabled(),
      flashcards: enabled(),
      quiz: enabled(),
      mastery: enabled(),
      adaptiveLearning: enabled(),
      insights: {
        enabled: this.config.get<boolean>('STUDY_COACH_INSIGHTS_ENABLED', false) === true,
      },
    };
  }
}

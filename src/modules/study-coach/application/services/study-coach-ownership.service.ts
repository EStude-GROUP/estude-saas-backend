import { Injectable } from '@nestjs/common';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { assertResourceOwner, assertStudyCoachStudent } from '../../domain/study-coach-domain';

@Injectable()
export class StudyCoachOwnershipService {
  assertStudent(user: AuthenticatedUser): void {
    assertStudyCoachStudent(user);
  }

  assertOwner(user: AuthenticatedUser, ownerId: string): void {
    assertResourceOwner(user, ownerId);
  }
}

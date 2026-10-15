import { ConfigService } from '@nestjs/config';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';
import { StudyCoachCapabilityService } from './study-coach-capability.service';

const student = {
  id: '507f1f77bcf86cd799439011',
  sessionId: 'session',
  accountName: 'student',
  role: UserRole.STUDENT,
  status: UserStatus.ACTIVE,
};

function service(insightsEnabled: boolean) {
  return new StudyCoachCapabilityService(
    {
      get: jest.fn((key: string) =>
        key === 'STUDY_COACH_INSIGHTS_ENABLED' ? insightsEnabled : 'configured',
      ),
    } as unknown as ConfigService,
    new StudyCoachOwnershipService(),
  );
}

describe('StudyCoachCapabilityService', () => {
  it.each([false, true])(
    'reflects Insights=%s with a stable configuration-only shape',
    (enabled) => {
      const result = service(enabled).get(student);
      expect(result).toEqual({
        processing: { enabled: true },
        materials: { enabled: true },
        knowledgeMap: { enabled: true },
        flashcards: { enabled: true },
        quiz: { enabled: true },
        mastery: { enabled: true },
        adaptiveLearning: { enabled: true },
        insights: { enabled },
      });
      expect(JSON.stringify(result)).not.toMatch(
        /GEMINI|API_KEY|provider|secret|student|database/i,
      );
    },
  );

  it('disables new processing when provider configuration is missing', () => {
    const capability = new StudyCoachCapabilityService(
      { get: () => undefined } as unknown as ConfigService,
      new StudyCoachOwnershipService(),
    );
    expect(capability.get(student).processing).toEqual({ enabled: false });
  });

  it('keeps capability separate from authorization and rejects non-students', () => {
    expect(() => service(false).get({ ...student, role: UserRole.TEACHER })).toThrow(
      'only available to authenticated students',
    );
  });
});

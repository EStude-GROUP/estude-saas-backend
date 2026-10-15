import { UserRole } from '../enums/user-role.enum';
import { UserStatus } from '../enums/user-status.enum';

export interface AuthenticatedUser {
  id: string;
  sessionId: string;
  accountName: string;
  role: UserRole;
  status: UserStatus;
  requiresFirstLoginSetup?: boolean;
  permissions?: string[];
}

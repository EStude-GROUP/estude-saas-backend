import { IsBoolean } from 'class-validator';

export class UpdateParentLinkSettingsDto {
  @IsBoolean()
  requireApproval!: boolean;
}


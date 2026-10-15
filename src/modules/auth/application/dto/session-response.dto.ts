import { ApiProperty } from '@nestjs/swagger';
import { RefreshSessionRecord } from '../../../../common/interfaces/refresh-session-record.interface';

export class SessionResponseDto {
  @ApiProperty()
  id!: string;

  @ApiProperty({ nullable: true })
  userAgent!: string | null;

  @ApiProperty({ nullable: true })
  ipAddress!: string | null;

  @ApiProperty()
  expiresAt!: Date;

  @ApiProperty()
  createdAt!: Date;

  @ApiProperty()
  current!: boolean;

  static fromRecord(session: RefreshSessionRecord, currentSessionId: string): SessionResponseDto {
    return {
      id: session.id,
      userAgent: session.userAgent,
      ipAddress: session.ipAddress,
      expiresAt: session.expiresAt,
      createdAt: session.createdAt,
      current: session.id === currentSessionId,
    };
  }
}

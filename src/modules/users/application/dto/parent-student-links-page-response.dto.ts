import { ApiProperty } from '@nestjs/swagger';
import { UserResponseDto } from '../../../auth/application/dto/user-response.dto';
import { PaginationMetaDto } from './users-page-response.dto';

export class ParentStudentLinkResponseDto {
  @ApiProperty()
  id!: string;

  @ApiProperty({ type: UserResponseDto })
  parent!: UserResponseDto;

  @ApiProperty({ type: UserResponseDto })
  student!: UserResponseDto;

  @ApiProperty({ enum: ['PENDING', 'ACTIVE', 'REJECTED', 'REVOKED'] })
  status!: string;

  @ApiProperty({ enum: ['FATHER', 'MOTHER', 'GUARDIAN', 'OTHER'] })
  relationshipType!: string;

  @ApiProperty({ required: false, nullable: true })
  note!: string | null;

  @ApiProperty({ required: false, nullable: true, type: String, format: 'date-time' })
  approvedAt!: Date | null;

  @ApiProperty({ required: false, nullable: true, type: String, format: 'date-time' })
  revokedAt!: Date | null;

  @ApiProperty({ type: String, format: 'date-time' })
  createdAt!: Date;
}

export class ParentStudentLinksPageResponseDto {
  @ApiProperty({ type: [ParentStudentLinkResponseDto] })
  items!: ParentStudentLinkResponseDto[];

  @ApiProperty({ type: PaginationMetaDto })
  meta!: PaginationMetaDto;
}

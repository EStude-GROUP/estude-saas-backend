import { IsEnum, IsOptional, IsString, MaxLength } from 'class-validator';
import { ParentRelationshipTypeDto } from './create-parent-student-links.dto';

export class UpdateParentStudentLinkDto {
  @IsEnum(ParentRelationshipTypeDto)
  relationshipType!: ParentRelationshipTypeDto;

  @IsOptional()
  @IsString()
  @MaxLength(500)
  note?: string;
}

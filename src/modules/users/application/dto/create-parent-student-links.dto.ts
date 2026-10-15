import { Type } from 'class-transformer';
import { ArrayMaxSize, ArrayMinSize, ArrayUnique, IsArray, IsEnum, IsMongoId, IsOptional, IsString, MaxLength } from 'class-validator';

export enum ParentRelationshipTypeDto {
  FATHER = 'FATHER',
  MOTHER = 'MOTHER',
  GUARDIAN = 'GUARDIAN',
  OTHER = 'OTHER',
}

export class CreateParentStudentLinksDto {
  @IsMongoId()
  parentId!: string;

  @IsArray()
  @ArrayMinSize(1)
  @ArrayMaxSize(50)
  @ArrayUnique()
  @IsMongoId({ each: true })
  @Type(() => String)
  studentIds!: string[];

  @IsEnum(ParentRelationshipTypeDto)
  relationshipType: ParentRelationshipTypeDto = ParentRelationshipTypeDto.GUARDIAN;

  @IsOptional()
  @IsString()
  @MaxLength(500)
  note?: string;
}


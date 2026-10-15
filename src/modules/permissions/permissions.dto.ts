import {
  ArrayMaxSize,
  ArrayUnique,
  IsArray,
  IsInt,
  IsOptional,
  IsString,
  Matches,
  MaxLength,
  Min,
  MinLength,
} from 'class-validator';

export class RevisionDto {
  @IsInt()
  @Min(0)
  revision!: number;
}
export class SavePermissionGroupDto extends RevisionDto {
  @IsOptional()
  @IsString()
  @Matches(/^[a-zA-Z0-9-]{1,80}$/)
  id?: string;

  @IsString()
  @MinLength(2)
  @MaxLength(100)
  name!: string;

  @IsString()
  @MinLength(1)
  @MaxLength(100)
  category!: string;

  @IsArray()
  @ArrayMaxSize(200)
  @ArrayUnique()
  @IsString({ each: true })
  permissions!: string[];
}
export class AssignPermissionGroupsDto extends RevisionDto {
  // null removes the explicit assignment and restores the account-type default.
  @IsOptional()
  @IsArray()
  @ArrayMaxSize(50)
  @ArrayUnique()
  @IsString({ each: true })
  groupIds?: string[] | null;
}

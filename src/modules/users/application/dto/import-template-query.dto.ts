import { Transform } from 'class-transformer';
import { ApiProperty } from '@nestjs/swagger';
import { IsIn } from 'class-validator';
import { UserRole } from '../../../../common/enums/user-role.enum';

export class ImportTemplateQueryDto {
  @ApiProperty({ enum: [UserRole.TEACHER, UserRole.STUDENT, UserRole.PARENT] })
  @Transform(({ value }: { value: unknown }) =>
    typeof value === 'string' ? value.trim().toUpperCase() : value,
  )
  @IsIn([UserRole.TEACHER, UserRole.STUDENT, UserRole.PARENT])
  role!: UserRole.TEACHER | UserRole.STUDENT | UserRole.PARENT;
}

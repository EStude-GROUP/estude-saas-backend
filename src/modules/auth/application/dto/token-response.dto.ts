import { ApiProperty } from '@nestjs/swagger';
import { UserResponseDto } from './user-response.dto';

export class AccessTokenResponseDto {
  @ApiProperty()
  accessToken!: string;
}

export class LoginResponseDto extends AccessTokenResponseDto {
  @ApiProperty({ type: UserResponseDto })
  user!: UserResponseDto;
}

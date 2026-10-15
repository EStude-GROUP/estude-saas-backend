import { Body, Controller, Get, Param, Post, Query } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { ApplicationResponse } from '../../../common/interfaces/api-response.interface';
import { CreateClassChatUploadUrlDto, ListClassChatMessagesDto } from '../application/dto/class-chat.dto';
import { ClassChatService } from '../application/services/class-chat.service';

@ApiTags('Class chat')
@ApiBearerAuth('access-token')
@Controller('classes')
export class ClassChatController {
  constructor(private readonly classChatService: ClassChatService) {}

  @Get(':classId/chat/messages')
  async messages(@CurrentUser() user: AuthenticatedUser, @Param('classId') classId: string, @Query() query: ListClassChatMessagesDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Lấy lịch sử trò chuyện thành công', data: await this.classChatService.listMessages(user, classId, query) };
  }

  @Post(':classId/chat/attachments/upload-url')
  async createAttachmentUpload(@CurrentUser() user: AuthenticatedUser, @Param('classId') classId: string, @Body() dto: CreateClassChatUploadUrlDto): Promise<ApplicationResponse<unknown>> {
    return { message: 'Tạo URL tải tệp lên thành công', data: await this.classChatService.createUploadUrl(user, classId, dto) };
  }

  @Get('chat/attachments/:attachmentId/url')
  async attachmentUrl(@CurrentUser() user: AuthenticatedUser, @Param('attachmentId') attachmentId: string, @Query('preview') preview?: string): Promise<ApplicationResponse<unknown>> {
    return { message: 'Tạo URL truy cập tệp thành công', data: await this.classChatService.getAttachmentUrl(user, attachmentId, preview === 'true') };
  }
}

import { Body, Controller, Get, Param, Post, Query, BadRequestException, StreamableFile, UploadedFile, UseInterceptors } from '@nestjs/common';
import { FileInterceptor } from '@nestjs/platform-express';
import { ApiConsumes } from '@nestjs/swagger';
import { isMongoId } from 'class-validator';
import { CurrentUser } from '../../../common/decorators/current-user.decorator';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { InternalResultsService } from '../application/services/internal-results.service';
import { GradebookService } from '../application/services/gradebook.service';
import {
  ReviewLegacyPurposeDto,
  InternalResultsQueryDto,
  BulkSaveGradeRecordsDto,
  ConfigureGradebookDto,
  CreateManualGradeItemDto,
  GradebookScopeDto,
  MapGradeSlotDto,
  SaveGradeRecordDto,
  SaveManualStudentGradeDto,
} from '../application/dto/gradebook.dto';

@Controller('gradebooks')
export class GradebookController {
  constructor(private readonly service: GradebookService, private readonly internal: InternalResultsService) {}
  @Get()
  async getBook(@CurrentUser() actor: AuthenticatedUser, @Query() query: GradebookScopeDto) {
    return { data: await this.service.getBook(actor, query), message: 'Sổ điểm môn học' };
  }
  @Post('configure')
  async configure(@CurrentUser() actor: AuthenticatedUser, @Body() dto: ConfigureGradebookDto) {
    return { data: await this.service.configure(actor, dto), message: 'Đã lưu kế hoạch đánh giá' };
  }
  @Get(':id/import-template')
  async importTemplate(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string): Promise<StreamableFile> {
    if (!isMongoId(id)) throw new BadRequestException('Mã sổ điểm không hợp lệ');
    const buffer = await this.service.exportImportTemplate(actor, id);
    return new StreamableFile(buffer, {
      type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      disposition: 'attachment; filename="mau-nhap-diem.xlsx"',
    });
  }
  @Post(':id/import-preview')
  @UseInterceptors(FileInterceptor('file', { limits: { fileSize: 5 * 1024 * 1024 } }))
  @ApiConsumes('multipart/form-data')
  async importPreview(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id') id: string,
    @UploadedFile() file?: Express.Multer.File,
  ) {
    if (!isMongoId(id)) throw new BadRequestException('Mã sổ điểm không hợp lệ');
    return { data: await this.service.previewImport(actor, id, file), message: 'Đã kiểm tra tệp điểm' };
  }
  @Post(':id/records/bulk')
  async saveBulkRecords(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id') id: string,
    @Body() dto: BulkSaveGradeRecordsDto,
  ) {
    if (!isMongoId(id)) throw new BadRequestException('Mã sổ điểm không hợp lệ');
    return { data: await this.service.saveBulkRecords(actor, id, dto), message: 'Đã nhập điểm hàng loạt' };
  }
  @Post(':id/records')
  async saveRecord(
    @CurrentUser() actor: AuthenticatedUser,
    @Param('id') id: string,
    @Body() dto: SaveGradeRecordDto,
  ) {
    if (!isMongoId(id)) throw new BadRequestException('Mã sổ điểm không hợp lệ');
    return { data: await this.service.saveRecord(actor, id, dto), message: 'Đã lưu điểm học sinh' };
  }
  @Post(':id/items/manual')
  async createManualItem(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string, @Body() dto: CreateManualGradeItemDto) {
    if (!isMongoId(id)) throw new BadRequestException('Mã sổ điểm không hợp lệ');
    return { data: await this.service.createManualItem(actor, id, dto), message: 'Đã tạo cột điểm thủ công' };
  }
  @Post(':id/items/:itemId/grades')
  async saveManualGrade(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string,
    @Param('itemId') itemId: string, @Body() dto: SaveManualStudentGradeDto) {
    if (!isMongoId(id) || !isMongoId(itemId)) throw new BadRequestException('Mã điểm không hợp lệ');
    return { data: await this.service.saveManualGrade(actor, id, itemId, dto), message: 'Đã lưu điểm thủ công' };
  }
  @Post(':id/items/:itemId/purpose-review')
  async reviewLegacyPurpose(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string, @Param('itemId') itemId: string, @Body() dto: ReviewLegacyPurposeDto) {
    if (!isMongoId(id) || !isMongoId(itemId)) throw new BadRequestException('Mã hoạt động không hợp lệ');
    return { data: await this.service.reviewLegacyPurpose(actor, id, itemId, dto), message: 'Đã xác nhận mục đích hoạt động cũ' };
  }

  @Post(':id/items/:itemId/slot')
  async mapOfficialSlot(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string,
    @Param('itemId') itemId: string, @Body() dto: MapGradeSlotDto) {
    if (!isMongoId(id) || !isMongoId(itemId)) throw new BadRequestException('Mã điểm không hợp lệ');
    return { data: await this.service.mapOfficialSlot(actor, id, itemId, dto), message: 'Đã cập nhật cột điểm chính thức' };
  }
  @Get('students/:id/internal-results')
  async internalResults(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string, @Query() query: InternalResultsQueryDto) {
    if (id === 'me') id = actor.id;
    if (!isMongoId(id)) throw new BadRequestException('Mã học sinh không hợp lệ');
    return { data: await this.internal.report(actor, id, query), message: 'Kết quả học tập nội bộ LMS' };
  }

  @Get('students/:id')
  async studentReport(@CurrentUser() actor: AuthenticatedUser, @Param('id') id: string) {
    if (id === 'me') id = actor.id;
    if (!isMongoId(id)) throw new BadRequestException('Mã học sinh không hợp lệ');
    return { data: await this.service.studentReport(actor, id), message: 'Bảng điểm học sinh' };
  }
}

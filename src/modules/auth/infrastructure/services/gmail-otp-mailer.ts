import { Injectable, ServiceUnavailableException } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import nodemailer from 'nodemailer';

@Injectable()
export class GmailOtpMailer {
  constructor(private readonly config: ConfigService) {}

  private transport() {
    const user = this.config.get<string>('GMAIL_USER');
    const pass = this.config.get<string>('GMAIL_APP_PASSWORD')?.replace(/\s/g, '');
    if (!user || !pass)
      throw new ServiceUnavailableException('Dịch vụ gửi mã xác thực chưa được cấu hình.');
    return nodemailer.createTransport({
      service: 'gmail',
      auth: { user, pass },
      connectionTimeout: 10_000,
      greetingTimeout: 10_000,
      socketTimeout: 20_000,
      disableFileAccess: true,
      disableUrlAccess: true,
    });
  }

  assertConfigured(): void {
    this.transport().close();
  }

  async send(
    email: string,
    code: string,
    purpose: 'RESET_PASSWORD' | 'FIRST_LOGIN',
  ): Promise<void> {
    const transport = this.transport();
    try {
      await transport.sendMail({
        from: { name: 'EStude', address: this.config.getOrThrow<string>('GMAIL_USER') },
        to: email,
        subject:
          purpose === 'FIRST_LOGIN'
            ? 'EStude: Xác thực email khôi phục'
            : 'EStude: Mã đặt lại mật khẩu',
        text: `Mã xác thực EStude của bạn: ${code}\nMã có hiệu lực trong 10 phút và chỉ sử dụng một lần.\nKhông chia sẻ mã này với người khác. Nếu bạn không yêu cầu mã, hãy bỏ qua email này.`,
      });
    } catch {
      // Do not expose SMTP credentials, addresses or OTPs through exceptions/logs.
      throw new ServiceUnavailableException('Không thể gửi email xác thực. Vui lòng thử lại sau.');
    } finally {
      transport.close();
    }
  }
}

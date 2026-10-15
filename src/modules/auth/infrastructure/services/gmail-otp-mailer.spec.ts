import { ConfigService } from '@nestjs/config';
import nodemailer from 'nodemailer';
import { GmailOtpMailer } from './gmail-otp-mailer';

jest.mock('nodemailer', () => ({ __esModule: true, default: { createTransport: jest.fn() } }));

describe('GmailOtpMailer', () => {
  const transport = { sendMail: jest.fn<Promise<void>, [unknown]>(), close: jest.fn() };
  beforeEach(() => {
    jest.clearAllMocks();
    transport.sendMail.mockResolvedValue(undefined);
    (nodemailer.createTransport as jest.Mock).mockReturnValue(transport);
  });
  const mailer = () =>
    new GmailOtpMailer(
      new ConfigService({
        GMAIL_USER: 'sender@example.test',
        GMAIL_APP_PASSWORD: 'abcd efgh ijkl mnop',
      }),
    );
  it('uses Gmail App Password with explicit network timeouts and disables file/url access', async () => {
    await mailer().send('student@example.test', '123456', 'FIRST_LOGIN');
    expect(nodemailer.createTransport).toHaveBeenCalledWith({
      service: 'gmail',
      auth: { user: 'sender@example.test', pass: 'abcdefghijklmnop' },
      connectionTimeout: 10_000,
      greetingTimeout: 10_000,
      socketTimeout: 20_000,
      disableFileAccess: true,
      disableUrlAccess: true,
    });
    const message = transport.sendMail.mock.calls[0][0] as {
      to: string;
      text: string;
      subject: string;
    };
    expect(message.to).toBe('student@example.test');
    expect(message.text).toContain('123456');
    expect(message.subject).toContain('Xác thực email');
    expect(transport.close).toHaveBeenCalledTimes(1);
  });
  it('reports a sanitized error and always closes transport on SMTP failure', async () => {
    transport.sendMail.mockRejectedValue(new Error('SMTP response contains private details'));
    await expect(mailer().send('student@example.test', '123456', 'RESET_PASSWORD')).rejects.toThrow(
      'Không thể gửi email xác thực. Vui lòng thử lại sau.',
    );
    expect(transport.close).toHaveBeenCalledTimes(1);
  });
  it('allows the API to start without SMTP but refuses OTP requests until configured', () => {
    expect(() => new GmailOtpMailer(new ConfigService()).assertConfigured()).toThrow(
      'Dịch vụ gửi mã xác thực chưa được cấu hình.',
    );
    expect(nodemailer.createTransport).not.toHaveBeenCalled();
  });
});

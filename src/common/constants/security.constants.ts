import { AuthPortal } from '../enums/auth-portal.enum';

export const STRONG_PASSWORD_REGEX =
  /^(?=.*[a-z])(?=.*[A-Z])(?=.*\d)(?=.*[^A-Za-z\d])[^\s]{8,128}$/;

export const ACCOUNT_NAME_REGEX = /^[a-z0-9._-]{3,50}$/;

export const ACCOUNT_NAME_MESSAGE =
  'Tên tài khoản phải dài từ 3 đến 50 ký tự và chỉ gồm chữ cái, chữ số, dấu chấm, gạch dưới hoặc gạch ngang';

export const STRONG_PASSWORD_MESSAGE =
  'Mật khẩu phải dài từ 8 đến 128 ký tự, gồm chữ hoa, chữ thường, chữ số và ký tự đặc biệt';

export const INVALID_CREDENTIALS_MESSAGE = 'Tên tài khoản hoặc mật khẩu không chính xác';

export const REFRESH_COOKIE_NAMES: Record<AuthPortal, string> = {
  [AuthPortal.ADMIN]: 'adminRefreshToken',
  [AuthPortal.TEACHER]: 'teacherRefreshToken',
  [AuthPortal.STUDENT]: 'studentRefreshToken',
  [AuthPortal.PARENT]: 'parentRefreshToken',
};
export const REFRESH_COOKIE_PATH = '/api/v1/auth';

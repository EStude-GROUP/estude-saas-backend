export interface ApplicationResponse<T> {
  message: string;
  data: T;
}

export interface SuccessResponse<T> extends ApplicationResponse<T> {
  success: true;
  timestamp: string;
}

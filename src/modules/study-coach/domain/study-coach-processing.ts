export const STUDY_COACH_PROMPT_VERSION = 'study-coach-content-v4';
export const STUDY_COACH_SCHEMA_VERSION = '5';
export const STUDY_COACH_MAX_TOPICS = 12;
export const STUDY_COACH_MAX_CONCEPTS = 40;
export const STUDY_COACH_MAX_RELATIONS = 40;
export const STUDY_COACH_MAX_FLASHCARDS = 30;
export const STUDY_COACH_MAX_QUESTIONS = 30;
export const STUDY_COACH_MAX_SOURCE_REFERENCES = 2;
export const STUDY_COACH_DEFAULT_MAX_JOB_ATTEMPTS = 3;
export const STUDY_COACH_DEFAULT_JOB_LEASE_MS = 5 * 60_000;
export const STUDY_COACH_MAX_SOURCE_CHARACTERS = 250_000;

export type StudyCoachProcessingErrorCode =
  | 'UNSUPPORTED_FILE_TYPE'
  | 'EMPTY_DOCUMENT'
  | 'INVALID_DOCUMENT'
  | 'DOCUMENT_TOO_LARGE'
  | 'MISSING_SUBJECT'
  | 'INVALID_AI_OUTPUT'
  | 'SOURCE_REFERENCE_INVALID'
  | 'AI_TIMEOUT'
  | 'AI_RATE_LIMIT'
  | 'AI_CONFIGURATION_ERROR'
  | 'AI_REQUEST_INVALID'
  | 'TEMPORARY_PROVIDER_ERROR'
  | 'STORAGE_CONFIGURATION_ERROR'
  | 'TRANSIENT_STORAGE_ERROR'
  | 'PERSISTENCE_ERROR'
  | 'RETRY_LIMIT_EXCEEDED'
  | 'STALE_LEASE';

export function studyCoachMaxJobAttempts(): number {
  return Math.min(
    STUDY_COACH_DEFAULT_MAX_JOB_ATTEMPTS,
    positiveInteger(process.env.STUDY_COACH_JOB_MAX_ATTEMPTS, STUDY_COACH_DEFAULT_MAX_JOB_ATTEMPTS),
  );
}

export function studyCoachJobLeaseMs(): number {
  return positiveInteger(process.env.STUDY_COACH_JOB_LEASE_MS, STUDY_COACH_DEFAULT_JOB_LEASE_MS);
}

export function studyCoachRetryDelayMs(attempt: number): number {
  const base = positiveInteger(process.env.STUDY_COACH_JOB_RETRY_BASE_MS, 15_000);
  const exponential = Math.min(base * 2 ** Math.max(0, attempt - 1), 5 * 60_000);
  const jitter = Math.floor(Math.random() * Math.max(1_000, Math.floor(exponential * 0.2)));
  return exponential + jitter;
}

export function studyCoachWorkerPollMs(): number {
  return positiveInteger(process.env.STUDY_COACH_JOB_POLL_MS, 1_000);
}

export function studyCoachHeartbeatMs(): number {
  return Math.min(
    positiveInteger(process.env.STUDY_COACH_JOB_HEARTBEAT_MS, 30_000),
    Math.max(1_000, Math.floor(studyCoachJobLeaseMs() / 2)),
  );
}

export function studyCoachOperationTimeoutMs(operation: 'S3' | 'PDF' | 'GEMINI' | 'TRANSACTION') {
  const defaults = { S3: 30_000, PDF: 30_000, GEMINI: 120_000, TRANSACTION: 30_000 };
  return positiveInteger(process.env[`STUDY_COACH_${operation}_TIMEOUT_MS`], defaults[operation]);
}

function positiveInteger(value: string | undefined, fallback: number): number {
  const parsed = Number.parseInt(value ?? '', 10);
  return Number.isInteger(parsed) && parsed > 0 ? parsed : fallback;
}

export class StudyCoachProcessingError extends Error {
  constructor(
    readonly code: StudyCoachProcessingErrorCode,
    message: string,
    readonly retryable = false,
    options?: ErrorOptions,
  ) {
    super(message, options);
    this.name = 'StudyCoachProcessingError';
  }
}

export interface NormalizedDocumentPage {
  pageNumber: number;
  text: string;
  startCharacter: number;
  endCharacter: number;
}

export interface StudyCoachSourceChunk {
  chunkIndex: number;
  pageNumber: number;
  section?: string;
  content: string;
  startCharacter: number;
  endCharacter: number;
}

export interface StudyCoachGenerationProfile {
  provider: string;
  model: string;
  promptVersion: string;
  schemaVersion: string;
}

export interface StudyCoachGenerationInput {
  documentId: string;
  documentName: string;
  subjectName: string;
  contentVersion: number;
  chunks: StudyCoachSourceChunk[];
  abortSignal?: AbortSignal;
}

export interface StudyCoachGenerationResult {
  candidate: unknown;
  provider: string;
  model: string;
  usage: Record<string, number> | null;
  latencyMs: number;
}

export abstract class StudyCoachContentGenerator {
  abstract getProfile(): StudyCoachGenerationProfile;
  abstract generate(input: StudyCoachGenerationInput): Promise<StudyCoachGenerationResult>;
}

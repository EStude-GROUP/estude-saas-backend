import Joi from 'joi';

export const validationSchema = Joi.object({
  GMAIL_USER: Joi.string().email().allow('').optional(),
  GMAIL_APP_PASSWORD: Joi.string().min(16).allow('').optional(),
  AUTH_OTP_SECRET: Joi.string().min(32).allow('').optional(),
  NODE_ENV: Joi.string()
    .valid('development', 'test', 'staging', 'production')
    .default('development'),
  PORT: Joi.number().port().default(5000),
  DATABASE_URL: Joi.string()
    .uri({ scheme: ['mongodb', 'mongodb+srv'] })
    .required(),
  CORS_ORIGINS: Joi.string().default(
    'http://localhost:3000,http://localhost:3001,http://localhost:3002,http://localhost:3003',
  ),
  JWT_ISSUER: Joi.string().min(3).default('estude-api'),
  JWT_AUDIENCE: Joi.string().min(3).default('estude-web'),
  JWT_ACCESS_SECRET: Joi.string().min(32).required(),
  JWT_ACCESS_EXPIRES_IN: Joi.string().default('15m'),
  JWT_REFRESH_SECRET: Joi.string().min(32).required(),
  JWT_REFRESH_EXPIRES_IN: Joi.string().default('7d'),
  REFRESH_COOKIE_SECURE: Joi.boolean()
    .truthy('true')
    .falsy('false')
    .default(false)
    .when('NODE_ENV', { is: 'production', then: Joi.valid(true) }),
  THROTTLE_TTL_MS: Joi.number().integer().positive().default(60000),
  THROTTLE_LIMIT: Joi.number().integer().positive().default(100),
  AUTH_THROTTLE_LIMIT: Joi.number().integer().positive().default(5),
  SESSION_CLEANUP_INTERVAL_MS: Joi.number().integer().min(60000).default(3600000),
  AWS_ACCESS_KEY_ID: Joi.string().min(8).optional(),
  AWS_SECRET_ACCESS_KEY: Joi.string().min(16).optional(),
  AWS_REGION: Joi.string().default('ap-southeast-1'),
  S3_BUCKET_NAME: Joi.string().min(3).optional(),
  GEMINI_API_KEY: Joi.string().min(10).optional(),
  STUDY_COACH_INSIGHTS_ENABLED: Joi.boolean().truthy('true').falsy('false').default(false),
  STUDY_COACH_ENABLE_MUTATION_TESTS: Joi.boolean().truthy('true').falsy('false').default(false),
  STUDY_COACH_STAGING_ISOLATION_CONFIRMED: Joi.boolean()
    .truthy('true')
    .falsy('false')
    .default(false),
  STUDY_COACH_STAGING_ISOLATION_EVIDENCE: Joi.string().min(8).max(200).optional(),
  STUDY_COACH_STAGING_DATABASE: Joi.string().optional(),
  STUDY_COACH_STAGING_RUN_ID: Joi.string()
    .pattern(/^STUDY_COACH_E2E_[A-Za-z0-9_-]+$/)
    .optional(),
  STUDY_COACH_S3_SMOKE: Joi.boolean().truthy('true').falsy('false').default(false),
  STUDY_COACH_STAGING_S3_ISOLATION_CONFIRMED: Joi.boolean()
    .truthy('true')
    .falsy('false')
    .default(false),
  STUDY_COACH_STAGING_S3_BUCKET: Joi.string().optional(),
  STUDY_COACH_AI_SMOKE: Joi.boolean().truthy('true').falsy('false').default(false),
  STUDY_COACH_JOB_MAX_ATTEMPTS: Joi.number().integer().min(1).max(3).default(3),
  STUDY_COACH_JOB_LEASE_MS: Joi.number().integer().min(5000).default(300000),
  STUDY_COACH_JOB_HEARTBEAT_MS: Joi.number().integer().min(1000).default(30000),
  STUDY_COACH_JOB_POLL_MS: Joi.number().integer().min(100).default(1000),
  STUDY_COACH_JOB_RETRY_BASE_MS: Joi.number().integer().min(1000).default(15000),
  STUDY_COACH_S3_TIMEOUT_MS: Joi.number().integer().min(1000).default(30000),
  STUDY_COACH_PDF_TIMEOUT_MS: Joi.number().integer().min(1000).default(60000),
  STUDY_COACH_GEMINI_TIMEOUT_MS: Joi.number().integer().min(1000).default(120000),
  STUDY_COACH_TRANSACTION_TIMEOUT_MS: Joi.number().integer().min(1000).default(30000),
  EMBEDDING_MODEL: Joi.string().default('gemini-embedding-001'),
  EMBEDDING_DIMENSIONS: Joi.number().integer().min(128).max(3072).default(768),
  EMBEDDING_BATCH_CONCURRENCY: Joi.number().integer().min(1).max(4).default(2),
  LLM_MODEL: Joi.string().default('gemini-3.6-flash'),
  VECTOR_SEARCH_INDEX: Joi.string().default('embedding_vector_index'),
  VECTOR_SEARCH_FALLBACK: Joi.boolean().truthy('true').falsy('false').default(true),
  STUDY_MATERIAL_MATCH_THRESHOLD: Joi.number().min(0).max(1).default(0.66),
});

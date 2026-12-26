export class AppError extends Error {
  readonly code: string
  readonly status: number
  readonly details?: Record<string, unknown>

  constructor(
    code: string,
    message: string,
    status = 400,
    details?: Record<string, unknown>,
  ) {
    super(message)
    this.name = new.target.name
    this.code = code
    this.status = status
    this.details = details
  }
}

export class UnauthorizedError extends AppError {
  constructor(message = "Silakan masuk terlebih dahulu.") {
    super("UNAUTHORIZED", message, 401)
  }
}

export class ForbiddenError extends AppError {
  constructor(message = "Anda tidak memiliki izin untuk aksi ini.", details?: Record<string, unknown>) {
    super("FORBIDDEN", message, 403, details)
  }
}

export class NotFoundError extends AppError {
  constructor(message = "Data tidak ditemukan.") {
    super("NOT_FOUND", message, 404)
  }
}

export class ConflictError extends AppError {
  constructor(message: string, code = "CONFLICT", details?: Record<string, unknown>) {
    super(code, message, 409, details)
  }
}

export class ValidationError extends AppError {
  constructor(message: string, details?: Record<string, unknown>) {
    super("VALIDATION_ERROR", message, 422, details)
  }
}

export class PeriodLockedError extends AppError {
  constructor(periodCode: string) {
    super(
      "PERIOD_LOCKED",
      `Periode akuntansi ${periodCode} sedang terkunci. Posting atau pembatalan ditolak.`,
      422,
      { periodCode },
    )
  }
}

export function isAppError(err: unknown): err is AppError {
  return err instanceof AppError
}

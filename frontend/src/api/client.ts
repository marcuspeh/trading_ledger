import axios, { AxiosError } from "axios";

// Resolve the API base URL at build time via VITE_API_URL.
//
// Resolution order:
//   1. import.meta.env.VITE_API_URL — set by .env / .env.local / shell /
//      docker build-arg (see frontend/Dockerfile).
//   2. Fallback to the relative "/api" path, which works in dev via the
//      Vite proxy in vite.config.ts (which strips "/api" before forwarding
//      to the backend) and in prod via the nginx proxy.
function resolveBaseURL(): string {
  const raw = import.meta.env.VITE_API_URL;
  if (typeof raw === "string" && raw.trim().length > 0) {
    return raw.trim().replace(/\/+$/, "");
  }
  return "/api";
}

export const apiClient = axios.create({
  baseURL: resolveBaseURL(),
  timeout: 15_000,
  headers: { Accept: "application/json" },
});

/** Error envelope body from the ledger API. */
export interface ApiErrorEnvelope {
  error?: unknown;
  message?: unknown;
  details?: unknown;
}

/**
 * Typed error surfaced by every apiClient call. HTTP errors carry the backend
 * envelope `{error, message, details}`; transport errors use status 0 and
 * error "network_error".
 */
export class ApiError extends Error {
  readonly status: number;
  readonly error: string;
  readonly details: Record<string, unknown> | null;

  constructor(
    status: number,
    error: string,
    message: string,
    details: Record<string, unknown> | null = null,
  ) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.error = error;
    this.details = details;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function apiErrorFromAxiosError(err: AxiosError): ApiError {
  const response = err.response;
  const status = response?.status ?? 0;
  const data: unknown = response?.data;
  if (isRecord(data)) {
    const code =
      typeof data.error === "string" && data.error.length > 0
        ? data.error
        : status > 0
          ? "http_error"
          : "network_error";
    const message =
      typeof data.message === "string" && data.message.length > 0
        ? data.message
        : err.message || "Request failed";
    const details = isRecord(data.details) ? data.details : null;
    return new ApiError(status, code, message, details);
  }
  if (status > 0) {
    return new ApiError(
      status,
      "http_error",
      err.message || `Request failed with status ${status}`,
    );
  }
  return new ApiError(0, "network_error", err.message || "Network error");
}

apiClient.interceptors.response.use(
  (response) => response,
  (error: unknown) => {
    if (axios.isAxiosError(error)) {
      return Promise.reject(apiErrorFromAxiosError(error));
    }
    return Promise.reject(error);
  },
);

export function extractErrorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    return err.message || err.error || "Request failed";
  }
  if (axios.isAxiosError(err)) {
    return apiErrorFromAxiosError(err).message || "Request failed";
  }
  if (err instanceof Error) return err.message;
  if (typeof err === "string") return err;
  return "Unknown error";
}

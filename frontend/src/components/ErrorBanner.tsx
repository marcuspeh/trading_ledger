import type { ReactElement } from "react";
import { AlertCircle, RefreshCw } from "lucide-react";
import { cn } from "../lib/utils";

export interface ErrorBannerProps {
  message?: string | null;
  onRetry?: () => void;
  className?: string;
}

/** Inline error banner with optional retry action. Hidden when message is empty. */
export function ErrorBanner({
  message,
  onRetry,
  className,
}: ErrorBannerProps): ReactElement | null {
  if (!message) return null;
  return (
    <div
      role="alert"
      className={cn(
        "flex flex-col gap-3 rounded-lg border border-error/40 bg-error/5 px-4 py-3 text-small text-error sm:flex-row sm:items-center sm:justify-between",
        className,
      )}
    >
      <div className="flex items-start gap-2 sm:items-center">
        <AlertCircle
          className="h-4 w-4 shrink-0"
          aria-hidden="true"
        />
        <span className="break-words">{message}</span>
      </div>
      {onRetry ? (
        <button
          type="button"
          onClick={onRetry}
          className="inline-flex min-h-10 shrink-0 items-center justify-center gap-2 rounded-md border border-error bg-transparent px-3 py-2 text-small font-medium text-error transition-all duration-200 hover:-translate-y-px hover:bg-error/10 focus-visible:outline-none focus-visible:ring focus-visible:ring-[rgba(99,102,241,0.12)]"
        >
          <RefreshCw className="h-4 w-4" aria-hidden="true" />
          Retry
        </button>
      ) : null}
    </div>
  );
}

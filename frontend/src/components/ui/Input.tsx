import React, { useId } from "react";
import { cn } from "../../lib/utils";

const controlBase =
  "w-full rounded-md border bg-surface px-[14px] py-2.5 text-sm text-ink transition-colors placeholder:text-neutral focus-visible:border-primary focus-visible:outline-none focus-visible:ring focus-visible:ring-[rgba(99,102,241,0.12)] disabled:cursor-not-allowed disabled:opacity-50 read-only:cursor-not-allowed read-only:border-border read-only:bg-background read-only:text-ink-secondary";
const errorControl =
  "border-red-400 focus-visible:border-red-400 focus-visible:ring-[rgba(239,68,68,0.12)]";
const normalControl = "border-border";

interface FieldExtras {
  label?: React.ReactNode;
  hint?: React.ReactNode;
  error?: string | null;
  containerClassName?: string;
}

interface FieldShellProps {
  id: string;
  label?: React.ReactNode;
  hint?: React.ReactNode;
  error?: string | null;
  required?: boolean;
  containerClassName?: string;
  children: React.ReactNode;
}

function FieldShell({
  id,
  label,
  hint,
  error,
  required,
  containerClassName,
  children,
}: FieldShellProps): React.ReactElement {
  return (
    <div className={cn("flex w-full flex-col gap-1", containerClassName)}>
      {label ? (
        <label
          htmlFor={id}
          className="text-small font-medium text-ink"
        >
          {label}
          {required ? (
            <span className="text-error" aria-hidden="true">
              {" "}
              *
            </span>
          ) : null}
        </label>
      ) : null}
      {children}
      {error ? (
        <p id={`${id}-error`} className="text-caption text-error">
          {error}
        </p>
      ) : null}
      {hint ? (
        <p id={`${id}-hint`} className="text-caption text-ink-secondary">
          {hint}
        </p>
      ) : null}
    </div>
  );
}

function buildDescribedBy(
  id: string,
  error?: string | null,
  hint?: React.ReactNode,
): string | undefined {
  const ids: string[] = [];
  if (error) ids.push(`${id}-error`);
  if (hint) ids.push(`${id}-hint`);
  return ids.length > 0 ? ids.join(" ") : undefined;
}

export interface InputProps
  extends Omit<React.InputHTMLAttributes<HTMLInputElement>, "id">,
    FieldExtras {
  id?: string;
}

export const Input = React.forwardRef<HTMLInputElement, InputProps>(
  (
    {
      id,
      label,
      hint,
      error,
      containerClassName,
      className,
      required,
      ...props
    },
    ref,
  ) => {
    const generatedId = useId();
    const inputId = id ?? generatedId;
    const describedBy = buildDescribedBy(inputId, error, hint);
    return (
      <FieldShell
        id={inputId}
        label={label}
        hint={hint}
        error={error}
        required={required}
        containerClassName={containerClassName}
      >
        <input
          ref={ref}
          id={inputId}
          required={required}
          aria-invalid={error ? true : undefined}
          aria-describedby={describedBy}
          className={cn(
            controlBase,
            "h-10 py-2.5",
            error ? errorControl : normalControl,
            className,
          )}
          {...props}
        />
      </FieldShell>
    );
  },
);
Input.displayName = "Input";

export interface TextareaProps
  extends Omit<React.TextareaHTMLAttributes<HTMLTextAreaElement>, "id">,
    FieldExtras {
  id?: string;
}

export const Textarea = React.forwardRef<HTMLTextAreaElement, TextareaProps>(
  (
    {
      id,
      label,
      hint,
      error,
      containerClassName,
      className,
      required,
      ...props
    },
    ref,
  ) => {
    const generatedId = useId();
    const inputId = id ?? generatedId;
    const describedBy = buildDescribedBy(inputId, error, hint);
    return (
      <FieldShell
        id={inputId}
        label={label}
        hint={hint}
        error={error}
        required={required}
        containerClassName={containerClassName}
      >
        <textarea
          ref={ref}
          id={inputId}
          required={required}
          aria-invalid={error ? true : undefined}
          aria-describedby={describedBy}
          className={cn(
            controlBase,
            "min-h-20 py-2.5",
            error ? errorControl : normalControl,
            className,
          )}
          {...props}
        />
      </FieldShell>
    );
  },
);
Textarea.displayName = "Textarea";

export interface SelectProps
  extends Omit<React.SelectHTMLAttributes<HTMLSelectElement>, "id">,
    FieldExtras {
  id?: string;
}

export const Select = React.forwardRef<HTMLSelectElement, SelectProps>(
  (
    {
      id,
      label,
      hint,
      error,
      containerClassName,
      className,
      required,
      children,
      ...props
    },
    ref,
  ) => {
    const generatedId = useId();
    const inputId = id ?? generatedId;
    const describedBy = buildDescribedBy(inputId, error, hint);
    return (
      <FieldShell
        id={inputId}
        label={label}
        hint={hint}
        error={error}
        required={required}
        containerClassName={containerClassName}
      >
        <select
          ref={ref}
          id={inputId}
          required={required}
          aria-invalid={error ? true : undefined}
          aria-describedby={describedBy}
          className={cn(
            controlBase,
            "h-10 py-2.5",
            error ? errorControl : normalControl,
            className,
          )}
          {...props}
        >
          {children}
        </select>
      </FieldShell>
    );
  },
);
Select.displayName = "Select";

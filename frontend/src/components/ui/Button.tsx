import React from "react";
import { Loader2 } from "lucide-react";
import { cn } from "../../lib/utils";

export type ButtonVariant = "primary" | "secondary" | "danger" | "ghost";
export type ButtonSize = "sm" | "md" | "lg";

export interface ButtonProps
  extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  loading?: boolean;
}

const variantClasses: Record<ButtonVariant, string> = {
  primary:
    "bg-primary text-surface border border-transparent hover:bg-primary-hover hover:shadow-primary-glow",
  secondary:
    "bg-transparent text-ink border border-border hover:bg-white",
  danger:
    "bg-transparent text-error border border-error hover:bg-red-50",
  ghost:
    "bg-transparent text-ink-secondary border border-transparent hover:text-ink hover:bg-background",
};

// DESIGN.md button sizes: small 32px, medium 38px, large 44px. Medium keeps
// a 40px min height to preserve the repo's >=40px touch-target contract.
const sizeClasses: Record<ButtonSize, string> = {
  sm: "h-8 px-3 py-2 text-caption",
  md: "min-h-10 px-4 py-2.5 text-small",
  lg: "min-h-11 px-6 py-3 text-small",
};

export const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(
  (
    {
      className,
      variant = "primary",
      size = "md",
      loading = false,
      disabled,
      type = "button",
      children,
      ...props
    },
    ref,
  ) => (
    <button
      ref={ref}
      type={type}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      className={cn(
        "inline-flex items-center justify-center gap-2 rounded-md font-medium transition-all duration-200 hover:-translate-y-px focus-visible:outline-none focus-visible:ring focus-visible:ring-[rgba(99,102,241,0.12)] disabled:pointer-events-none disabled:opacity-50",
        variantClasses[variant],
        sizeClasses[size],
        className,
      )}
      {...props}
    >
      {loading ? (
        <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
      ) : null}
      {children}
    </button>
  ),
);
Button.displayName = "Button";

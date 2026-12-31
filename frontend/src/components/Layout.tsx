import type { ReactElement } from "react";
import { Link, Outlet } from "react-router-dom";
import { TrendingUp } from "lucide-react";

// App shell: header with a link back to the overview and a single main
// region. A skip-link sits at the top of the DOM for keyboard users. The
// header link and any nav controls keep >=40px touch targets for phones.
export function Layout(): ReactElement {
  return (
    <div className="flex min-h-screen flex-col bg-background">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:absolute focus:left-3 focus:top-3 focus:z-50 focus:rounded-md focus:bg-ink focus:px-3 focus:py-2 focus:text-small focus:font-medium focus:text-surface focus-visible:outline-none focus-visible:ring focus-visible:ring-[rgba(99,102,241,0.12)]"
      >
        Skip to main content
      </a>
      <header className="sticky top-0 z-40 border-b border-border bg-surface/95 backdrop-blur">
        <div className="mx-auto flex h-14 max-w-7xl items-center justify-between gap-4 px-6">
          <nav aria-label="Primary" className="flex min-w-0 items-center">
            <Link
              to="/"
              className="inline-flex min-h-10 items-center gap-2 rounded-md px-2 font-display text-body font-bold text-ink transition-colors hover:bg-background focus-visible:outline-none focus-visible:ring focus-visible:ring-[rgba(99,102,241,0.12)]"
            >
              <span
                className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-primary text-surface"
                aria-hidden="true"
              >
                <TrendingUp className="h-4 w-4" />
              </span>
              <span className="truncate">Ledger</span>
            </Link>
          </nav>
          <span className="hidden shrink-0 text-caption text-ink-secondary sm:inline">
            Times shown in ET
          </span>
        </div>
      </header>
      <main
        id="main-content"
        tabIndex={-1}
        className="mx-auto w-full max-w-7xl flex-1 px-6 py-8 focus:outline-none sm:py-12 lg:py-16"
      >
        <Outlet />
      </main>
    </div>
  );
}

import type { ReactElement } from "react";
import { Link } from "react-router-dom";
import { extractErrorMessage } from "../api/client";
import type { AccountSummary } from "../api/ledger";
import { ErrorBanner } from "../components/ErrorBanner";
import {
  ResponsiveTable,
  type ResponsiveTableColumn,
} from "../components/ResponsiveTable";
import { Button } from "../components/ui/Button";
import { usePortfolioSummary } from "../hooks/queries";
import {
  formatCurrency,
  formatNY,
  formatSignedCurrency,
  toneForNumber,
} from "../lib/format";

function StatTile({
  label,
  value,
  toneClass,
}: {
  label: string;
  value: string;
  toneClass?: string;
}): ReactElement {
  return (
    <div className="rounded-lg border border-border bg-surface px-4 py-3">
      <div className="text-overline font-medium uppercase text-ink-secondary">
        {label}
      </div>
      <div
        className={`mt-1 font-display text-subhead font-bold ${toneClass ?? "text-ink"}`}
      >
        {value}
      </div>
    </div>
  );
}

const columns: ResponsiveTableColumn<AccountSummary>[] = [
  {
    key: "account_id",
    header: "Account",
    primary: true,
    render: (row) => (
      <Link
        to={`/accounts/${encodeURIComponent(row.account_id)}`}
        className="font-medium text-primary hover:text-primary-hover hover:underline"
      >
        {row.account_id}
      </Link>
    ),
  },
  {
    key: "status",
    header: "Status",
    render: (row) => (
      <span
        className={
          row.status === "ok"
            ? "rounded-full bg-success/10 px-3 py-1 text-caption font-medium text-success"
            : "rounded-full bg-background px-3 py-1 text-caption font-medium text-ink-secondary"
        }
      >
        {row.status}
      </span>
    ),
  },
  {
    key: "net_liq",
    header: "Net liq",
    align: "right",
    render: (row) => formatCurrency(row.net_liq),
  },
  {
    key: "buying_power",
    header: "Buying power",
    align: "right",
    render: (row) => formatCurrency(row.buying_power),
  },
  {
    key: "realized_pnl",
    header: "Realized PnL",
    align: "right",
    render: (row) => (
      <span className={toneForNumber(row.realized_pnl)}>
        {formatSignedCurrency(row.realized_pnl)}
      </span>
    ),
  },
  {
    key: "unrealized_pnl",
    header: "Unrealized PnL",
    align: "right",
    render: (row) => (
      <span className={toneForNumber(row.unrealized_pnl)}>
        {formatSignedCurrency(row.unrealized_pnl)}
      </span>
    ),
  },
  {
    key: "open_orders",
    header: "Open orders",
    align: "right",
    render: (row) => row.open_orders,
  },
  {
    key: "positions",
    header: "Positions",
    align: "right",
    render: (row) => row.positions,
  },
  {
    key: "last_snapshot_at",
    header: "Last snapshot",
    render: (row) => formatNY(row.last_snapshot_at),
  },
];

export function AccountsPage(): ReactElement {
  const { data, isLoading, error, refetch } = usePortfolioSummary();
  const totals = data?.totals;

  return (
    <section className="space-y-8">
      <div className="flex items-center justify-between gap-4">
        <div>
          <h1 className="font-display text-section font-bold text-ink">
            Portfolio
          </h1>
          <p className="text-body text-ink-secondary">
            Aggregated account equity and PnL from the ledger.
          </p>
        </div>
        <Button
          variant="secondary"
          size="sm"
          loading={isLoading}
          onClick={() => void refetch()}
        >
          Refresh
        </Button>
      </div>

      <ErrorBanner
        message={error ? extractErrorMessage(error) : null}
        onRetry={() => void refetch()}
      />

      <div className="grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-4">
        <StatTile
          label="Net liquidation"
          value={formatCurrency(totals?.net_liq)}
        />
        <StatTile
          label="Buying power"
          value={formatCurrency(totals?.buying_power)}
        />
        <StatTile
          label="Realized PnL"
          value={formatSignedCurrency(totals?.realized_pnl)}
          toneClass={toneForNumber(totals?.realized_pnl)}
        />
        <StatTile
          label="Unrealized PnL"
          value={formatSignedCurrency(totals?.unrealized_pnl)}
          toneClass={toneForNumber(totals?.unrealized_pnl)}
        />
      </div>

      <ResponsiveTable
        columns={columns}
        rows={data?.accounts ?? []}
        rowKey={(row) => row.account_id}
        loading={isLoading}
        emptyMessage="No accounts in the ledger yet."
        caption="Accounts"
      />
    </section>
  );
}

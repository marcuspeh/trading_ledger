import type { ReactElement } from "react";
import { Link, useParams } from "react-router-dom";
import { extractErrorMessage } from "../api/client";
import type { Fill, Order, Position } from "../api/ledger";
import { ErrorBanner } from "../components/ErrorBanner";
import {
  ResponsiveTable,
  type ResponsiveTableColumn,
} from "../components/ResponsiveTable";
import { Button } from "../components/ui/Button";
import { EquityCurveChart } from "../components/charts/EquityCurveChart";
import { useAccountDetail } from "../hooks/queries";
import {
  formatCurrency,
  formatNumber,
  formatNY,
  formatQuantity,
  formatReturn,
  formatSignedCurrency,
  toneForNumber,
} from "../lib/format";

const orderColumns: ResponsiveTableColumn<Order>[] = [
  {
    key: "client_order_id",
    header: "Client order ID",
    primary: true,
    render: (row) => <span className="font-medium">{row.client_order_id}</span>,
  },
  { key: "symbol", header: "Symbol", render: (row) => row.symbol },
  { key: "side", header: "Side", render: (row) => row.side },
  { key: "order_type", header: "Type", render: (row) => row.order_type },
  {
    key: "qty",
    header: "Qty",
    align: "right",
    render: (row) => formatQuantity(row.qty),
  },
  {
    key: "limit_price",
    header: "Limit price",
    align: "right",
    render: (row) => formatCurrency(row.limit_price),
  },
  { key: "tif", header: "TIF", render: (row) => row.tif },
  { key: "status", header: "Status", render: (row) => row.status },
  {
    key: "ib_order_id",
    header: "IB order ID",
    align: "right",
    render: (row) => (row.ib_order_id === null ? "—" : row.ib_order_id),
  },
  {
    key: "error_msg",
    header: "Error",
    render: (row) => row.error_msg ?? "—",
  },
  {
    key: "created_at",
    header: "Created",
    render: (row) => formatNY(row.created_at),
  },
];

const fillColumns: ResponsiveTableColumn<Fill>[] = [
  {
    key: "exec_id",
    header: "Exec ID",
    primary: true,
    render: (row) => <span className="font-medium">{row.exec_id}</span>,
  },
  {
    key: "client_order_id",
    header: "Client order ID",
    render: (row) => row.client_order_id,
  },
  { key: "symbol", header: "Symbol", render: (row) => row.symbol },
  { key: "side", header: "Side", render: (row) => row.side },
  {
    key: "qty",
    header: "Qty",
    align: "right",
    render: (row) => formatQuantity(row.qty),
  },
  {
    key: "price",
    header: "Price",
    align: "right",
    render: (row) => formatNumber(row.price),
  },
  {
    key: "commission",
    header: "Commission",
    align: "right",
    render: (row) => formatCurrency(row.commission),
  },
  {
    key: "filled_at",
    header: "Filled at",
    render: (row) => formatNY(row.filled_at),
  },
];

const positionColumns: ResponsiveTableColumn<Position>[] = [
  {
    key: "symbol",
    header: "Symbol",
    primary: true,
    render: (row) => <span className="font-medium">{row.symbol}</span>,
  },
  {
    key: "qty",
    header: "Qty",
    align: "right",
    render: (row) => formatQuantity(row.qty),
  },
  {
    key: "avg_cost",
    header: "Avg cost",
    align: "right",
    render: (row) => formatNumber(row.avg_cost),
  },
  {
    key: "market_price",
    header: "Market price",
    align: "right",
    render: (row) => formatNumber(row.market_price),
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
    key: "updated_at",
    header: "Updated",
    render: (row) => formatNY(row.updated_at),
  },
];

function SnapshotTile({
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

export function AccountDetailPage(): ReactElement {
  const { id = "" } = useParams<{ id: string }>();
  const { data, isLoading, error, refetch } = useAccountDetail(id);
  const snapshots = data?.snapshots ?? [];
  const latest = snapshots.length > 0 ? snapshots[snapshots.length - 1] : null;
  const metrics = data?.metrics ?? null;

  return (
    <section className="space-y-8">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="min-w-0">
          <Link
            to="/"
            className="text-small font-medium text-primary hover:text-primary-hover hover:underline"
          >
            ← Portfolio
          </Link>
          <h1 className="truncate font-display text-section font-bold text-ink">
            {id}
          </h1>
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
        <SnapshotTile
          label="Net liquidation"
          value={formatCurrency(latest?.net_liq)}
        />
        <SnapshotTile
          label="Buying power"
          value={formatCurrency(latest?.buying_power)}
        />
        <SnapshotTile
          label="Realized PnL"
          value={formatSignedCurrency(latest?.realized_pnl)}
          toneClass={toneForNumber(latest?.realized_pnl)}
        />
        <SnapshotTile
          label="Unrealized PnL"
          value={formatSignedCurrency(latest?.unrealized_pnl)}
          toneClass={toneForNumber(latest?.unrealized_pnl)}
        />
      </div>

      <div className="space-y-2">
        <h2 className="font-display text-subhead font-bold text-ink">
          Equity curve
        </h2>
        <EquityCurveChart snapshots={snapshots} />
      </div>

      {metrics && (
        <div className="space-y-2">
          <h2 className="font-display text-subhead font-bold text-ink">
            Performance metrics
          </h2>
          <div className="grid grid-cols-2 gap-5 sm:grid-cols-3 lg:grid-cols-6">
            <SnapshotTile
              label="Total return"
              value={formatReturn(metrics.total_return)}
              toneClass={toneForNumber(metrics.total_return)}
            />
            <SnapshotTile
              label="CAGR"
              value={formatReturn(metrics.cagr)}
              toneClass={toneForNumber(metrics.cagr)}
            />
            <SnapshotTile
              label="Max drawdown"
              value={formatReturn(metrics.max_drawdown)}
              toneClass={toneForNumber(metrics.max_drawdown)}
            />
            <SnapshotTile
              label="Volatility (ann.)"
              value={formatReturn(metrics.volatility_annualized, {
                signed: false,
              })}
            />
            <SnapshotTile
              label="Sharpe"
              value={formatNumber(metrics.sharpe, {
                minimumFractionDigits: 2,
                maximumFractionDigits: 2,
              })}
            />
            <SnapshotTile
              label="Sortino"
              value={formatNumber(metrics.sortino, {
                minimumFractionDigits: 2,
                maximumFractionDigits: 2,
              })}
            />
            <SnapshotTile
              label="Best day"
              value={formatReturn(metrics.best_day)}
              toneClass={toneForNumber(metrics.best_day)}
            />
            <SnapshotTile
              label="Worst day"
              value={formatReturn(metrics.worst_day)}
              toneClass={toneForNumber(metrics.worst_day)}
            />
            <SnapshotTile
              label="Trading days"
              value={String(metrics.trading_days)}
            />
            <SnapshotTile
              label="Fills"
              value={String(metrics.fill_count)}
            />
            <SnapshotTile
              label="Commission"
              value={formatCurrency(metrics.commission_total)}
            />
            <SnapshotTile
              label="Notional traded"
              value={formatCurrency(metrics.notional_traded)}
            />
          </div>
        </div>
      )}

      <div className="space-y-2">
        <h2 className="font-display text-subhead font-bold text-ink">
          Positions
        </h2>
        <ResponsiveTable
          columns={positionColumns}
          rows={data?.positions ?? []}
          rowKey={(row) => row.symbol}
          loading={isLoading}
          emptyMessage="No open positions."
          caption="Positions"
        />
      </div>

      <div className="space-y-2">
        <h2 className="font-display text-subhead font-bold text-ink">
          Orders
        </h2>
        <ResponsiveTable
          columns={orderColumns}
          rows={data?.orders ?? []}
          rowKey={(row) => row.client_order_id}
          loading={isLoading}
          emptyMessage="No orders recorded."
          caption="Orders"
        />
      </div>

      <div className="space-y-2">
        <h2 className="font-display text-subhead font-bold text-ink">
          Fills
        </h2>
        <ResponsiveTable
          columns={fillColumns}
          rows={data?.fills ?? []}
          rowKey={(row) => row.exec_id}
          loading={isLoading}
          emptyMessage="No fills recorded."
          caption="Fills"
        />
      </div>
    </section>
  );
}

import type { ReactElement } from "react";
import {
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";
import type { Snapshot } from "../../api/ledger";
import { formatCurrency, formatNY } from "../../lib/format";

export interface EquityCurveChartProps {
  snapshots: Snapshot[];
}

/** Account equity curve from account_snapshots (net liquidation over time). */
export function EquityCurveChart({
  snapshots,
}: EquityCurveChartProps): ReactElement {
  if (snapshots.length === 0) {
    return (
      <div
        role="status"
        className="rounded-lg border border-dashed border-slate-200 bg-white px-4 py-8 text-center text-sm text-slate-500"
      >
        No snapshots yet.
      </div>
    );
  }
  const data = snapshots.map((snapshot) => ({
    label: formatNY(snapshot.captured_at),
    net_liq: snapshot.net_liq,
  }));
  return (
    <div className="h-64 w-full rounded-lg border border-slate-200 bg-white p-4 shadow-sm">
      <ResponsiveContainer width="100%" height="100%">
        <LineChart data={data} margin={{ top: 8, right: 16, bottom: 8, left: 8 }}>
          <CartesianGrid strokeDasharray="3 3" stroke="#e2e8f0" />
          <XAxis dataKey="label" tick={{ fontSize: 11 }} minTickGap={24} />
          <YAxis
            tick={{ fontSize: 11 }}
            width={90}
            tickFormatter={(value) =>
              formatCurrency(Number(value), { maximumFractionDigits: 0 })
            }
          />
          <Tooltip formatter={(value) => formatCurrency(Number(value))} />
          <Line
            type="monotone"
            dataKey="net_liq"
            name="Net liquidation"
            stroke="#2563eb"
            strokeWidth={2}
            dot={snapshots.length <= 12}
          />
        </LineChart>
      </ResponsiveContainer>
    </div>
  );
}

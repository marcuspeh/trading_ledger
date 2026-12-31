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
        className="rounded-lg border border-dashed border-border bg-surface px-4 py-8 text-center text-small text-ink-secondary"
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
    <div className="h-64 w-full rounded-xl border border-border bg-surface p-4">
      <ResponsiveContainer width="100%" height="100%">
        <LineChart data={data} margin={{ top: 8, right: 16, bottom: 8, left: 8 }}>
          <CartesianGrid strokeDasharray="3 3" stroke="#E8E8EC" />
          <XAxis
            dataKey="label"
            tick={{ fontSize: 12, fill: "#6B6B6B" }}
            minTickGap={24}
          />
          <YAxis
            tick={{ fontSize: 12, fill: "#6B6B6B" }}
            width={90}
            tickFormatter={(value) =>
              formatCurrency(Number(value), { maximumFractionDigits: 0 })
            }
          />
          <Tooltip
            contentStyle={{
              background: "#FFFFFF",
              border: "1px solid #E8E8EC",
              borderRadius: 8,
              color: "#0A0A0A",
            }}
            labelStyle={{ color: "#6B6B6B" }}
            formatter={(value) => formatCurrency(Number(value))}
          />
          <Line
            type="monotone"
            dataKey="net_liq"
            name="Net liquidation"
            stroke="#6366F1"
            strokeWidth={2}
            dot={snapshots.length <= 12}
          />
        </LineChart>
      </ResponsiveContainer>
    </div>
  );
}

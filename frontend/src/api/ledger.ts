import { apiClient } from "./client";

export interface PortfolioTotals {
  net_liq: number;
  buying_power: number;
  realized_pnl: number;
  unrealized_pnl: number;
}

export interface AccountSummary {
  account_id: string;
  net_liq: number | null;
  buying_power: number | null;
  realized_pnl: number | null;
  unrealized_pnl: number | null;
  last_snapshot_at: string | null;
  open_orders: number;
  positions: number;
  status: string;
}

export interface PortfolioSummary {
  accounts: AccountSummary[];
  totals: PortfolioTotals;
}

export interface Order {
  client_order_id: string;
  account_id: string;
  strategy_id: string;
  ib_order_id: number | null;
  symbol: string;
  side: string;
  order_type: string;
  qty: number;
  limit_price: number | null;
  tif: string;
  status: string;
  error_msg: string | null;
  created_at: string;
  updated_at: string;
}

export interface Fill {
  exec_id: string;
  client_order_id: string;
  account_id: string;
  symbol: string;
  side: string;
  qty: number;
  price: number;
  commission: number;
  filled_at: string;
}

export interface Position {
  account_id: string;
  symbol: string;
  qty: number;
  avg_cost: number;
  market_price: number | null;
  unrealized_pnl: number;
  updated_at: string;
}

export interface Snapshot {
  id: string;
  account_id: string;
  net_liq: number;
  buying_power: number;
  realized_pnl: number;
  unrealized_pnl: number;
  captured_at: string;
}

export interface AccountDetail {
  account_id: string;
  snapshots: Snapshot[];
  orders: Order[];
  fills: Fill[];
  positions: Position[];
}

export async function getPortfolioSummary(): Promise<PortfolioSummary> {
  const { data } = await apiClient.get<PortfolioSummary>("/ledger/portfolio/summary");
  return data;
}

export async function getAccountDetail(id: string): Promise<AccountDetail> {
  const { data } = await apiClient.get<AccountDetail>(
    `/ledger/accounts/${encodeURIComponent(id)}/detail`,
  );
  return data;
}

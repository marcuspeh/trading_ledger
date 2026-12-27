import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import type { ApiError } from "../api/client";
import {
  getAccountDetail,
  getPortfolioSummary,
  type AccountDetail,
  type PortfolioSummary,
} from "../api/ledger";
import { queryKeys } from "./queryKeys";

const DEFAULT_STALE_TIME = 30_000;

export function usePortfolioSummary(): UseQueryResult<PortfolioSummary, ApiError> {
  return useQuery<PortfolioSummary, ApiError>({
    queryKey: queryKeys.portfolio.summary(),
    queryFn: getPortfolioSummary,
    staleTime: DEFAULT_STALE_TIME,
  });
}

export function useAccountDetail(
  id: string,
): UseQueryResult<AccountDetail, ApiError> {
  return useQuery<AccountDetail, ApiError>({
    queryKey: queryKeys.accounts.detail(id),
    queryFn: () => getAccountDetail(id),
    enabled: id.trim().length > 0,
    staleTime: DEFAULT_STALE_TIME,
  });
}

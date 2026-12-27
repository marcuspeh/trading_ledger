// Centralized query-key factory so caches stay consistent across the app.

export const queryKeys = {
  portfolio: {
    summary: () => ["ledger", "portfolio", "summary"] as const,
  },
  accounts: {
    detail: (id: string) => ["ledger", "accounts", id, "detail"] as const,
  },
} as const;

import { useQuery } from '@tanstack/react-query';
import { api, type LedgerFilters, type OrderFilters } from '../api/client';

export const qk = {
  meta: ['meta'] as const,
  agents: ['agents'] as const,
  zones: ['zones'] as const,
  metrics: (w: number, b: number) => ['metrics', w, b] as const,
  orders: (f: OrderFilters) => ['orders', f] as const,
  order: (id: number | string) => ['order', String(id)] as const,
  agent: (id: string) => ['agent', id] as const,
  ledger: (f: LedgerFilters) => ['ledger', f] as const,
  policy: ['policy'] as const,
  sim: ['sim'] as const,
};

export const useMeta = () => useQuery({ queryKey: qk.meta, queryFn: api.meta, staleTime: Infinity, gcTime: Infinity });
export const useAgents = () => useQuery({ queryKey: qk.agents, queryFn: api.agents });
export const useZones = () => useQuery({ queryKey: qk.zones, queryFn: api.zones });
export const useMetrics = (w = 24, b = 60) => useQuery({ queryKey: qk.metrics(w, b), queryFn: () => api.metrics(w, b) });
export const useOrders = (f: OrderFilters) =>
  useQuery({ queryKey: qk.orders(f), queryFn: () => api.orders(f), placeholderData: (prev) => prev });
export const useOrder = (id: string) => useQuery({ queryKey: qk.order(id), queryFn: () => api.order(id) });
export const useAgent = (id: string) => useQuery({ queryKey: qk.agent(id), queryFn: () => api.agent(id) });
export const usePolicy = () => useQuery({ queryKey: qk.policy, queryFn: api.policy });
export const useSim = (enabled: boolean) => useQuery({ queryKey: qk.sim, queryFn: api.sim, enabled });

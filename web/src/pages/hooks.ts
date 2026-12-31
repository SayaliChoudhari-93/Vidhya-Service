import { useCallback, useEffect, useState } from "react";
import { api, fillPath } from "../api/client";
import { allowed, op } from "../api/catalog";
import { usePage } from "../pageContext";
import { useSession } from "../session";

/** May the signed-in user call this operation? */
export function useCan(): (key: string) => boolean {
  const s = useSession();
  return useCallback((key: string) => !!s.user && allowed(op(key), s.user.role, s.permissions, s.blocked), [s.user, s.permissions, s.blocked]);
}

/** Load an operation's result when its IDs are known and the user may call it. */
export function useLoad<T>(key: string, query?: Record<string, string | number | undefined>, extra?: Record<string, string | undefined>) {
  const page = usePage();
  const can = useCan();
  const o = op(key);
  const values = { ...page.values, ...extra };
  const [data, setData] = useState<T | undefined>(undefined);
  const [error, setError] = useState<unknown>(null);
  const [loading, setLoading] = useState(false);
  const [n, setN] = useState(0);
  let path: string | null = null;
  try { path = can(key) ? fillPath(o.path, values) : null; } catch { path = null; }
  const qs = JSON.stringify(query ?? {});
  useEffect(() => {
    if (!path) { setData(undefined); return; }
    let live = true;
    setLoading(true);
    setError(null);
    api<T>(o.method, path, { query: query })
      .then((d) => live && setData(d))
      .catch((e) => live && setError(e))
      .finally(() => live && setLoading(false));
    return () => { live = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path, qs, page.version, n]);
  return { data, error, loading, ready: !!path, reload: () => setN((x) => x + 1) };
}

export const todayIST = () => new Date(Date.now() + 5.5 * 3600_000).toISOString().slice(0, 10);

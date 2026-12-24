import { useEffect, useState } from 'react';
import { getServerOffsetMs } from '../api/client';

/**
 * Global monotonic-calibrated clock tick hook.
 * Drives live offline durations and freshness indicators without refetching APIs.
 */
export function useNow(intervalMs = 1000): number {
  const [now, setNow] = useState(() => Date.now() + getServerOffsetMs());
  useEffect(() => {
    const timer = window.setInterval(() => {
      setNow(Date.now() + getServerOffsetMs());
    }, intervalMs);
    return () => window.clearInterval(timer);
  }, [intervalMs]);
  return now;
}

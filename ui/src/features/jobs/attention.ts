import type { AttentionEntry } from '..'
import { useJobs } from './queries'

/** Jobs whose latest run failed, for the Apps page's "Needs your attention". */
export function useJobsAttention(): AttentionEntry[] {
  return (useJobs().data ?? [])
    .filter((j) => j.problem)
    .map((j) => ({
      key: `job:${j.name}`,
      to: `/jobs/${encodeURIComponent(j.name)}`,
      name: j.displayName,
      note: j.problem?.title,
      failed: true,
      action: 'See fix',
    }))
}

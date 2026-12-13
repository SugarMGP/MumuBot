import { useQuery } from "@tanstack/react-query";
import { lifeApi } from "@/api/client-endpoints";
import type { LifeSchedule } from "@/api/types";

export function useLife() {
  return useQuery({ queryKey: ["life"], queryFn: lifeApi.get, refetchInterval: 15_000 });
}

export function nextByPurpose(
  schedules: LifeSchedule[],
  purposes: string[],
): LifeSchedule | undefined {
  return schedules
    .filter((item) => item.enabled && purposes.includes(item.purpose))
    .sort(
      (left, right) =>
        new Date(left.next_run_at).getTime() -
        new Date(right.next_run_at).getTime(),
    )[0];
}

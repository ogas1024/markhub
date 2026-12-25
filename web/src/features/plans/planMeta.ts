import type { PendingPlanDTO, PlanWarningDTO } from "../../lib/types";

export const PLAN_STATUS_BADGE: Record<
  PendingPlanDTO["status"] | "stale",
  { label: string; cls: string }
> = {
  pending: {
    label: "待审",
    cls: "border-amber-300 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-200",
  },
  stale: {
    label: "已过期",
    cls: "border-red-300 bg-red-50 text-red-700 dark:border-red-900 dark:bg-red-950/50 dark:text-red-300",
  },
  applied: {
    label: "已应用",
    cls: "border-emerald-300 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300",
  },
  discarded: {
    label: "已放弃",
    cls: "border-zinc-200 bg-zinc-100 text-zinc-500 dark:border-zinc-700 dark:bg-zinc-800 dark:text-zinc-400",
  },
};

export function formatPlanWarning(warning: PlanWarningDTO, applied: boolean): string {
  const itemLabel = warning.item_title
    ? `「${warning.item_title}」`
    : warning.item_id
      ? `(${warning.item_id})`
      : "该条目";
  const folderLabel = warning.folder_name
    ? `「${warning.folder_name}」`
    : warning.folder_id
      ? `(${warning.folder_id})`
      : "待删除文件夹";

  switch (warning.code) {
    case "item_trashed_skipped":
      return applied
        ? `条目${itemLabel}在计划提交后移入回收站，执行时已自动跳过。`
        : `条目${itemLabel}已在计划提交后移入回收站，执行时将自动跳过。`;
    case "item_missing_skipped":
      return applied
        ? `条目 ${warning.item_id || ""} 在计划提交后被彻底清除，执行时已自动跳过。`
        : `条目 ${warning.item_id || ""} 已在计划提交后被彻底清除，执行时将自动跳过。`;
    case "item_moved_to_inbox_deleted_folder":
      return applied
        ? `条目${itemLabel}原位于待删除文件夹${folderLabel}，已安全移至收件箱（Inbox）。`
        : `条目${itemLabel}当前位于待删除文件夹${folderLabel}，执行时将安全移至收件箱（Inbox）。`;
    case "post_plan_item_preserved":
      return applied
        ? `计划提交后新增的条目${itemLabel}已保留在目录${folderLabel}（未按 full 模式退回 Inbox）。`
        : `计划提交后新增的条目${itemLabel}将保留在目录${folderLabel}（不会按 full 模式退回 Inbox）。`;
    default:
      return warning.message;
  }
}

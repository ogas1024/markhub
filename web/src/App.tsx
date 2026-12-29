import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Compass, Menu, Plus, Search, X } from "lucide-react";
import { api, extractErrorDetail } from "./api/client";
import { CommandPalette } from "./components/CommandPalette";
import { FolderDialog, type FolderDialogState } from "./components/FolderDialogs";
import { QuickSaveModal } from "./components/QuickSaveModal";
import { SmartListDialog, type SmartListDialogState } from "./components/SmartListDialog";
import { LoginView } from "./features/auth/LoginView";
import { ImportsPage } from "./features/imports/ImportsPage";
import { PlanPreviewPage } from "./features/plans/PlanPreviewPage";
import { PlansListPage } from "./features/plans/PlansListPage";
import { SettingsPage } from "./features/settings/SettingsPage";
import { SnapshotsPage } from "./features/snapshots/SnapshotsPage";
import { StartPage } from "./features/start/StartPage";
import { Sidebar, type WorkbenchScope } from "./features/workbench/Sidebar";
import type { ItemEditorHandle } from "./features/workbench/useItemEditor";
import { WorkbenchPage } from "./features/workbench/WorkbenchPage";
import { flattenSmartListTree } from "./lib/format";
import type { DragPayload, FolderReorderPlan } from "./lib/dnd";
import { parseRoute, useRouter } from "./lib/router";
import { parseShareTarget } from "./lib/shareTarget";
import { clearStartPageCache } from "./lib/startPageCache";
import { useThemePreference } from "./lib/theme";
import type { FolderDTO, ItemDTO, Me, SmartListDTO, ThemePref } from "./lib/types";

function AuthenticatedShell({
  me,
  onLogout,
  onPasswordChanged,
}: {
  me: Me;
  onLogout: () => void;
  onPasswordChanged: () => void;
}) {
  const qc = useQueryClient();
  const [scope, setScope] = useState<WorkbenchScope>({ type: "inbox" });
  const [searchQueryText, setSearchQueryText] = useState("");
  const [selectedItem, setCurrentItem] = useState<ItemDTO | null>(null);
  const editorRef = useRef<ItemEditorHandle>(null);
  const leaveDrawer = (proceed: () => void) => {
    if (editorRef.current) return editorRef.current.leave(proceed);
    proceed();
    return Promise.resolve(true);
  };
  const { route, search, navigate: go } = useRouter((proceed) => leaveDrawer(() => {
    setCurrentItem(null);
    proceed();
  }));
  const selectScope = (next: WorkbenchScope) => leaveDrawer(() => {
    setScope(next);
    setCurrentItem(null);
    setMobileMenuOpen(false);
  });
  const setSelectedItem = (next: ItemDTO | null) => {
    if (selectedItem?.id === next?.id) setCurrentItem(next);
    else leaveDrawer(() => setCurrentItem(next));
  };
  const navigate = (to: string, replace = false) => {
    if (parseRoute(to).page === "workbench") go(to, replace);
    else leaveDrawer(() => {
      setCurrentItem(null);
      go(to, replace);
    });
  };
  const [quickSaveOpen, setQuickSaveOpen] = useState(false);
  const [cmdkOpen, setCmdkOpen] = useState(false);
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [folderDialog, setFolderDialog] = useState<FolderDialogState | null>(null);
  const [smartListDialog, setSmartListDialog] = useState<SmartListDialogState | null>(null);
  const [activeDrag, setActiveDrag] = useState<DragPayload | null>(null);
  const [dndError, setDndError] = useState("");
  const [dndToast, setDndToast] = useState("");
  const [selectionResetKey, setSelectionResetKey] = useState(0);
  const dndToastTimerRef = useRef<number | null>(null);

  const showDndToast = useCallback((message: string) => {
    setDndToast(message);
    if (dndToastTimerRef.current !== null) {
      window.clearTimeout(dndToastTimerRef.current);
    }
    dndToastTimerRef.current = window.setTimeout(() => {
      setDndToast("");
      dndToastTimerRef.current = null;
    }, 2400);
  }, []);

  useEffect(() => {
    return () => {
      if (dndToastTimerRef.current !== null) {
        window.clearTimeout(dndToastTimerRef.current);
      }
    };
  }, []);

  useEffect(() => {
    if (!activeDrag) return;
    const clearDrag = () => setActiveDrag(null);
    window.addEventListener("dragend", clearDrag);
    return () => window.removeEventListener("dragend", clearDrag);
  }, [activeDrag]);

  const isStartPage = route.page === "start";
  const isShareRoute = route.page === "share";

  const sharePayload = useMemo(
    () => (isShareRoute ? parseShareTarget(search) : null),
    [isShareRoute, search],
  );

  useEffect(() => {
    document.title = isStartPage ? "MarkHub · Start" : "MarkHub";
    return () => {
      document.title = "Sign in";
    };
  }, [isStartPage]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setCmdkOpen((v) => !v);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  const foldersQuery = useQuery({
    queryKey: ["folders"],
    staleTime: 15_000,
    refetchOnWindowFocus: true,
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/folders");
      if (error || !data) throw error ?? new Error("failed to load folders");
      return data;
    },
  });

  const tagsQuery = useQuery({
    queryKey: ["tags"],
    staleTime: 15_000,
    refetchOnWindowFocus: true,
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/tags");
      if (error || !data) throw error ?? new Error("failed to load tags");
      return data;
    },
  });

  const smartListsQuery = useQuery({
    queryKey: ["smartlists"],
    staleTime: 15_000,
    refetchOnWindowFocus: true,
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/smartlists");
      if (error || !data) throw error ?? new Error("failed to load smartlists");
      return data;
    },
  });

  const pendingPlansQuery = useQuery({
    queryKey: ["plans", "pending"],
    staleTime: 15_000,
    refetchOnWindowFocus: true,
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/plans", {
        params: { query: { status: "pending", limit: 20 } },
      });
      if (error || !data) throw error ?? new Error("failed to load pending plans");
      return data;
    },
  });

  const settingsQuery = useQuery({
    queryKey: ["settings"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/settings");
      if (error || !data) throw error ?? new Error("failed to load settings");
      return data;
    },
  });

  const { theme, setTheme } = useThemePreference(settingsQuery.data?.ui.theme);
  const aiConfigured = Boolean(
    settingsQuery.data?.ai?.enabled && settingsQuery.data?.ai?.configured,
  );
  const aiRecommendEnabled = Boolean(
    aiConfigured && settingsQuery.data?.ai?.recommend_enabled,
  );

  const logoutMutation = useMutation({
    mutationFn: async () => {
      await api.POST("/api/v1/auth/logout");
    },
    onSuccess: () => {
      clearStartPageCache();
      onLogout();
    },
  });

  const deleteFolderMutation = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/api/v1/folders/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: (_, deletedId) => {
      if (scope.type === "folder" && scope.folderId === deletedId) {
        setScope({ type: "inbox" });
      }
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
    },
  });

  const toggleFolderPrivateMutation = useMutation({
    mutationFn: async (folder: FolderDTO) => {
      const { data, error } = await api.PATCH("/api/v1/folders/{id}", {
        params: { path: { id: folder.id } },
        body: { is_private: !folder.is_private },
      });
      if (error || !data) throw error ?? new Error("更新文件夹隐私状态失败");
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
    },
  });

  const deleteSmartListMutation = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.DELETE("/api/v1/smartlists/{id}", {
        params: { path: { id } },
      });
      if (error) throw error;
    },
    onSuccess: (_, deletedId) => {
      if (scope.type === "smartlist" && scope.smartListId === deletedId) {
        setScope({ type: "inbox" });
      }
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
      void qc.invalidateQueries({ queryKey: ["start-page-view"] });
    },
  });

  const reorderFoldersMutation = useMutation({
    mutationFn: async (plan: FolderReorderPlan) => {
      const { data, error } = await api.POST("/api/v1/folders/reorder", {
        body: {
          parent_id: plan.parentId,
          ordered_ids: plan.orderedIds,
        },
      });
      if (error || !data) throw error ?? new Error("调整文件夹顺序失败");
      return data;
    },
    onSuccess: (updatedTree) => {
      setDndError("");
      qc.setQueryData(["folders"], updatedTree);
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
    },
    onError: (err) => {
      setDndError(extractErrorDetail(err, "移动或排序文件夹失败"));
    },
  });

  const dropItemsToFolderMutation = useMutation({
    mutationFn: async ({
      itemIds,
      folderId,
      label,
    }: {
      itemIds: string[];
      folderId: string | null;
      label: string;
    }) => {
      if (itemIds.length === 1) {
        const { data, error } = await api.PATCH("/api/v1/items/{id}", {
          params: { path: { id: itemIds[0] } },
          body: { folder_id: folderId },
        });
        if (error || !data) throw error ?? new Error("移动条目失败");
        return { itemIds, folderId, label, updatedItem: data };
      }
      const { error } = await api.POST("/api/v1/items/batch", {
        body: {
          item_ids: itemIds,
          folder_id: folderId,
        },
      });
      if (error) throw error;
      return { itemIds, folderId, label, updatedItem: null as ItemDTO | null };
    },
    onSuccess: ({ itemIds, folderId, label, updatedItem }) => {
      setDndError("");
      if (itemIds.length > 1) {
        setSelectionResetKey((k) => k + 1);
      }
      if (selectedItem && itemIds.includes(selectedItem.id)) {
        if (updatedItem) {
          setSelectedItem(updatedItem);
        } else {
          const targetFolder = folderId
            ? foldersQuery.data?.folders?.find((f) => f.id === folderId)
            : undefined;
          setSelectedItem({
            ...selectedItem,
            folder_id: folderId ?? undefined,
            folder_name: targetFolder?.name,
          });
        }
      }
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["tags"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
      showDndToast(
        itemIds.length > 1
          ? `已将 ${itemIds.length} 项移至「${label}」`
          : `已移至「${label}」`,
      );
    },
    onError: (err) => {
      setDndError(extractErrorDetail(err, "移动条目失败"));
    },
  });

  const dropItemsToTrashMutation = useMutation({
    mutationFn: async (itemIds: string[]) => {
      for (const id of itemIds) {
        const { error } = await api.DELETE("/api/v1/items/{id}", {
          params: { path: { id } },
        });
        if (error) throw error;
      }
      return itemIds;
    },
    onSuccess: (itemIds) => {
      setDndError("");
      setSelectionResetKey((k) => k + 1);
      if (selectedItem && itemIds.includes(selectedItem.id)) {
        setSelectedItem(null);
      }
      void qc.invalidateQueries({ queryKey: ["items"] });
      void qc.invalidateQueries({ queryKey: ["folders"] });
      void qc.invalidateQueries({ queryKey: ["tags"] });
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
      showDndToast(
        itemIds.length > 1
          ? `已将 ${itemIds.length} 项移入回收站`
          : "已移入回收站",
      );
    },
    onError: (err) => {
      setDndError(extractErrorDetail(err, "移入回收站失败"));
    },
  });

  const draggingItemIds = useMemo(
    () => (activeDrag?.kind === "items" ? new Set(activeDrag.itemIds) : undefined),
    [activeDrag],
  );

  const updateThemeMutation = useMutation({
    mutationFn: async (next: ThemePref) => {
      const { data, error } = await api.PUT("/api/v1/settings", {
        body: { ui: { theme: next } },
      });
      if (error || !data) throw error ?? new Error("failed to save theme");
      return data;
    },
    onSuccess: (updated) => {
      qc.setQueryData(["settings"], updated);
    },
  });

  const handleCycleTheme = () => {
    const order: ThemePref[] = ["system", "light", "dark"];
    const next = order[(order.indexOf(theme) + 1) % order.length];
    setTheme(next);
    updateThemeMutation.mutate(next);
  };

  const folders = foldersQuery.data?.folders ?? [];
  const folderTree = useMemo(() => foldersQuery.data?.tree ?? [], [foldersQuery.data?.tree]);
  const smartLists = smartListsQuery.data?.smartlists ?? [];
  const smartListTree = useMemo(
    () => smartListsQuery.data?.tree ?? [],
    [smartListsQuery.data?.tree],
  );
  const smartListOptions = useMemo(
    () => flattenSmartListTree(smartListTree),
    [smartListTree],
  );
  const tags = tagsQuery.data?.tags ?? [];
  const pendingPlansList = pendingPlansQuery.data?.plans ?? [];
  const activePendingPlansCount = pendingPlansList.filter(
    (p) => p.status === "pending" && !p.is_stale,
  ).length;
  const stalePendingPlansCount = pendingPlansList.filter(
    (p) => p.status === "pending" && p.is_stale,
  ).length;

  const handleDeleteFolder = (folder: FolderDTO) => {
    if (window.confirm(`确认删除文件夹「${folder.name}」？其下条目将移回收件箱 (Inbox)。`)) {
      deleteFolderMutation.mutate(folder.id);
    }
  };

  const handleDeleteSmartList = (smartList: SmartListDTO) => {
    const hasKids = smartLists.some((s) => s.parent_id === smartList.id);
    const msg = hasKids
      ? `确认删除视图「${smartList.name}」及其全部子视图？不会删除任何书签条目。`
      : `确认删除视图「${smartList.name}」？不会删除任何书签条目。`;
    if (window.confirm(msg)) {
      deleteSmartListMutation.mutate(smartList.id);
    }
  };

  const showQuickSave = quickSaveOpen || isShareRoute;
  const closeQuickSave = () => {
    setQuickSaveOpen(false);
    if (isShareRoute) {
      navigate("/", true);
    }
  };

  const shareBannerNotice = isShareRoute
    ? sharePayload?.missingUrl
      ? "未在系统分享内容中检测到有效链接，请手动粘贴 URL（MarkHub 仅收藏带链接的条目）。"
      : sharePayload?.hasParams
        ? "已从系统分享自动填充链接与附带说明，确认后即可保存。"
        : undefined
    : undefined;

  const sidebarNode = (
    <Sidebar
      me={me}
      activePage={route.page}
      scope={scope}
      onSelectScope={selectScope}
      onNavigate={(to) => {
        navigate(to);
        setMobileMenuOpen(false);
      }}
      onOpenQuickSave={() => {
        setQuickSaveOpen(true);
        setMobileMenuOpen(false);
      }}
      inboxCount={foldersQuery.data?.inbox_count ?? 0}
      trashCount={foldersQuery.data?.trash_count ?? 0}
      pendingPlansCount={activePendingPlansCount}
      stalePendingPlansCount={stalePendingPlansCount}
      folderTree={folderTree}
      smartListTree={smartListTree}
      tags={tags}
      draftStats={tagsQuery.data?.stats}
      theme={theme}
      onCycleTheme={handleCycleTheme}
      onLogout={() => leaveDrawer(() => logoutMutation.mutate())}
      onCreateFolder={(parentId) => setFolderDialog({ mode: "create", parentId })}
      onEditFolder={(folder) => setFolderDialog({ mode: "edit", folder })}
      onMergeFolder={(folder) => setFolderDialog({ mode: "merge", folder })}
      onToggleFolderPrivate={(folder) => toggleFolderPrivateMutation.mutate(folder)}
      onDeleteFolder={handleDeleteFolder}
      onCreateSmartList={(parentId) => setSmartListDialog({ mode: "create", parentId })}
      onEditSmartList={(smartList) => setSmartListDialog({ mode: "edit", smartList })}
      onDeleteSmartList={handleDeleteSmartList}
      activeDrag={activeDrag}
      onDragPayloadChange={(payload) => {
        if (payload) setDndError("");
        setActiveDrag(payload);
      }}
      onReorderFolders={(plan) => reorderFoldersMutation.mutate(plan)}
      onDropItemsToFolder={(itemIds, folderId, label) =>
        dropItemsToFolderMutation.mutate({ itemIds, folderId, label })
      }
      onDropItemsToTrash={(itemIds) => dropItemsToTrashMutation.mutate(itemIds)}
      dndError={dndError}
      onDismissDndError={() => setDndError("")}
    />
  );

  return (
    <div className="flex h-dvh w-screen overflow-hidden bg-zinc-50 text-zinc-900 dark:bg-zinc-950 dark:text-zinc-100">
      {isStartPage ? (
        <main className="flex min-h-0 flex-1 overflow-hidden">
          <StartPage
            smartLists={smartLists}
            theme={theme}
            onCycleTheme={handleCycleTheme}
            onNavigate={navigate}
            onOpenQuickSave={() => setQuickSaveOpen(true)}
            onOpenCommandPalette={() => setCmdkOpen(true)}
            onOpenSearchInWorkbench={(q) => {
              setScope({ type: "all" });
              setSearchQueryText(q);
              setSelectedItem(null);
              navigate("/");
            }}
            onOpenSmartListInWorkbench={(smartListId) => {
              setScope({ type: "smartlist", smartListId });
              setSelectedItem(null);
              navigate("/");
            }}
            onSelectItemInWorkbench={(item) => {
              setScope(
                item.folder_id
                  ? { type: "folder", folderId: item.folder_id }
                  : { type: "all" },
              );
              setSelectedItem(item);
              navigate("/");
            }}
          />
        </main>
      ) : (
        <>
          <div className="hidden h-full md:flex">{sidebarNode}</div>

          {mobileMenuOpen && (
            <div
              className="fixed inset-0 z-40 flex bg-zinc-950/45 backdrop-blur-[1px] md:hidden"
              onClick={() => setMobileMenuOpen(false)}
            >
              <div
                className="relative flex h-full max-w-[85vw]"
                onClick={(e) => e.stopPropagation()}
              >
                {sidebarNode}
                <button
                  type="button"
                  aria-label="关闭侧栏"
                  onClick={() => setMobileMenuOpen(false)}
                  className="mt-2.5 ml-2 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-white text-zinc-700 shadow dark:bg-zinc-900 dark:text-zinc-200"
                >
                  <X className="h-4 w-4" />
                </button>
              </div>
            </div>
          )}

          <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
            <div className="safe-top flex h-11 shrink-0 items-center justify-between gap-2 border-b border-zinc-200 bg-white px-2.5 md:hidden dark:border-zinc-800 dark:bg-zinc-950">
              <div className="flex min-w-0 items-center gap-1.5">
                <button
                  type="button"
                  aria-label="打开导航菜单"
                  onClick={() => setMobileMenuOpen(true)}
                  className="rounded-md p-1.5 text-zinc-600 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
                >
                  <Menu className="h-4 w-4" />
                </button>
                <button
                  type="button"
                  onClick={() => navigate("/")}
                  className="truncate text-xs font-semibold tracking-tight"
                >
                  MarkHub
                </button>
              </div>
              <div className="flex items-center gap-1">
                <button
                  type="button"
                  aria-label="前往启动页"
                  title="启动页 (/start)"
                  onClick={() => navigate("/start")}
                  className="rounded-md p-1.5 text-zinc-500 hover:bg-zinc-100 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-zinc-900 dark:hover:text-zinc-100"
                >
                  <Compass className="h-4 w-4" />
                </button>
                <button
                  type="button"
                  aria-label="快速保存链接"
                  title="保存新链接"
                  onClick={() => setQuickSaveOpen(true)}
                  className="rounded-md p-1.5 text-zinc-500 hover:bg-zinc-100 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-zinc-900 dark:hover:text-zinc-100"
                >
                  <Plus className="h-4 w-4" />
                </button>
                <button
                  type="button"
                  aria-label="打开命令面板"
                  onClick={() => setCmdkOpen(true)}
                  className="inline-flex items-center gap-1 rounded border border-zinc-200 px-1.5 py-0.5 font-mono text-[10px] text-zinc-500 dark:border-zinc-700 dark:text-zinc-400"
                >
                  <Search className="h-3 w-3" />
                  <span>⌘K</span>
                </button>
              </div>
            </div>

            <main className="flex min-h-0 flex-1 overflow-hidden">
              {(route.page === "workbench" || route.page === "share") && (
                <WorkbenchPage
                  scope={scope}
                  onSelectScope={selectScope}
                  searchQueryText={searchQueryText}
                  onSearchQueryTextChange={setSearchQueryText}
                  onOpenCommandPalette={() => setCmdkOpen(true)}
                  onOpenQuickSave={() => setQuickSaveOpen(true)}
                  selectedItem={selectedItem}
                  editorRef={editorRef}
                  onDrawerChange={(next) => {
                    setCurrentItem((prev) => prev?.id === selectedItem?.id ? next : prev);
                  }}
                  onSelectItem={setSelectedItem}
                  folders={folders}
                  folderTree={folderTree}
                  inboxCount={foldersQuery.data?.inbox_count ?? 0}
                  smartLists={smartLists}
                  tags={tags}
                  draftStats={tagsQuery.data?.stats}
                  aiConfigured={aiConfigured}
                  onEditSmartList={(smartList) => setSmartListDialog({ mode: "edit", smartList })}
                  onCreateChildSmartList={(parentId) =>
                    setSmartListDialog({ mode: "create", parentId })
                  }
                  onSaveAsSmartList={(initial) =>
                    setSmartListDialog({
                      mode: "create",
                      initialName: initial.initialName,
                      initialAst: initial.initialAst,
                      initialViewMode: initial.initialViewMode,
                    })
                  }
                  draggingItemIds={draggingItemIds}
                  onItemDragStart={(itemIds) => {
                    setDndError("");
                    setActiveDrag({ kind: "items", itemIds });
                  }}
                  onItemDragEnd={() => setActiveDrag(null)}
                  selectionResetKey={selectionResetKey}
                />
              )}

              {route.page === "plans" && <PlansListPage onNavigate={navigate} />}

              {route.page === "plan_detail" && (
                <PlanPreviewPage planId={route.planId} onNavigate={navigate} />
              )}

              {route.page === "snapshots" && (
                <SnapshotsPage initialSnapshotId={route.snapshotId} onNavigate={navigate} />
              )}

              {route.page === "imports" && <ImportsPage folderTree={folderTree} />}

              {route.page === "settings" && (
                <SettingsPage
                  me={me}
                  initialTab={route.tab}
                  settings={settingsQuery.data}
                  onThemeChange={setTheme}
                  onPasswordChanged={onPasswordChanged}
                />
              )}
            </main>
          </div>
        </>
      )}

      {showQuickSave && (
        <QuickSaveModal
          key={isShareRoute ? `share:${search}` : "manual"}
          defaultFolderId={scope.type === "folder" ? scope.folderId : undefined}
          initialUrl={sharePayload?.url}
          initialTitle={sharePayload?.title}
          initialNote={sharePayload?.note}
          bannerNotice={shareBannerNotice}
          folderTree={folderTree}
          allTags={tags}
          aiRecommendEnabled={aiRecommendEnabled}
          onClose={closeQuickSave}
          onSaved={(saved) => {
            setSelectedItem(saved);
          }}
          onOpenExisting={(existing) => {
            navigate("/");
            setScope(
              existing.folder_id
                ? { type: "folder", folderId: existing.folder_id }
                : { type: "inbox" },
            );
            setSelectedItem(existing);
          }}
        />
      )}

      <CommandPalette
        open={cmdkOpen}
        onClose={() => setCmdkOpen(false)}
        onSelectItem={(item) => {
          navigate("/");
          setScope({ type: "all" });
          setSelectedItem(item);
        }}
        onNavigate={navigate}
        onOpenQuickSave={() => setQuickSaveOpen(true)}
        onApplySearch={(q) => {
          navigate("/");
          setScope({ type: "all" });
          setSearchQueryText(q);
        }}
        onSaveSearchAsSmartList={(q) => {
          setSmartListDialog({
            mode: "create",
            initialName: `检索：${q.slice(0, 24)}`,
            initialAst: { field: "keyword", op: "contains", value: q },
          });
        }}
      />

      {folderDialog && (
        <FolderDialog
          dialog={folderDialog}
          folderTree={folderTree}
          onClose={() => setFolderDialog(null)}
        />
      )}

      {smartListDialog && (
        <SmartListDialog
          dialog={smartListDialog}
          allSmartLists={smartLists}
          smartListOptions={smartListOptions}
          folderTree={folderTree}
          allTags={tags}
          onClose={() => setSmartListDialog(null)}
          onSaved={(saved) => {
            navigate("/");
            setScope({ type: "smartlist", smartListId: saved.id });
            setSelectedItem(null);
          }}
        />
      )}

      {activeDrag?.kind === "items" && activeDrag.itemIds.length > 1 && (
        <div
          data-testid="drag-count-badge"
          className="pointer-events-none fixed bottom-5 left-1/2 z-50 -translate-x-1/2 rounded-full border border-zinc-700 bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white shadow-lg dark:border-zinc-300 dark:bg-zinc-100 dark:text-zinc-900"
        >
          移动 {activeDrag.itemIds.length} 个条目
        </div>
      )}

      {dndToast && (
        <div
          role="status"
          aria-live="polite"
          className="pointer-events-none fixed bottom-5 left-1/2 z-50 -translate-x-1/2 rounded-lg bg-zinc-900 px-3.5 py-2 text-xs font-medium text-white shadow-lg dark:bg-zinc-100 dark:text-zinc-900"
        >
          {dndToast}
        </div>
      )}
    </div>
  );
}

export function App() {
  const qc = useQueryClient();
  const [loginNotice, setLoginNotice] = useState("");
  const meQuery = useQuery({
    queryKey: ["me"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/auth/me");
      if (error || !data) return null;
      return data;
    },
  });

  if (meQuery.isPending) {
    return (
      <div className="flex min-h-dvh items-center justify-center text-xs text-zinc-400">
        Loading…
      </div>
    );
  }

  if (!meQuery.data) {
    const isPendingShare = parseRoute(window.location.pathname).page === "share";
    const effectiveNotice =
      loginNotice ||
      (isPendingShare ? "登录后将继续保存通过系统分享传入的链接。" : "");
    return (
      <LoginView
        notice={effectiveNotice}
        onSuccess={(me) => {
          setLoginNotice("");
          qc.setQueryData(["me"], me);
        }}
      />
    );
  }

  return (
    <AuthenticatedShell
      me={meQuery.data}
      onLogout={() => {
        clearStartPageCache();
        qc.setQueryData(["me"], null);
        qc.clear();
      }}
      onPasswordChanged={() => {
        clearStartPageCache();
        setLoginNotice("密码已更新，请使用新密码重新登录。");
        qc.setQueryData(["me"], null);
        qc.clear();
      }}
    />
  );
}

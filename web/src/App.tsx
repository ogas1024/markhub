import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Menu, X } from "lucide-react";
import { api } from "./api/client";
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
import { Sidebar, type WorkbenchScope } from "./features/workbench/Sidebar";
import { WorkbenchPage } from "./features/workbench/WorkbenchPage";
import { flattenFolderTree, flattenSmartListTree } from "./lib/format";
import { useRouter } from "./lib/router";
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
  const { route, navigate } = useRouter();
  const [scope, setScope] = useState<WorkbenchScope>({ type: "inbox" });
  const [searchQueryText, setSearchQueryText] = useState("");
  const [selectedItem, setSelectedItem] = useState<ItemDTO | null>(null);
  const [quickSaveOpen, setQuickSaveOpen] = useState(false);
  const [cmdkOpen, setCmdkOpen] = useState(false);
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [folderDialog, setFolderDialog] = useState<FolderDialogState | null>(null);
  const [smartListDialog, setSmartListDialog] = useState<SmartListDialogState | null>(null);

  useEffect(() => {
    document.title = "MarkHub";
    return () => {
      document.title = "Sign in";
    };
  }, []);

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
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/folders");
      if (error || !data) throw error ?? new Error("failed to load folders");
      return data;
    },
  });

  const tagsQuery = useQuery({
    queryKey: ["tags"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/tags");
      if (error || !data) throw error ?? new Error("failed to load tags");
      return data;
    },
  });

  const smartListsQuery = useQuery({
    queryKey: ["smartlists"],
    queryFn: async () => {
      const { data, error } = await api.GET("/api/v1/smartlists");
      if (error || !data) throw error ?? new Error("failed to load smartlists");
      return data;
    },
  });

  const pendingPlansQuery = useQuery({
    queryKey: ["plans", "pending"],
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
  const tagDisplay = settingsQuery.data?.ui.tag_display ?? "en";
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
    onSuccess: onLogout,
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
    },
  });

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
  const folderOptions = useMemo(() => flattenFolderTree(folderTree), [folderTree]);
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

  const sidebarNode = (
    <Sidebar
      me={me}
      activePage={route.page}
      scope={scope}
      onSelectScope={(next) => {
        setScope(next);
        setSelectedItem(null);
        setMobileMenuOpen(false);
      }}
      onNavigate={(to) => {
        navigate(to);
        setMobileMenuOpen(false);
      }}
      onOpenQuickSave={() => {
        setQuickSaveOpen(true);
        setMobileMenuOpen(false);
      }}
      structureVersion={foldersQuery.data?.structure_version ?? 0}
      inboxCount={foldersQuery.data?.inbox_count ?? 0}
      trashCount={foldersQuery.data?.trash_count ?? 0}
      pendingPlansCount={pendingPlansQuery.data?.total ?? 0}
      folderTree={folderTree}
      smartListTree={smartListTree}
      tags={tags}
      draftStats={tagsQuery.data?.stats}
      tagDisplay={tagDisplay}
      theme={theme}
      onCycleTheme={handleCycleTheme}
      onLogout={() => logoutMutation.mutate()}
      onCreateFolder={(parentId) => setFolderDialog({ mode: "create", parentId })}
      onEditFolder={(folder) => setFolderDialog({ mode: "edit", folder })}
      onMergeFolder={(folder) => setFolderDialog({ mode: "merge", folder })}
      onDeleteFolder={handleDeleteFolder}
      onCreateSmartList={(parentId) => setSmartListDialog({ mode: "create", parentId })}
      onEditSmartList={(smartList) => setSmartListDialog({ mode: "edit", smartList })}
      onDeleteSmartList={handleDeleteSmartList}
    />
  );

  return (
    <div className="flex h-screen w-screen overflow-hidden bg-zinc-50 text-zinc-900 dark:bg-zinc-950 dark:text-zinc-100">
      <div className="hidden h-full md:flex">{sidebarNode}</div>

      {mobileMenuOpen && (
        <div
          className="fixed inset-0 z-40 flex bg-zinc-950/40 md:hidden"
          onClick={() => setMobileMenuOpen(false)}
        >
          <div className="relative h-full" onClick={(e) => e.stopPropagation()}>
            {sidebarNode}
            <button
              type="button"
              aria-label="关闭侧栏"
              onClick={() => setMobileMenuOpen(false)}
              className="absolute top-2.5 right-[-40px] rounded-lg bg-white p-1.5 text-zinc-700 shadow dark:bg-zinc-900 dark:text-zinc-200"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>
      )}

      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <div className="flex h-11 shrink-0 items-center justify-between border-b border-zinc-200 bg-white px-3 md:hidden dark:border-zinc-800 dark:bg-zinc-950">
          <button
            type="button"
            aria-label="打开导航菜单"
            onClick={() => setMobileMenuOpen(true)}
            className="rounded-md p-1.5 text-zinc-600 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-zinc-900"
          >
            <Menu className="h-4 w-4" />
          </button>
          <span className="text-xs font-semibold">MarkHub</span>
          <button
            type="button"
            onClick={() => setCmdkOpen(true)}
            className="rounded border border-zinc-200 px-1.5 py-0.5 font-mono text-[10px] text-zinc-500 dark:border-zinc-700"
          >
            ⌘K
          </button>
        </div>

        <main className="flex min-h-0 flex-1 overflow-hidden">
          {route.page === "workbench" && (
            <WorkbenchPage
              scope={scope}
              onSelectScope={(next) => {
                setScope(next);
                setSelectedItem(null);
              }}
              searchQueryText={searchQueryText}
              onSearchQueryTextChange={setSearchQueryText}
              onOpenCommandPalette={() => setCmdkOpen(true)}
              onOpenQuickSave={() => setQuickSaveOpen(true)}
              selectedItem={selectedItem}
              onSelectItem={setSelectedItem}
              folders={folders}
              folderTree={folderTree}
              smartLists={smartLists}
              tags={tags}
              draftStats={tagsQuery.data?.stats}
              tagDisplay={tagDisplay}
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

      {quickSaveOpen && (
        <QuickSaveModal
          defaultFolderId={scope.type === "folder" ? scope.folderId : undefined}
          folderOptions={folderOptions}
          allTags={tags}
          tagDisplay={tagDisplay}
          aiRecommendEnabled={aiRecommendEnabled}
          onClose={() => setQuickSaveOpen(false)}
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
          folderOptions={folderOptions}
          onClose={() => setFolderDialog(null)}
        />
      )}

      {smartListDialog && (
        <SmartListDialog
          dialog={smartListDialog}
          allSmartLists={smartLists}
          smartListOptions={smartListOptions}
          folderOptions={folderOptions}
          allTags={tags}
          tagDisplay={tagDisplay}
          onClose={() => setSmartListDialog(null)}
          onSaved={(saved) => {
            navigate("/");
            setScope({ type: "smartlist", smartListId: saved.id });
            setSelectedItem(null);
          }}
        />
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
      <div className="flex min-h-screen items-center justify-center text-xs text-zinc-400">
        Loading…
      </div>
    );
  }

  if (!meQuery.data) {
    return (
      <LoginView
        notice={loginNotice}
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
        qc.setQueryData(["me"], null);
        qc.clear();
      }}
      onPasswordChanged={() => {
        setLoginNotice("密码已更新，请使用新密码重新登录。");
        qc.setQueryData(["me"], null);
        qc.clear();
      }}
    />
  );
}

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider, focusManager } from "@tanstack/react-query";
import { App } from "./App";
import { computeDiffSubtreeCount } from "./lib/format";
import type { DiffFolderNodeDTO } from "./lib/types";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function renderApp(initialPath = "/") {
  window.history.pushState({}, "", initialPath);
  const qc = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
  return render(
    <QueryClientProvider client={qc}>
      <App />
    </QueryClientProvider>,
  );
}

interface RecordedCall {
  method: string;
  url: string;
  body?: unknown;
  keepalive?: boolean;
}

function createMockFetch(overrides?: Record<string, (req: RecordedCall) => Response>) {
  const calls: RecordedCall[] = [];

  const sampleItems = [
    {
      id: "itm_01JVIDEO",
      url: "https://www.bilibili.com/video/BV1xx411c7mD",
      canonical_key: "bilibili:video:BV1xx411c7mD",
      platform: "bilibili",
      kind: "video",
      title: "家庭软路由 OpenWrt 实操教程",
      original_title: "家庭软路由 OpenWrt 实操教程",
      note: "重点看 **P2** 的旁路由配置",
      folder_id: "fld_01JNET",
      folder_name: "家庭网络",
      thumbnail_path: "itm_01JVIDEO.webp",
      meta: { uploader: "网络极客", duration: 605, is_invalid: false },
      capture_channel: "import",
      created_at: "2026-12-20T08:00:00Z",
      updated_at: "2026-12-20T08:00:00Z",
      tags: [
        {
          id: "tag_01JROUTER",
          name: "tech/soft-router",
          aliases: ["软路由", "openwrt", "旁路由"],
          status: "formal",
          description: "",
          created_at: "2026-12-01T00:00:00Z",
          updated_at: "2026-12-01T00:00:00Z",
        },
      ],
      matches: [
        {
          field: "readme",
          snippet: "一键部署 OpenWrt 旁路由网关配置",
          ranges: [{ start: 5, end: 12 }],
        },
      ],
    },
    {
      id: "itm_01JREPO",
      url: "https://github.com/example/openwrt-tool",
      canonical_key: "github:repo:example/openwrt-tool",
      platform: "github",
      kind: "repo",
      title: "example/openwrt-tool",
      original_title: "example/openwrt-tool",
      note: "",
      meta: {
        primary_language: "Go",
        stars: 1280,
        archived: true,
        description: "Lightweight router helper",
        pushed_at: "2026-12-18T00:00:00Z",
      },
      capture_channel: "import",
      created_at: "2026-12-19T08:00:00Z",
      updated_at: "2026-12-19T08:00:00Z",
      tags: [],
    },
  ];

  const mockFn = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const rawUrl = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
    const method = (init?.method ?? (input instanceof Request ? input.method : "GET")).toUpperCase();
    let parsedBody: unknown;
    const rawBody = init?.body ?? (input instanceof Request && method !== "GET" ? await input.clone().text() : undefined);
    if (typeof rawBody === "string" && rawBody.trim()) {
      try {
        parsedBody = JSON.parse(rawBody);
      } catch {
        parsedBody = rawBody;
      }
    }
    const urlObj = new URL(rawUrl, "http://localhost");
    const pathname = urlObj.pathname;
    const key = `${method} ${pathname}`;
    const keepalive = init?.keepalive ?? (input instanceof Request ? input.keepalive : undefined);
    const call: RecordedCall = { method, url: `${pathname}${urlObj.search}`, body: parsedBody, keepalive };
    calls.push(call);

    if (overrides?.[key]) {
      return overrides[key](call);
    }

    switch (key) {
      case "GET /api/v1/auth/me":
        return jsonResponse({
          actor: "ogas",
          auth_method: "session",
          scope: "admin",
          totp_enabled: false,
          version: "dev",
        });
      case "GET /api/v1/folders":
        return jsonResponse({
          structure_version: 42,
          inbox_count: 5,
          trash_count: 1,
          folders: [
            {
              id: "fld_01JTECH",
              name: "技术",
              icon: "",
              sort_order: 0,
              is_private: false,
              item_count: 0,
              subtree_item_count: 3,
              created_at: "2026-12-01T00:00:00Z",
              updated_at: "2026-12-01T00:00:00Z",
            },
            {
              id: "fld_01JNET",
              parent_id: "fld_01JTECH",
              name: "家庭网络",
              icon: "",
              sort_order: 0,
              is_private: false,
              item_count: 3,
              subtree_item_count: 3,
              created_at: "2026-12-01T00:00:00Z",
              updated_at: "2026-12-01T00:00:00Z",
            },
          ],
          tree: [
            {
              id: "fld_01JTECH",
              name: "技术",
              icon: "",
              sort_order: 0,
              is_private: false,
              item_count: 0,
              subtree_item_count: 3,
              created_at: "2026-12-01T00:00:00Z",
              updated_at: "2026-12-01T00:00:00Z",
              children: [
                {
                  id: "fld_01JNET",
                  parent_id: "fld_01JTECH",
                  name: "家庭网络",
                  icon: "",
                  sort_order: 0,
                  is_private: false,
                  item_count: 3,
                  subtree_item_count: 3,
                  created_at: "2026-12-01T00:00:00Z",
                  updated_at: "2026-12-01T00:00:00Z",
                  children: [],
                },
              ],
            },
          ],
        });
      case "GET /api/v1/tags":
        return jsonResponse({
          stats: {
            formal_count: 1,
            draft_count: 12,
            overdue_draft_count: 2,
            needs_cleanup: true,
          },
          tags: [
            {
              id: "tag_01JROUTER",
              name: "tech/soft-router",
              aliases: ["软路由", "openwrt", "旁路由"],
              status: "formal",
              description: "",
              item_count: 4,
              total_item_count: 4,
              created_at: "2026-12-01T00:00:00Z",
              updated_at: "2026-12-01T00:00:00Z",
            },
            {
              id: "tag_01JDRAFT",
              name: "temp-inbox-list",
              aliases: [],
              status: "draft",
              description: "",
              item_count: 3,
              total_item_count: 3,
              created_at: "2026-12-01T00:00:00Z",
              updated_at: "2026-12-01T00:00:00Z",
            },
          ],
        });
      case "GET /api/v1/items":
        return jsonResponse({
          items: sampleItems,
          total: sampleItems.length,
          limit: 50,
          offset: 0,
        });
      case "GET /api/v1/smartlists":
        return jsonResponse({
          smartlists: [
            {
              id: "smt_01JBILI",
              name: "B站收藏",
              icon: "",
              query_ast: { field: "platform", op: "eq", value: "bilibili" },
              effective_query_ast: { field: "platform", op: "eq", value: "bilibili" },
              query_text: "platform=bilibili",
              effective_text: "platform=bilibili",
              view_mode: "list",
              sort_by: "created_at",
              sort_dir: "desc",
              sort_order: 0,
              item_count: 1,
              created_at: "2026-12-20T00:00:00Z",
              updated_at: "2026-12-20T00:00:00Z",
            },
            {
              id: "smt_01JROUTER_VID",
              parent_id: "smt_01JBILI",
              name: "B站软路由视频",
              icon: "",
              query_ast: {
                and: [
                  { field: "kind", op: "eq", value: "video" },
                  { field: "tag_id", op: "eq", value: "tag_01JROUTER" },
                ],
              },
              effective_query_ast: {
                and: [
                  { field: "platform", op: "eq", value: "bilibili" },
                  { field: "kind", op: "eq", value: "video" },
                  { field: "tag_id", op: "eq", value: "tag_01JROUTER" },
                ],
              },
              query_text: "kind=video AND tag=tech/soft-router",
              effective_text: "platform=bilibili AND kind=video AND tag=tech/soft-router",
              view_mode: "card",
              sort_by: "created_at",
              sort_dir: "desc",
              sort_order: 1,
              item_count: 1,
              created_at: "2026-12-20T00:00:00Z",
              updated_at: "2026-12-20T00:00:00Z",
            },
          ],
          tree: [
            {
              id: "smt_01JBILI",
              name: "B站收藏",
              icon: "",
              query_ast: { field: "platform", op: "eq", value: "bilibili" },
              effective_query_ast: { field: "platform", op: "eq", value: "bilibili" },
              query_text: "platform=bilibili",
              effective_text: "platform=bilibili",
              view_mode: "list",
              sort_by: "created_at",
              sort_dir: "desc",
              sort_order: 0,
              item_count: 1,
              created_at: "2026-12-20T00:00:00Z",
              updated_at: "2026-12-20T00:00:00Z",
              children: [
                {
                  id: "smt_01JROUTER_VID",
                  parent_id: "smt_01JBILI",
                  name: "B站软路由视频",
                  icon: "",
                  query_ast: {
                    and: [
                      { field: "kind", op: "eq", value: "video" },
                      { field: "tag_id", op: "eq", value: "tag_01JROUTER" },
                    ],
                  },
                  effective_query_ast: {
                    and: [
                      { field: "platform", op: "eq", value: "bilibili" },
                      { field: "kind", op: "eq", value: "video" },
                      { field: "tag_id", op: "eq", value: "tag_01JROUTER" },
                    ],
                  },
                  query_text: "kind=video AND tag=tech/soft-router",
                  effective_text: "platform=bilibili AND kind=video AND tag=tech/soft-router",
                  view_mode: "card",
                  sort_by: "created_at",
                  sort_dir: "desc",
                  sort_order: 1,
                  item_count: 1,
                  created_at: "2026-12-20T00:00:00Z",
                  updated_at: "2026-12-20T00:00:00Z",
                  children: [],
                },
              ],
            },
          ],
        });
      case "GET /api/v1/smartlists/smt_01JROUTER_VID/items":
        return jsonResponse({
          smartlist: {
            id: "smt_01JROUTER_VID",
            parent_id: "smt_01JBILI",
            name: "B站软路由视频",
            icon: "",
            query_ast: {
              and: [
                { field: "kind", op: "eq", value: "video" },
                { field: "tag_id", op: "eq", value: "tag_01JROUTER" },
              ],
            },
            effective_query_ast: {
              and: [
                { field: "platform", op: "eq", value: "bilibili" },
                { field: "kind", op: "eq", value: "video" },
                { field: "tag_id", op: "eq", value: "tag_01JROUTER" },
              ],
            },
            query_text: "kind=video AND tag=tech/soft-router",
            effective_text: "platform=bilibili AND kind=video AND tag=tech/soft-router",
            view_mode: "card",
            sort_by: "created_at",
            sort_dir: "desc",
            sort_order: 1,
            item_count: 1,
            created_at: "2026-12-20T00:00:00Z",
            updated_at: "2026-12-20T00:00:00Z",
          },
          items: [sampleItems[0]],
          total: 1,
          limit: 50,
          offset: 0,
        });
      case "POST /api/v1/smartlists/preview":
        return jsonResponse({
          query_ast: { field: "kind", op: "eq", value: "repo" },
          effective_query_ast: { field: "kind", op: "eq", value: "repo" },
          query_text: "kind=repo",
          effective_text: "kind=repo",
          inferred_view_mode: "table",
          items: [sampleItems[1]],
          total: 1,
          limit: 4,
          offset: 0,
        });
      case "POST /api/v1/smartlists":
        return jsonResponse(
          {
            id: "smt_01JCREATED",
            name: "高星活跃仓库",
            icon: "",
            query_ast: { field: "kind", op: "eq", value: "repo" },
            effective_query_ast: { field: "kind", op: "eq", value: "repo" },
            query_text: "kind=repo",
            effective_text: "kind=repo",
            view_mode: "table",
            sort_by: "stars",
            sort_dir: "desc",
            sort_order: 0,
            item_count: 1,
            created_at: "2026-12-24T00:00:00Z",
            updated_at: "2026-12-24T00:00:00Z",
          },
          201,
        );
      case "GET /api/v1/smartlists/smt_01JCREATED/items":
        return jsonResponse({
          smartlist: {
            id: "smt_01JCREATED",
            name: "高星活跃仓库",
            icon: "",
            query_ast: { field: "kind", op: "eq", value: "repo" },
            effective_query_ast: { field: "kind", op: "eq", value: "repo" },
            query_text: "kind=repo",
            effective_text: "kind=repo",
            view_mode: "table",
            sort_by: "stars",
            sort_dir: "desc",
            sort_order: 0,
            item_count: 1,
            created_at: "2026-12-24T00:00:00Z",
            updated_at: "2026-12-24T00:00:00Z",
          },
          items: [sampleItems[1]],
          total: 1,
          limit: 50,
          offset: 0,
        });
      case "GET /api/v1/plans":
        return jsonResponse({
          current_structure_version: 42,
          total: 1,
          limit: 20,
          offset: 0,
          plans: [
            {
              id: "pln_01JTEST",
              title: "梳理技术目录并升格草稿标签",
              actor: "claude-code",
              status: "pending",
              base_version: 42,
              current_structure_version: 42,
              is_stale: false,
              preview_path: "/plans/pln_01JTEST",
              created_at: "2026-12-23T10:00:00Z",
              summary: {
                folders_created: 1,
                folders_updated: 0,
                folders_deleted: 0,
                tags_created: 0,
                tags_promoted: 1,
                tags_updated: 0,
                tags_merged: 1,
                tags_deleted: 0,
                items_moved: 3,
                items_retagged: 2,
                total_item_ops: 3,
              },
            },
          ],
        });
      case "GET /api/v1/plans/pln_01JTEST":
        return jsonResponse({
          id: "pln_01JTEST",
          title: "梳理技术目录并升格草稿标签",
          actor: "claude-code",
          status: "pending",
          base_version: 42,
          current_structure_version: 42,
          is_stale: false,
          preview_path: "/plans/pln_01JTEST",
          plan_yaml: "schema_version: 1\nbase_version: 42\n",
          created_at: "2026-12-23T10:00:00Z",
          diff: {
            intent: "建立 AI Agents 子目录并清理草稿标签",
            item_mode: "partial",
            summary: {
              folders_created: 1,
              folders_updated: 0,
              folders_deleted: 0,
              tags_created: 0,
              tags_promoted: 1,
              tags_updated: 0,
              tags_merged: 1,
              tags_deleted: 0,
              items_moved: 3,
              items_retagged: 2,
              total_item_ops: 3,
            },
            before_tree: [
              { id: "fld_01JTECH", name: "技术", item_count: 3, children: [] },
            ],
            after_tree: [
              {
                id: "fld_01JTECH",
                name: "技术",
                item_count: 3,
                children: [
                  { id: "new:ai", name: "AI Agents", item_count: 3, change: "added", children: [] },
                ],
              },
            ],
            folder_changes: [{ action: "created", id: "new:ai", new_name: "AI Agents", new_path: "技术 / AI Agents" }],
            tag_changes: [
              {
                action: "promoted",
                id: "tag_01JDRAFT",
                name: "topic/agents",
                old_status: "draft",
                new_status: "formal",
                affected_items: 3,
              },
            ],
            item_moves: [
              {
                from_folder_path: "Inbox",
                to_folder_path: "技术 / AI Agents",
                count: 3,
                samples: [
                  { item_id: "itm_01JREPO", title: "example/openwrt-tool", platform: "github", kind: "repo" },
                ],
              },
            ],
          },
        });
      case "POST /api/v1/plans/pln_01JTEST/apply":
        return jsonResponse({
          structure_version: 43,
          snapshot: {
            id: "snp_01JPRE",
            label: "plan_apply: 梳理技术目录并升格草稿标签",
            trigger: "plan_apply",
            structure_version: 42,
            created_at: "2026-12-23T10:05:00Z",
            stats: {
              folder_count: 2,
              tag_count: 2,
              formal_tag_count: 1,
              draft_tag_count: 1,
              item_count: 2,
              inbox_item_count: 1,
              smartlist_count: 0,
            },
          },
          plan: {
            id: "pln_01JTEST",
            title: "梳理技术目录并升格草稿标签",
            actor: "claude-code",
            status: "applied",
            base_version: 42,
            current_structure_version: 43,
            is_stale: false,
            snapshot_id: "snp_01JPRE",
            preview_path: "/plans/pln_01JTEST",
            plan_yaml: "schema_version: 1\nbase_version: 42\n",
            created_at: "2026-12-23T10:00:00Z",
            applied_at: "2026-12-23T10:05:00Z",
            diff: {
              intent: "建立 AI Agents 子目录并清理草稿标签",
              item_mode: "partial",
              summary: {
                folders_created: 1,
                folders_updated: 0,
                folders_deleted: 0,
                tags_created: 0,
                tags_promoted: 1,
                tags_updated: 0,
                tags_merged: 1,
                tags_deleted: 0,
                items_moved: 3,
                items_retagged: 2,
                total_item_ops: 3,
              },
              before_tree: [],
              after_tree: [],
              folder_changes: [],
              tag_changes: [],
              item_moves: [],
            },
          },
        });
      case "GET /api/v1/snapshots":
        return jsonResponse({
          total: 1,
          limit: 100,
          offset: 0,
          snapshots: [
            {
              id: "snp_01JPRE",
              label: "重构技术目录前备份",
              trigger: "plan_apply",
              structure_version: 42,
              created_at: "2026-12-23T10:05:00Z",
              stats: {
                folder_count: 2,
                tag_count: 2,
                formal_tag_count: 1,
                draft_tag_count: 1,
                item_count: 10,
                inbox_item_count: 2,
                smartlist_count: 0,
              },
            },
          ],
        });
      case "GET /api/v1/snapshots/snp_01JPRE/diff":
        return jsonResponse({
          current_structure_version: 43,
          guide_changed: true,
          items_added_since_count: 2,
          items_missing_count: 0,
          snapshot: {
            id: "snp_01JPRE",
            label: "重构技术目录前备份",
            trigger: "plan_apply",
            structure_version: 42,
            created_at: "2026-12-23T10:05:00Z",
            guide_markdown: "# 分类规范\n- 保持目录扁平",
            stats: {
              folder_count: 2,
              tag_count: 2,
              formal_tag_count: 1,
              draft_tag_count: 1,
              item_count: 10,
              inbox_item_count: 2,
              smartlist_count: 0,
            },
          },
          diff: {
            item_mode: "full",
            summary: {
              folders_created: 0,
              folders_updated: 0,
              folders_deleted: 1,
              tags_created: 0,
              tags_promoted: 0,
              tags_updated: 0,
              tags_merged: 0,
              tags_deleted: 0,
              items_moved: 3,
              items_retagged: 0,
              total_item_ops: 3,
            },
            before_tree: [],
            after_tree: [],
            folder_changes: [],
            tag_changes: [],
            item_moves: [],
          },
        });
      case "POST /api/v1/snapshots/snp_01JPRE/restore":
        return jsonResponse({
          structure_version: 44,
          guide_restored: false,
          items_missing_count: 0,
          items_preserved_count: 2,
          restored_snapshot: {
            id: "snp_01JPRE",
            label: "重构技术目录前备份",
            trigger: "plan_apply",
            structure_version: 42,
            created_at: "2026-12-23T10:05:00Z",
            stats: {
              folder_count: 2,
              tag_count: 2,
              formal_tag_count: 1,
              draft_tag_count: 1,
              item_count: 10,
              inbox_item_count: 2,
              smartlist_count: 0,
            },
          },
          pre_rollback_snapshot: {
            id: "snp_01JROLLBACK",
            label: "pre_rollback",
            trigger: "pre_rollback",
            structure_version: 43,
            created_at: "2026-12-23T11:00:00Z",
            stats: {
              folder_count: 3,
              tag_count: 2,
              formal_tag_count: 2,
              draft_tag_count: 0,
              item_count: 12,
              inbox_item_count: 0,
              smartlist_count: 0,
            },
          },
          summary: {
            folders_created: 0,
            folders_updated: 0,
            folders_deleted: 1,
            tags_created: 0,
            tags_promoted: 0,
            tags_updated: 0,
            tags_merged: 0,
            tags_deleted: 0,
            items_moved: 3,
            items_retagged: 0,
            total_item_ops: 3,
          },
        });
      case "GET /api/v1/imports/jobs":
        return jsonResponse({
          total: 1,
          limit: 20,
          offset: 0,
          jobs: [
            {
              id: "job_01JIMP",
              kind: "import_github",
              source: "github",
              status: "done",
              attempts: 1,
              max_attempts: 3,
              created_at: "2026-12-23T09:00:00Z",
              updated_at: "2026-12-23T09:01:00Z",
              report: {
                source: "github",
                phase: "done",
                total: 10,
                processed: 10,
                created: 8,
                updated: 0,
                skipped: 1,
                tombstoned: 1,
                failed: 0,
                thumbnails_queued: 8,
                folders_created: 0,
                draft_tags_created: 2,
              },
            },
          ],
        });
      case "GET /api/v1/tombstones":
        return jsonResponse({
          total: 1,
          limit: 100,
          offset: 0,
          tombstones: [
            {
              id: "tmb_01JGH",
              canonical_key: "github:repo:old/repo",
              platform: "github",
              title_snapshot: "old/repo",
              url_snapshot: "https://github.com/old/repo",
              deleted_at: "2026-12-22T00:00:00Z",
            },
          ],
        });
      case "DELETE /api/v1/tombstones/tmb_01JGH":
        return jsonResponse({ ok: true });
      case "GET /api/v1/settings":
        return jsonResponse({
          proxy: { default_url: "socks5h://127.0.0.1:7890", no_proxy: ["dav.jianguoyun.com"], scopes: {} },
          webdav: {
            enabled: true,
            url: "https://dav.jianguoyun.com/dav/",
            username: "user@example.com",
            password_set: true,
            remote_path: "/markhub-backups",
            cron: "0 4 * * *",
            retention_count: 30,
          },
          ai: {
            enabled: true,
            recommend_enabled: true,
            enrich_enabled: true,
            enrich_paused: false,
            primary: {
              base_url: "https://api.openai.com/v1",
              model: "gpt-4o-mini",
              api_key_set: true,
            },
            fallback: {
              base_url: "https://api.deepseek.com/v1",
              model: "deepseek-chat",
              api_key_set: true,
            },
            prompt_version: "v1",
            configured: true,
          },
          telegram: {
            enabled: false,
            bot_token_set: false,
            allowed_chat_ids: [],
            poll_timeout_seconds: 25,
            ai_recommend_enabled: true,
            api_base_url: "",
            configured: false,
          },
          ui: { language: "zh-CN", theme: "system" },
        });
      case "GET /api/v1/telegram/status":
        return jsonResponse({
          enabled: false,
          configured: false,
          running: false,
          allowed_chat_count: 0,
          messages_processed: 0,
          items_saved: 0,
          items_archived: 0,
        });
      case "POST /api/v1/telegram/test":
        return jsonResponse({
          ok: true,
          bot_id: 999,
          bot_username: "markhub_bot",
          first_name: "MarkHub",
          latency_ms: 88,
        });
      case "GET /api/v1/ai/status":
        return jsonResponse({
          enabled: true,
          configured: true,
          recommend_enabled: true,
          enrich_enabled: true,
          enrich_paused: false,
          has_fallback: true,
          prompt_version: "v1",
          queued_jobs: 0,
          running_jobs: 0,
          done_jobs: 5,
          failed_jobs: 0,
          enriched_items: 5,
          eligible_unenriched_items: 2,
          private_skipped_items: 1,
        });
      case "POST /api/v1/ai/recommend":
        return jsonResponse({
          available: true,
          provider_used: "primary",
          model_used: "gpt-4o-mini",
          folder: {
            id: "fld_01JNET",
            name: "家庭网络",
            path: "技术/家庭网络",
            reason: "软路由相关开源项目",
          },
          tags: [
            {
              id: "tag_01JROUTER",
              name: "tech/soft-router",
            },
          ],
        });
      case "POST /api/v1/ai/test":
        return jsonResponse({
          ok: true,
          slot: "auto",
          provider_used: "fallback",
          model_used: "deepseek-chat",
          latency_ms: 142,
        });
      case "POST /api/v1/ai/enrichment/pause":
        return jsonResponse({
          status: {
            enabled: true,
            configured: true,
            recommend_enabled: true,
            enrich_enabled: true,
            enrich_paused: true,
            has_fallback: true,
            prompt_version: "v1",
            queued_jobs: 0,
            running_jobs: 0,
            done_jobs: 5,
            failed_jobs: 0,
            enriched_items: 5,
            eligible_unenriched_items: 2,
            private_skipped_items: 1,
          },
        });
      case "POST /api/v1/ai/enrichment/backfill":
        return jsonResponse({
          scanned: 10,
          queued: 2,
          skipped_cached: 5,
          skipped_private: 1,
          skipped_ineligible: 2,
        });
      case "POST /api/v1/ai/items/itm_01JREPO/enrich":
        return jsonResponse({
          result: {
            item_id: "itm_01JREPO",
            status: "enriched",
            ai_summary: "轻量级 OpenWrt 软路由配置与旁路由辅助工具",
            keywords: "软路由, OpenWrt, 旁路由, 网关",
            content_hash: "ai:v1:abc123",
            provider_used: "primary",
            model_used: "gpt-4o-mini",
          },
          item: {
            ...sampleItems[1],
            ai_summary: "轻量级 OpenWrt 软路由配置与旁路由辅助工具",
            keywords: "软路由, OpenWrt, 旁路由, 网关",
          },
        });
      case "GET /api/v1/tokens":
        return jsonResponse({
          tokens: [
            {
              id: "tok_01JCLI",
              name: "claude-code",
              scope: "read_write",
              token_prefix: "mh_ab12c",
              created_at: "2026-12-10T00:00:00Z",
            },
          ],
        });
      case "GET /api/v1/backups/webdav/history":
        return jsonResponse({
          enabled: true,
          cron: "0 4 * * *",
          retention_count: 30,
          total: 1,
          limit: 20,
          offset: 0,
          runs: [
            {
              id: "job_01JBAK",
              status: "done",
              trigger: "scheduled",
              attempts: 1,
              max_attempts: 3,
              created_at: "2026-12-23T04:00:00Z",
              updated_at: "2026-12-23T04:00:12Z",
              result: {
                trigger: "scheduled",
                filename: "markhub-backup-20261223-040000.tar.gz",
                size_bytes: 1_536_000,
                item_count: 3200,
                snapshot_count: 4,
              },
            },
          ],
        });
      case "POST /api/v1/backups/webdav/run":
        return jsonResponse(
          {
            id: "job_01JMAN",
            status: "queued",
            trigger: "manual",
            attempts: 0,
            max_attempts: 3,
            created_at: "2026-12-24T00:00:00Z",
            updated_at: "2026-12-24T00:00:00Z",
            result: { trigger: "manual" },
          },
          202,
        );
      case "GET /api/v1/guide":
        return jsonResponse({ markdown: "# Guide\n- 保持目录简洁" });
      case "GET /api/v1/start-page/view": {
        const presetParam = urlObj.searchParams.get("preset") || "work";
        const workPreset = {
          id: "work",
          name: "日常工作",
          description: "高频入口与核心视图",
          custom_css: ".mh-start-page { --mh-start-max-width: 1020px; }",
          modules: {
            search: { enabled: true, placeholder: "启动页快速检索…", autofocus: true },
            quick_links: {
              enabled: true,
              columns: 3,
              groups: [
                {
                  id: "tools",
                  title: "高频工具",
                  links: [
                    { title: "GitHub", url: "https://github.com", subtitle: "代码托管" },
                    { title: "待审计划", url: "/plans", subtitle: "Agent 结构变更" },
                  ],
                },
              ],
            },
            smartlists: {
              enabled: true,
              columns: 2,
              sections: [{ smartlist_id: "smt_01JROUTER_VID", limit: 6 }],
            },
          },
        };
        const studyPreset = {
          id: "study",
          name: "学习研究",
          description: "专注教程与视频笔记",
          custom_css: ".mh-start-page { --mh-start-max-width: 880px; }",
          modules: {
            search: { enabled: true, placeholder: "搜索学习资料…", autofocus: false },
            quick_links: { enabled: false, columns: 2, groups: [] },
            smartlists: {
              enabled: true,
              columns: 1,
              sections: [{ smartlist_id: "smt_01JROUTER_VID", title: "精看软路由", limit: 4 }],
            },
          },
        };
        const activePreset = presetParam === "study" ? studyPreset : workPreset;
        return jsonResponse({
          config: {
            schema_version: 1,
            default_preset_id: "work",
            presets: [workPreset, studyPreset],
          },
          active_preset: activePreset,
          smartlist_sections: [
            {
              smartlist_id: "smt_01JROUTER_VID",
              title: presetParam === "study" ? "精看软路由" : "B站软路由视频",
              limit: presetParam === "study" ? 4 : 6,
              missing: false,
              items: [sampleItems[0]],
              total: 1,
            },
          ],
        });
      }
      case "PUT /api/v1/start-page":
        return jsonResponse(parsedBody ?? {});
      default:
        return jsonResponse({ title: "Not Found", status: 404 }, 404);
    }
  });

  vi.stubGlobal("fetch", mockFn);
  return { calls, mockFn };
}

beforeEach(() => {
  if (typeof window.localStorage?.clear === "function") {
    window.localStorage.clear();
  }
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("MarkHub Web UI (S5b)", () => {
  it("A01: renders minimal login form without leaking app fingerprint when unauthenticated", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(jsonResponse({ title: "Unauthorized", status: 401 }, 401)),
    );

    renderApp("/");

    expect(await screen.findByLabelText("用户名")).toBeInTheDocument();
    expect(screen.getByLabelText("密码")).toBeInTheDocument();
    expect(screen.queryByText(/MarkHub/i)).not.toBeInTheDocument();
  });

  it("renders workbench with sidebar counters, search match highlights, view switches, and draft tag cleanup copy", async () => {
    createMockFetch();
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });

    renderApp("/");

    // Sidebar badges & nested folder tree (no bare structure version badge beside MarkHub logo)
    expect(await screen.findByText("技术")).toBeInTheDocument();
    expect(screen.getAllByText("MarkHub").length).toBeGreaterThanOrEqual(1);
    expect(screen.queryByText("v42")).not.toBeInTheDocument();
    expect(screen.getAllByText("家庭网络").length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText("12")).toBeInTheDocument();

    // Item list & search match field highlight (F-SEARCH-2)
    expect(await screen.findByText("家庭软路由 OpenWrt 实操教程")).toBeInTheDocument();
    expect(screen.getByText("命中：README")).toBeInTheDocument();
    expect(screen.getByText("OpenWrt").tagName.toLowerCase()).toBe("mark");

    // Switch to Card view
    fireEvent.click(screen.getByRole("button", { name: "卡片" }));
    expect(screen.getByText("10:05")).toBeInTheDocument();
    expect(screen.getByText("bilibili.com/video/BV1xx411c7mD")).toBeInTheDocument();

    // Switch to Table view
    fireEvent.click(screen.getByRole("button", { name: "表格" }));
    expect(screen.getByText("Archived")).toBeInTheDocument();
    expect(screen.getByText("github.com/example/openwrt-tool")).toBeInTheDocument();
    expect(screen.queryByText("Stars")).not.toBeInTheDocument();

    // Open Draft Tags view and copy Agent cleanup prompt
    fireEvent.click(screen.getByRole("button", { name: /草稿标签/ }));
    expect(await screen.findByText(/草稿标签待整理队列/)).toBeInTheDocument();
    expect(screen.getByText(/2 个已超 14 天/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /一键复制 Agent 整理指令/ }));
    await waitFor(() => {
      expect(writeText).toHaveBeenCalledTimes(1);
    });
    expect(writeText.mock.calls[0][0]).toContain("markhub tags list --draft");
  });

  it("A04 & A05: checks duplicate URL with video part hint and edits item bilingual tags + Markdown note", async () => {
    const { calls } = createMockFetch({
      "POST /api/v1/items/check-url": () =>
        jsonResponse({
          normalized_url: "https://www.bilibili.com/video/BV1xx411c7mD",
          canonical_key: "bilibili:video:BV1xx411c7mD",
          platform: "bilibili",
          kind: "video",
          exists: true,
          tombstoned: false,
          hints: { p: "2" },
          suggested_note_append: "分P P2",
          existing_item: {
            id: "itm_01JVIDEO",
            url: "https://www.bilibili.com/video/BV1xx411c7mD",
            canonical_key: "bilibili:video:BV1xx411c7mD",
            platform: "bilibili",
            kind: "video",
            title: "家庭软路由 OpenWrt 实操教程",
            original_title: "家庭软路由 OpenWrt 实操教程",
            note: "重点看 **P2** 的旁路由配置",
            folder_id: "fld_01JNET",
            folder_name: "家庭网络",
            meta: {},
            capture_channel: "import",
            created_at: "2026-12-20T08:00:00Z",
            updated_at: "2026-12-20T08:00:00Z",
            tags: [],
          },
        }),
      "POST /api/v1/items": () =>
        jsonResponse({
          duplicate: true,
          suggested_note_append: "分P P2",
          item: {
            id: "itm_01JVIDEO",
            url: "https://www.bilibili.com/video/BV1xx411c7mD",
            canonical_key: "bilibili:video:BV1xx411c7mD",
            platform: "bilibili",
            kind: "video",
            title: "家庭软路由 OpenWrt 实操教程",
            original_title: "家庭软路由 OpenWrt 实操教程",
            note: "重点看 **P2** 的旁路由配置\n- 分P P2",
            folder_id: "fld_01JNET",
            folder_name: "家庭网络",
            meta: {},
            capture_channel: "import",
            created_at: "2026-12-20T08:00:00Z",
            updated_at: "2026-12-20T08:00:00Z",
            tags: [],
          },
        }),
      "PATCH /api/v1/items/itm_01JVIDEO": (req) =>
        jsonResponse({
          id: "itm_01JVIDEO",
          url: "https://www.bilibili.com/video/BV1xx411c7mD",
          canonical_key: "bilibili:video:BV1xx411c7mD",
          platform: "bilibili",
          kind: "video",
          title: (req.body as { title?: string })?.title ?? "家庭软路由 OpenWrt 实操教程",
          original_title: "家庭软路由 OpenWrt 实操教程",
          note: (req.body as { note?: string })?.note ?? "",
          folder_id: "fld_01JNET",
          folder_name: "家庭网络",
          meta: {},
          capture_channel: "import",
          created_at: "2026-12-20T08:00:00Z",
          updated_at: "2026-12-24T00:00:00Z",
          tags: [
            {
              id: "tag_01JROUTER",
              name: "tech/soft-router",
              aliases: ["软路由", "openwrt", "旁路由"],
              status: "formal",
              description: "",
              created_at: "2026-12-01T00:00:00Z",
              updated_at: "2026-12-01T00:00:00Z",
            },
            {
              id: "tag_01JNEWDRAFT",
              name: "zero-friction-draft",
              aliases: [],
              status: "draft",
              description: "",
              created_at: "2026-12-24T00:00:00Z",
              updated_at: "2026-12-24T00:00:00Z",
            },
          ].slice(0, (req.body as { tag_names?: string[] })?.tag_names?.length ? 2 : 1),
        }),
    });

    renderApp("/");

    // Quick Save modal duplicate check & hint append
    fireEvent.click(await screen.findByRole("button", { name: "保存链接" }));
    const urlInput = screen.getByLabelText("URL");
    fireEvent.change(urlInput, {
      target: { value: "https://www.bilibili.com/video/BV1xx411c7mD?p=2" },
    });
    fireEvent.blur(urlInput);

    const appendBtn = await screen.findByRole("button", { name: /追加定位到已有笔记（分P P2）/ });
    fireEvent.click(appendBtn);

    await waitFor(() => {
      const saveCall = calls.find((c) => c.method === "POST" && c.url === "/api/v1/items");
      expect(saveCall?.body).toMatchObject({ append_hint_to_note: true });
    });

    // Item detail drawer opens automatically with saved item; test tag alias autocomplete + zero-friction draft tag + note save
    const tagInput = await screen.findByLabelText(/标签（虚线为草稿标签/);
    fireEvent.focus(tagInput);
    fireEvent.change(tagInput, { target: { value: "openwrt" } });
    const listbox = await screen.findByRole("listbox");
    expect(within(listbox).getByText("#tech/soft-router")).toBeInTheDocument();
    // Alias hit displays muted parenthesized (openwrt) with subtle <mark> highlight.
    const aliasMark = within(listbox).getByText("openwrt");
    expect(aliasMark.tagName.toLowerCase()).toBe("mark");
    fireEvent.keyDown(tagInput, { key: "Enter" });

    fireEvent.change(tagInput, { target: { value: "zero-friction-draft" } });
    expect(await screen.findByText(/新建草稿标签/)).toBeInTheDocument();
    fireEvent.keyDown(tagInput, { key: "Enter" });

    const noteTextarea = screen.getByLabelText(/个人笔记/);
    fireEvent.change(noteTextarea, { target: { value: "新增 **Markdown** 备注" } });

    fireEvent.click(screen.getByRole("button", { name: "预览" }));
    expect(screen.getByText("Markdown").tagName.toLowerCase()).toBe("strong");

    fireEvent.click(screen.getByRole("button", { name: /保存更改/ }));
    await waitFor(() => {
      const edits = calls.filter((c) => c.method === "PATCH" && c.url === "/api/v1/items/itm_01JVIDEO");
      expect(edits.map((c) => c.body)).toEqual(expect.arrayContaining([
        { tag_ids: ["tag_01JROUTER"], tag_names: [] },
        expect.objectContaining({ tag_ids: ["tag_01JROUTER"], tag_names: ["zero-friction-draft"] }),
        expect.objectContaining({ note: "新增 **Markdown** 备注" }),
      ]));
    });
  });

  it("flushes a pending title refresh on item switch and guards a dirty URL on backdrop close", async () => {
    const { calls } = createMockFetch({
      "POST /api/v1/items/probe-title": () => jsonResponse({ available: true, title: "网页标题" }),
      "PATCH /api/v1/items/itm_01JVIDEO": () => jsonResponse({
        id: "itm_01JVIDEO", title: "网页标题", url: "https://www.bilibili.com/video/BV1xx411c7mD",
        original_title: "家庭软路由 OpenWrt 实操教程", meta: {}, note: "", tags: [],
      }),
    });
    renderApp("/");
    fireEvent.click(await screen.findByText("家庭软路由 OpenWrt 实操教程"));
    fireEvent.click(screen.getByRole("button", { name: "刷新标题" }));
    fireEvent.click(screen.getByText("example/openwrt-tool"));
    await waitFor(() => expect(screen.getByLabelText("自定义标题")).toHaveValue("example/openwrt-tool"));
    expect(calls.filter((c) => c.method === "PATCH")).toEqual([
      expect.objectContaining({ url: "/api/v1/items/itm_01JVIDEO", body: { title: "网页标题" } }),
    ]);

    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    const backdrop = screen.getByLabelText("条目详情").parentElement!.parentElement!;
    fireEvent.change(screen.getByLabelText("链接 URL"), { target: { value: "https://unfinished" } });
    fireEvent.click(backdrop);
    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(1));
    expect(screen.getByLabelText("链接 URL")).toHaveValue("https://unfinished");
    fireEvent.click(backdrop);
    await waitFor(() => expect(screen.queryByLabelText("条目详情")).not.toBeInTheDocument());
    expect(calls.filter((c) => c.method === "PATCH")).toHaveLength(1);
  });

  it("keeps the editor open on history navigation when a note fails to save", async () => {
    createMockFetch({
      "PATCH /api/v1/items/itm_01JVIDEO": () => jsonResponse({ detail: "保存超时" }, 503),
    });
    renderApp("/");
    fireEvent.click(await screen.findByText("家庭软路由 OpenWrt 实操教程"));
    fireEvent.change(screen.getByLabelText(/个人笔记/), { target: { value: "尚未保存" } });
    window.history.pushState({}, "", "/settings");
    fireEvent.popState(window);
    await screen.findByText(/保存超时/);
    expect(screen.getByLabelText(/个人笔记/)).toHaveValue("尚未保存");
    expect(window.location.pathname).toBe("/");
  });

  it("A06: renders /plans/:id dry-run tree diff, tag changes, move samples, and applies plan", async () => {
    const { calls } = createMockFetch();

    renderApp("/plans/pln_01JTEST");

    expect(await screen.findByText("梳理技术目录并升格草稿标签")).toBeInTheDocument();
    expect(screen.getByText(/建立 AI Agents 子目录并清理草稿标签/)).toBeInTheDocument();
    expect(screen.getByText("AI Agents")).toBeInTheDocument();
    expect(screen.getByText("topic/agents")).toBeInTheDocument();
    expect(screen.getByText("技术 / AI Agents")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /确认执行计划/ }));
    expect(await screen.findByText(/snp_01JPRE/)).toBeInTheDocument();
    expect(calls.some((c) => c.method === "POST" && c.url === "/api/v1/plans/pln_01JTEST/apply")).toBe(true);
  });

  it("A07: renders /snapshots timeline, diff, and performs one-click restore with pre_rollback confirmation", async () => {
    const { calls } = createMockFetch();

    renderApp("/snapshots");

    expect(await screen.findByRole("heading", { name: "重构技术目录前备份" })).toBeInTheDocument();
    expect(screen.getByText(/快照后新增 2 条/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /一键恢复此快照/ }));
    fireEvent.click(screen.getByRole("button", { name: /确认恢复结构/ }));

    expect(await screen.findByText(/snp_01JROLLBACK/)).toBeInTheDocument();
    expect(calls.some((c) => c.method === "POST" && c.url === "/api/v1/snapshots/snp_01JPRE/restore")).toBe(true);
  });

  it("A03 & A08: manages imports/tombstones and WebDAV backup settings", async () => {
    const { calls } = createMockFetch();

    renderApp("/imports");

    expect(await screen.findByText("平台导入与墓碑管理")).toBeInTheDocument();
    expect(await screen.findByText(/新增 8/)).toBeInTheDocument();

    // Bilibili tab highlights no-cookie policy
    fireEvent.click(screen.getByRole("button", { name: "B 站 JSON" }));
    expect(screen.getByText("Cookie 永不上服务器")).toBeInTheDocument();

    // Tombstones tab unblocks a purged item
    fireEvent.click(screen.getByRole("button", { name: /墓碑列表/ }));
    expect(await screen.findByText("old/repo")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /解除墓碑/ }));
    await waitFor(() => {
      expect(calls.some((c) => c.method === "DELETE" && c.url === "/api/v1/tombstones/tmb_01JGH")).toBe(true);
    });

    // Navigate to Settings -> WebDAV and trigger manual backup
    fireEvent.click(screen.getByRole("button", { name: "设置" }));
    expect(await screen.findByText("API Token（供外部 Agent / CLI / MCP / 扩展使用）")).toBeInTheDocument();
    expect(screen.queryByText(/坚果云/)).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "WebDAV 备份" }));
    expect(await screen.findByText("WebDAV 自动备份")).toBeInTheDocument();
    expect(screen.getByPlaceholderText("https://dav.example.com/dav/")).toBeInTheDocument();
    expect(screen.getByPlaceholderText("WebDAV 账号 / 邮箱")).toBeInTheDocument();
    expect(await screen.findByText("markhub-backup-20261223-040000.tar.gz")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /立即手动备份/ }));
    await waitFor(() => {
      expect(calls.some((c) => c.method === "POST" && c.url === "/api/v1/backups/webdav/run")).toBe(true);
    });
  });

  it("opens ⌘K command palette, searches metadata with highlights, and navigates via keyboard", async () => {
    const { calls } = createMockFetch();

    renderApp("/");
    expect(await screen.findByText("技术")).toBeInTheDocument();

    fireEvent.keyDown(window, { key: "k", metaKey: true });
    const paletteInput = await screen.findByPlaceholderText(/搜索标题、笔记、标签与别名/);
    fireEvent.change(paletteInput, { target: { value: "OpenWrt" } });

    await waitFor(() => {
      expect(calls.some((c) => c.method === "GET" && c.url.includes("q=OpenWrt"))).toBe(true);
    });
    expect(await screen.findAllByText("命中：README")).not.toHaveLength(0);

    // Save ⌘K search directly as a SmartList (F-SEARCH-3)
    fireEvent.click(screen.getByRole("button", { name: /存为 SmartList/ }));
    expect(await screen.findByRole("dialog", { name: "新建 SmartList 视图" })).toBeInTheDocument();
    expect(screen.getByDisplayValue("检索：OpenWrt")).toBeInTheDocument();
  });

  it("M2-1: renders nested SmartList tree, applies view_mode, and creates SmartList via visual editor", async () => {
    const { calls } = createMockFetch();

    renderApp("/");

    // Sidebar renders nested SmartLists
    expect(await screen.findByText("B站收藏")).toBeInTheDocument();
    const childBtn = await screen.findByText("B站软路由视频");
    fireEvent.click(childBtn);

    // Executes SmartList query, shows inherited parent badge & effective expression, applies card layout
    await waitFor(() => {
      expect(
        calls.some(
          (c) => c.method === "GET" && c.url.startsWith("/api/v1/smartlists/smt_01JROUTER_VID/items"),
        ),
      ).toBe(true);
    });
    expect(await screen.findByText("继承：B站收藏")).toBeInTheDocument();
    expect(
      screen.getByText("platform=bilibili AND kind=video AND tag=tech/soft-router"),
    ).toBeInTheDocument();
    // Video card view renders duration badge 10:05 from 605s
    expect(await screen.findByText("10:05")).toBeInTheDocument();

    // Create a new SmartList via the editor modal using a preset + live preview
    fireEvent.click(screen.getByRole("button", { name: "新建 SmartList 视图" }));
    expect(await screen.findByRole("dialog", { name: "新建 SmartList 视图" })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "高星仓库" }));
    expect(screen.getByDisplayValue("高星活跃仓库")).toBeInTheDocument();

    await waitFor(() => {
      expect(calls.some((c) => c.method === "POST" && c.url === "/api/v1/smartlists/preview")).toBe(
        true,
      );
    });

    fireEvent.click(screen.getByRole("button", { name: "创建视图" }));
    await waitFor(() => {
      const createCall = calls.find(
        (c) => c.method === "POST" && c.url === "/api/v1/smartlists",
      );
      expect(createCall).toBeDefined();
      expect(createCall?.body).toMatchObject({
        name: "高星活跃仓库",
        sort_by: "stars",
      });
    });
  });

  it("M2-2: QuickSaveModal fetches real-time AI folder/formal-tag recommendations and accepts them", async () => {
    const { calls } = createMockFetch({
      "POST /api/v1/items/check-url": () =>
        jsonResponse({
          normalized_url: "https://github.com/openwrt/openwrt",
          canonical_key: "github:repo:openwrt/openwrt",
          platform: "github",
          kind: "repo",
          exists: false,
          tombstoned: false,
        }),
      "POST /api/v1/items": (req) =>
        jsonResponse(
          {
            duplicate: false,
            item: {
              id: "itm_01JNEWAI",
              url: "https://github.com/openwrt/openwrt",
              canonical_key: "github:repo:openwrt/openwrt",
              platform: "github",
              kind: "repo",
              title: "openwrt/openwrt",
              original_title: "openwrt/openwrt",
              note: "",
              folder_id: (req.body as { folder_id?: string })?.folder_id,
              meta: {},
              capture_channel: "web",
              created_at: "2026-12-24T12:00:00Z",
              updated_at: "2026-12-24T12:00:00Z",
              tags: [],
            },
          },
          201,
        ),
    });

    renderApp("/");
    expect(await screen.findByRole("button", { name: "保存新链接" })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "保存新链接" }));
    const urlInput = await screen.findByLabelText("URL");
    fireEvent.change(urlInput, { target: { value: "https://github.com/openwrt/openwrt" } });
    fireEvent.blur(urlInput);

    const aiCard = await screen.findByLabelText("AI 归类推荐");
    expect(within(aiCard).getByText("技术/家庭网络")).toBeInTheDocument();
    expect(within(aiCard).getByText("#tech/soft-router")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "全部采纳" }));
    fireEvent.click(screen.getByRole("button", { name: "保存条目" }));

    await waitFor(() => {
      const saveCall = calls.find((c) => c.method === "POST" && c.url === "/api/v1/items");
      expect(saveCall).toBeDefined();
      expect(saveCall?.body).toMatchObject({
        url: "https://github.com/openwrt/openwrt",
        folder_id: "fld_01JNET",
        tag_ids: ["tag_01JROUTER"],
      });
    });
  });

  it("M2-2 (A10): hides AI suggestions silently when external AI is disconnected without blocking save", async () => {
    const { calls } = createMockFetch({
      "POST /api/v1/ai/recommend": () =>
        jsonResponse({
          available: false,
          degraded: true,
          reason: "upstream_unavailable",
          tags: [],
        }),
      "POST /api/v1/items/check-url": () =>
        jsonResponse({
          normalized_url: "https://go.dev/doc/effective_go",
          canonical_key: "https://go.dev/doc/effective_go",
          platform: "web",
          kind: "link",
          exists: false,
          tombstoned: false,
        }),
      "POST /api/v1/items": () =>
        jsonResponse(
          {
            duplicate: false,
            item: {
              id: "itm_01JOFFLINE",
              url: "https://go.dev/doc/effective_go",
              canonical_key: "https://go.dev/doc/effective_go",
              platform: "web",
              kind: "link",
              title: "Effective Go",
              original_title: "Effective Go",
              note: "",
              meta: {},
              capture_channel: "web",
              created_at: "2026-12-24T12:00:00Z",
              updated_at: "2026-12-24T12:00:00Z",
              tags: [],
            },
          },
          201,
        ),
    });

    renderApp("/");
    expect(await screen.findByRole("button", { name: "保存新链接" })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "保存新链接" }));
    const urlInput = await screen.findByLabelText("URL");
    fireEvent.change(urlInput, { target: { value: "https://go.dev/doc/effective_go" } });
    fireEvent.blur(urlInput);

    await waitFor(() => {
      expect(calls.some((c) => c.method === "POST" && c.url === "/api/v1/ai/recommend")).toBe(true);
    });
    expect(screen.queryByLabelText("AI 归类推荐")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "保存条目" }));
    await waitFor(() => {
      expect(calls.some((c) => c.method === "POST" && c.url === "/api/v1/items")).toBe(true);
    });
  });

  it("M2-2: configures AI settings, tests failover, controls backfill/pause, and enriches item in detail drawer", async () => {
    const { calls } = createMockFetch();

    renderApp("/settings/ai");
    expect(await screen.findByText("内置轻量外部 AI（主 API + 1 个备用回退）")).toBeInTheDocument();
    expect(await screen.findByText("后台中文用途摘要富化队列")).toBeInTheDocument();

    // Test primary -> fallback connection
    fireEvent.click(screen.getByRole("button", { name: "测试主备回退" }));
    expect(await screen.findByText(/连通正常 · fallback \(deepseek-chat\) · 142 ms/)).toBeInTheDocument();

    // Trigger backfill and pause enrichment
    fireEvent.click(screen.getByRole("button", { name: "补全存量未摘要条目" }));
    expect(await screen.findByText(/扫描 10 条活跃条目：新入队 2 条/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "暂停富化" }));
    expect(await screen.findByText(/已暂停后台中文摘要富化/)).toBeInTheDocument();
    expect(calls.some((c) => c.method === "POST" && c.url === "/api/v1/ai/enrichment/pause")).toBe(true);

    // Navigate back to workbench, open repo item, and trigger on-demand Chinese summary generation
    fireEvent.click(screen.getByRole("button", { name: "全部条目" }));
    const repoTitle = await screen.findByText("example/openwrt-tool");
    fireEvent.click(repoTitle);

    const enrichBtn = await screen.findByRole("button", { name: "生成中文摘要" });
    fireEvent.click(enrichBtn);

    expect(await screen.findByText("轻量级 OpenWrt 软路由配置与旁路由辅助工具")).toBeInTheDocument();
    expect(calls.some((c) => c.method === "POST" && c.url === "/api/v1/ai/items/itm_01JREPO/enrich")).toBe(true);
  });

  it("M3-1: renders /start 3-module page, switches presets, isolates custom CSS, and edits config", async () => {
    window.localStorage.clear();
    const { calls } = createMockFetch();

    renderApp("/start");

    // Module 1 (search), Module 2 (quick links), Module 3 (pinned SmartList)
    expect(await screen.findByLabelText("启动页全局检索")).toBeInTheDocument();
    expect(screen.getByText("高频工具")).toBeInTheDocument();
    expect(screen.getByText("GitHub")).toBeInTheDocument();
    expect(screen.getByText("B站软路由视频")).toBeInTheDocument();
    expect(screen.getByText("家庭软路由 OpenWrt 实操教程")).toBeInTheDocument();

    // Scoped custom CSS is mounted on /start and cached in localStorage for instant reopen.
    const styleEl = document.querySelector('style[data-markhub-start-css="true"]');
    expect(styleEl?.textContent).toContain("--mh-start-max-width: 1020px");
    expect(window.localStorage.getItem("mh_start_view_v1:work")).toContain("高频工具");

    // Switch to study preset.
    fireEvent.click(screen.getByRole("tab", { name: "学习研究" }));
    expect(await screen.findByText("精看软路由")).toBeInTheDocument();
    await waitFor(() => {
      const updatedStyle = document.querySelector('style[data-markhub-start-css="true"]');
      expect(updatedStyle?.textContent).toContain("--mh-start-max-width: 880px");
    });

    // Open editor modal, switch to custom CSS tab, update CSS, and persist via PUT /api/v1/start-page.
    fireEvent.click(screen.getByRole("button", { name: "自定义" }));
    expect(await screen.findByRole("dialog", { name: "自定义启动页配置" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "自定义 CSS" }));
    const cssBox = screen.getByLabelText("启动页自定义 CSS");
    fireEvent.change(cssBox, {
      target: { value: ".mh-start-page { --mh-start-max-width: 920px; }" },
    });
    fireEvent.click(screen.getByRole("button", { name: "保存启动页配置" }));

    await waitFor(() => {
      const putCall = calls.find((c) => c.method === "PUT" && c.url === "/api/v1/start-page");
      expect(putCall).toBeDefined();
      expect(JSON.stringify(putCall?.body)).toContain("920px");
    });

    // Leaving /start unmounts custom CSS completely so it never leaks into workbench.
    fireEvent.click(screen.getByRole("button", { name: "工作台" }));
    expect(await screen.findByText("技术")).toBeInTheDocument();
    expect(document.querySelector('style[data-markhub-start-css="true"]')).toBeNull();
  });

  it("M3-1: handles PWA Web Share Target (/share) both after login and when authenticated", async () => {
    let authed = false;
    const { calls } = createMockFetch({
      "GET /api/v1/auth/me": () =>
        authed
          ? jsonResponse({ actor: "ogas", auth_method: "session", scope: "admin", totp_enabled: false, version: "dev" })
          : jsonResponse({ title: "Unauthorized", status: 401 }, 401),
      "POST /api/v1/auth/login": () => {
        authed = true;
        return jsonResponse({ actor: "ogas", auth_method: "session", scope: "admin", totp_enabled: false, version: "dev" });
      },
      "POST /api/v1/items/check-url": () =>
        jsonResponse({
          normalized_url: "https://b23.tv/abc1234",
          canonical_key: "bilibili:video:BV1xx411c7mD",
          platform: "bilibili",
          kind: "video",
          exists: false,
          tombstoned: false,
        }),
      "POST /api/v1/items": () =>
        jsonResponse(
          {
            duplicate: false,
            item: {
              id: "itm_01JSHARE",
              url: "https://b23.tv/abc1234",
              canonical_key: "bilibili:video:BV1xx411c7mD",
              platform: "bilibili",
              kind: "video",
              title: "分享来的软路由视频",
              original_title: "分享来的软路由视频",
              note: "手机上看一半",
              meta: {},
              capture_channel: "web",
              created_at: "2026-12-24T12:00:00Z",
              updated_at: "2026-12-24T12:00:00Z",
              tags: [],
            },
          },
          201,
        ),
    });

    // 1. Unauthenticated user lands on /share?title=...&text=... -> sees continuation notice, logs in, and QuickSave opens pre-filled.
    renderApp(
      "/share?title=%E5%88%86%E4%BA%AB%E6%9D%A5%E7%9A%84%E8%BD%AF%E8%B7%AF%E7%94%B1%E8%A7%86%E9%A2%91&text=%E6%89%8B%E6%9C%BA%E4%B8%8A%E7%9C%8B%E4%B8%80%E5%8D%8A%20https%3A%2F%2Fb23.tv%2Fabc1234",
    );
    expect(await screen.findByText(/登录后将继续保存通过系统分享传入的链接/)).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("用户名"), { target: { value: "ogas" } });
    fireEvent.change(screen.getByLabelText("密码"), { target: { value: "secret1234" } });
    fireEvent.click(screen.getByRole("button", { name: "继续" }));

    const dialog = await screen.findByRole("dialog", { name: "保存新链接" });
    expect(within(dialog).getByLabelText("URL")).toHaveValue("https://b23.tv/abc1234");
    expect(within(dialog).getByLabelText("标题（可选）")).toHaveValue("分享来的软路由视频");
    expect(within(dialog).getByLabelText("个人笔记（Markdown）")).toHaveValue("手机上看一半");

    await waitFor(() => {
      expect(calls.some((c) => c.method === "POST" && c.url === "/api/v1/items/check-url")).toBe(true);
    });

    fireEvent.click(within(dialog).getByRole("button", { name: "保存条目" }));
    await waitFor(() => {
      expect(calls.some((c) => c.method === "POST" && c.url === "/api/v1/items")).toBe(true);
      expect(window.location.pathname).toBe("/");
    });
  });

  it("M3-2: configures & tests Telegram Bot in settings and submits YouTube / X / Forum imports", async () => {
    const { calls } = createMockFetch({
      "PUT /api/v1/settings": (req) =>
        jsonResponse({
          proxy: { default_url: "socks5h://127.0.0.1:7890", no_proxy: [], scopes: {} },
          webdav: {
            enabled: false,
            url: "",
            username: "",
            password_set: false,
            remote_path: "/markhub-backups",
            cron: "0 4 * * *",
            retention_count: 30,
          },
          ai: {
            enabled: false,
            recommend_enabled: false,
            enrich_enabled: false,
            enrich_paused: false,
            primary: { base_url: "", model: "", api_key_set: false },
            fallback: { base_url: "", model: "", api_key_set: false },
            prompt_version: "v1",
            configured: false,
          },
          telegram: {
            enabled: true,
            bot_token_set: true,
            allowed_chat_ids: [42001],
            poll_timeout_seconds: 25,
            ai_recommend_enabled: true,
            api_base_url: "",
            configured: true,
          },
          ui: { language: "zh-CN", theme: "system" },
          _echo: req.body,
        }),
      "POST /api/v1/imports/youtube": () =>
        jsonResponse(
          {
            id: "job_01JYT",
            kind: "import_youtube",
            source: "youtube",
            status: "queued",
            attempts: 0,
            max_attempts: 3,
            created_at: "2026-12-24T12:00:00Z",
            updated_at: "2026-12-24T12:00:00Z",
            report: {
              source: "youtube",
              phase: "queued",
              total: 1,
              processed: 0,
              created: 0,
              updated: 0,
              skipped: 0,
              tombstoned: 0,
              failed: 0,
              thumbnails_queued: 0,
              folders_created: 0,
              draft_tags_created: 0,
            },
          },
          202,
        ),
      "POST /api/v1/imports/x": () =>
        jsonResponse(
          {
            id: "job_01JX",
            kind: "import_x",
            source: "x",
            status: "queued",
            attempts: 0,
            max_attempts: 3,
            created_at: "2026-12-24T12:00:00Z",
            updated_at: "2026-12-24T12:00:00Z",
            report: {
              source: "x",
              phase: "queued",
              total: 1,
              processed: 0,
              created: 0,
              updated: 0,
              skipped: 0,
              tombstoned: 0,
              failed: 0,
              thumbnails_queued: 0,
              folders_created: 0,
              draft_tags_created: 0,
            },
          },
          202,
        ),
      "POST /api/v1/imports/forum": () =>
        jsonResponse(
          {
            id: "job_01JFORUM",
            kind: "import_forum",
            source: "forum",
            status: "queued",
            attempts: 0,
            max_attempts: 3,
            created_at: "2026-12-24T12:00:00Z",
            updated_at: "2026-12-24T12:00:00Z",
            report: {
              source: "forum",
              phase: "queued",
              total: 1,
              processed: 0,
              created: 0,
              updated: 0,
              skipped: 0,
              tombstoned: 0,
              failed: 0,
              thumbnails_queued: 0,
              folders_created: 0,
              draft_tags_created: 0,
            },
          },
          202,
        ),
    });

    // 1. Settings -> Telegram Bot tab: test connectivity & save config
    renderApp("/settings");
    fireEvent.click(await screen.findByRole("button", { name: "Telegram Bot" }));
    expect(await screen.findByText("Telegram Bot 进程内出站代理长轮询")).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText(/Bot Token/), { target: { value: "123456:test-token" } });
    fireEvent.change(screen.getByLabelText(/允许的 Chat ID 白名单/), { target: { value: "42001" } });
    fireEvent.click(screen.getByRole("button", { name: "测试 Bot 连通" }));
    expect(await screen.findByText(/连通正常 · @markhub_bot · 88 ms/)).toBeInTheDocument();

    fireEvent.click(screen.getByLabelText("启用 Telegram Bot"));
    fireEvent.click(screen.getByRole("button", { name: "保存 Telegram 设置" }));
    expect(await screen.findByText(/Telegram Bot 设置已加密保存/)).toBeInTheDocument();
    expect(calls.some((c) => c.method === "PUT" && c.url === "/api/v1/settings")).toBe(true);

    // 2. Navigate to Imports page and submit YouTube, X, and Forum imports
    fireEvent.click(screen.getByRole("button", { name: "导入与墓碑" }));

    fireEvent.click(await screen.findByRole("button", { name: "YouTube" }));
    fireEvent.change(screen.getByPlaceholderText(/Video ID,Playlist Video Creation Timestamp/), {
      target: { value: "Video ID,Time Added\ndQw4w9WgXcQ,2026-01-01T00:00:00Z" },
    });
    fireEvent.click(screen.getByRole("button", { name: "开始 YouTube 导入" }));
    expect(await screen.findByText(/YouTube 导入任务 job_01JYT/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "X / Twitter" }));
    fireEvent.change(screen.getByPlaceholderText(/karpathy/), {
      target: { value: '[{"id":"1899999999999999999","screen_name":"karpathy","full_text":"hi"}]' },
    });
    fireEvent.click(screen.getByRole("button", { name: "开始 X JSON 导入" }));
    expect(await screen.findByText(/X \/ Twitter 导入任务 job_01JX/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "论坛（Linux.DO / Reddit）" }));
    fireEvent.change(screen.getByPlaceholderText(/user_bookmark_list/), {
      target: { value: '{"items":[{"url":"https://www.nodeseek.com/post-1-1","title":"Hello"}]}' },
    });
    fireEvent.click(screen.getByRole("button", { name: "开始论坛导入" }));
    expect(await screen.findByText(/论坛导入任务 job_01JFORUM/)).toBeInTheDocument();
  });

  it("#52: renders muted parenthesized alias hints for TagInput & tag_alias search matches and removes tag_display preference", async () => {
    createMockFetch({
      "PATCH /api/v1/items/itm_01JALIAS": () => jsonResponse({
        id: "itm_01JALIAS", title: "OpenWrt Guide", url: "https://example.com/router",
        note: "", meta: {}, tags: [],
      }),
      "GET /api/v1/items": () =>
        jsonResponse({
          items: [
            {
              id: "itm_01JALIAS",
              url: "https://example.com/router",
              canonical_key: "https://example.com/router",
              platform: "web",
              kind: "link",
              title: "OpenWrt Guide",
              original_title: "OpenWrt Guide",
              note: "",
              meta: {},
              capture_channel: "web",
              created_at: "2026-12-20T08:00:00Z",
              updated_at: "2026-12-20T08:00:00Z",
              tags: [
                {
                  id: "tag_01JROUTER",
                  name: "tech/soft-router",
                  aliases: ["软路由", "openwrt", "旁路由"],
                  status: "formal",
                  description: "",
                  created_at: "2026-12-01T00:00:00Z",
                  updated_at: "2026-12-01T00:00:00Z",
                },
              ],
              matches: [
                {
                  field: "tag_alias",
                  snippet: "tech/soft-router (软路由)",
                  ranges: [{ start: 18, end: 21 }],
                },
              ],
            },
          ],
          total: 1,
          limit: 50,
          offset: 0,
        }),
    });

    renderApp("/");

    // Item search match for tag_alias renders primary name normal + (软路由) muted with subtle <mark>.
    expect(await screen.findByText("命中：标签别名")).toBeInTheDocument();
    const aliasHitMark = screen.getByText("软路由");
    expect(aliasHitMark.tagName.toLowerCase()).toBe("mark");
    expect(aliasHitMark.closest("span")?.parentElement?.textContent).toContain("tech/soft-router (软路由)");

    // Open item drawer & test primary-name match vs alias match in TagInput.
    fireEvent.click(screen.getByText("OpenWrt Guide"));
    const tagInput = await screen.findByLabelText(/标签（虚线为草稿标签/);
    // Remove pre-selected tag so tech/soft-router appears in candidate dropdown.
    fireEvent.click(screen.getByRole("button", { name: "移除标签 tech/soft-router" }));

    // Primary match: highlights primary name without rendering alias clutter.
    fireEvent.focus(tagInput);
    fireEvent.change(tagInput, { target: { value: "soft-router" } });
    const primaryMark = await screen.findByText("soft-router");
    expect(primaryMark.tagName.toLowerCase()).toBe("mark");
    const primaryBtn = primaryMark.closest("button");
    expect(primaryBtn?.textContent).toContain("#tech/soft-router");
    expect(primaryBtn?.textContent).not.toContain("(软路由)");

    // Alias match: renders #primary + muted parenthesized (旁路由) with subtle <mark>.
    fireEvent.change(tagInput, { target: { value: "旁路由" } });
    const aliasCandidateMark = await screen.findByText("旁路由");
    expect(aliasCandidateMark.tagName.toLowerCase()).toBe("mark");
    const aliasBtn = aliasCandidateMark.closest("button");
    expect(aliasBtn?.textContent).toContain("#tech/soft-router");
    expect(aliasBtn?.textContent).toContain("(旁路由)");

    // Settings -> Preferences has no tag_display control.
    fireEvent.click(screen.getByRole("button", { name: "设置" }));
    fireEvent.click(await screen.findByRole("button", { name: "外观与 Guide" }));
    expect(await screen.findByText("界面外观与语言")).toBeInTheDocument();
    expect(screen.queryByLabelText(/标签徽章优先显示/)).not.toBeInTheDocument();
  });

  it("#54 & #48: refreshes stale sidebar state on plans navigation and window focus, and aligns counts + amber pending badge", async () => {
    let agentCommitted = false;

    const { calls } = createMockFetch({
      "GET /api/v1/folders": () =>
        agentCommitted
          ? jsonResponse({
              structure_version: 10,
              inbox_count: 4,
              trash_count: 1,
              folders: [
                {
                  id: "fld_01JLIB",
                  name: "Library",
                  parent_id: null,
                  sort_order: 0,
                  is_private: false,
                  created_at: "2026-12-24T00:00:00Z",
                  updated_at: "2026-12-24T00:00:00Z",
                  item_count: 0,
                  subtree_item_count: 4,
                },
                {
                  id: "fld_01JTOOLS",
                  name: "Tools",
                  parent_id: "fld_01JLIB",
                  sort_order: 0,
                  is_private: false,
                  created_at: "2026-12-24T00:00:00Z",
                  updated_at: "2026-12-24T00:00:00Z",
                  item_count: 4,
                  subtree_item_count: 4,
                },
              ],
              tree: [
                {
                  id: "fld_01JLIB",
                  name: "Library",
                  parent_id: null,
                  sort_order: 0,
                  is_private: false,
                  created_at: "2026-12-24T00:00:00Z",
                  updated_at: "2026-12-24T00:00:00Z",
                  item_count: 0,
                  subtree_item_count: 4,
                  children: [
                    {
                      id: "fld_01JTOOLS",
                      name: "Tools",
                      parent_id: "fld_01JLIB",
                      sort_order: 0,
                      is_private: false,
                      created_at: "2026-12-24T00:00:00Z",
                      updated_at: "2026-12-24T00:00:00Z",
                      item_count: 4,
                      subtree_item_count: 4,
                      children: [],
                    },
                  ],
                },
              ],
            })
          : jsonResponse({
              structure_version: 1,
              inbox_count: 0,
              trash_count: 0,
              folders: [],
              tree: [],
            }),
      "GET /api/v1/tags": () =>
        jsonResponse({
          tags: [],
          stats: { draft_count: 2, overdue_draft_count: 0, needs_cleanup: false },
        }),
      "GET /api/v1/plans": () =>
        agentCommitted
          ? jsonResponse({
              current_structure_version: 10,
              total: 1,
              limit: 50,
              offset: 0,
              plans: [
                {
                  id: "pln_01JAGENT",
                  title: "外部 Agent 提交的目录重构",
                  actor: "claude-code",
                  status: "pending",
                  base_version: 10,
                  current_structure_version: 10,
                  is_stale: false,
                  preview_path: "/plans/pln_01JAGENT",
                  created_at: "2026-12-24T12:00:00Z",
                  summary: {
                    folders_created: 2,
                    folders_updated: 0,
                    folders_deleted: 0,
                    tags_created: 0,
                    tags_promoted: 0,
                    tags_updated: 0,
                    tags_merged: 0,
                    tags_deleted: 0,
                    items_moved: 4,
                    items_retagged: 0,
                    total_item_ops: 4,
                  },
                },
              ],
            })
          : jsonResponse({
              current_structure_version: 1,
              total: 0,
              limit: 20,
              offset: 0,
              plans: [],
            }),
      "GET /api/v1/plans/pln_01JAGENT": () =>
        jsonResponse({
          id: "pln_01JAGENT",
          title: "外部 Agent 提交的目录重构",
          actor: "claude-code",
          status: "pending",
          base_version: 10,
          current_structure_version: 10,
          is_stale: false,
          preview_path: "/plans/pln_01JAGENT",
          plan_yaml: "schema_version: 1\nbase_version: 10\n",
          created_at: "2026-12-24T12:00:00Z",
          diff: {
            intent: "建立 Library / Tools 目录",
            item_mode: "partial",
            summary: {
              folders_created: 2,
              folders_updated: 0,
              folders_deleted: 0,
              tags_created: 0,
              tags_promoted: 0,
              tags_updated: 0,
              tags_merged: 0,
              tags_deleted: 0,
              items_moved: 4,
              items_retagged: 0,
              total_item_ops: 4,
            },
            before_tree: [],
            after_tree: [],
            folder_changes: [],
            tag_changes: [],
            item_moves: [],
          },
        }),
    });

    renderApp("/");
    expect(await screen.findByText("暂无文件夹")).toBeInTheDocument();
    expect(screen.queryByText("v1")).not.toBeInTheDocument();

    // #48: Calm Draft Tags count must NOT apply px-1.5 pill padding, and nav rows share pr-3.
    const inboxBtn = screen.getByRole("button", { name: /收件箱/ });
    const draftBtn = screen.getByRole("button", { name: /草稿标签/ });
    expect(inboxBtn.className).toContain("pr-3");
    expect(draftBtn.className).toContain("pr-3");
    const calmDraftCount = await within(draftBtn).findByText("2");
    expect(calmDraftCount.className).not.toContain("px-1.5");
    await waitFor(() => {
      expect(calls.some((c) => c.method === "GET" && c.url === "/api/v1/folders")).toBe(true);
    });

    // Simulate external Agent writing folders + proposing a pending plan while tab stays open.
    agentCommitted = true;

    // Navigating to /plans observes current_structure_version=10, syncs stale Sidebar queries,
    // and opens the active pending plan review directly without a 4-tab list.
    fireEvent.click(screen.getByRole("button", { name: /待审计划/ }));
    expect(await screen.findByText("外部 Agent 提交的目录重构")).toBeInTheDocument();
    expect(await screen.findByText("Library")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: /确认执行计划/ })).toBeInTheDocument();
    expect(screen.queryByText("v10")).not.toBeInTheDocument();
    expect(screen.queryByText(/当前结构 v/)).not.toBeInTheDocument();

    // #56: Sidebar nested folder subtree renders vertical guide line (border-l).
    const toolsBtn = screen.getByRole("button", { name: "Tools" });
    expect(toolsBtn.closest("ul")?.className).toContain("border-l");

    // #54 & #48: Pending Plans nav shows amber highlight badge with right-edge compensation.
    const plansBtn = screen.getByRole("button", { name: /待审计划/ });
    const pendingBadge = within(plansBtn).getByText("1");
    expect(pendingBadge.className).toContain("bg-amber-100/80");
    expect(pendingBadge.className).toContain("-mr-[7px]");

    // #55: Status badge has whitespace-nowrap.
    const listPendingBadge = screen.getAllByText("待审").find((el) => el.tagName === "SPAN");
    expect(listPendingBadge?.className).toContain("whitespace-nowrap");

    // #54: Returning focus after staleTime (>15s) triggers background refetch on shell summary queries.
    const foldersCallsBeforeFocus = calls.filter((c) => c.method === "GET" && c.url === "/api/v1/folders").length;
    const nowSpy = vi.spyOn(Date, "now").mockReturnValue(Date.now() + 20_000);
    try {
      focusManager.setFocused(false);
      focusManager.setFocused(true);
      await waitFor(() => {
        const after = calls.filter((c) => c.method === "GET" && c.url === "/api/v1/folders").length;
        expect(after).toBeGreaterThan(foldersCallsBeforeFocus);
      });
    } finally {
      nowSpy.mockRestore();
    }
  });

  it("#54 & #57: excludes stale pending plan from active badge count and offers 1-click discard on /plans", async () => {
    let discarded = false;
    const staleSummary = {
      id: "pln_01JSTALE",
      title: "已过期计划",
      actor: "claude-code",
      status: "pending",
      base_version: 42,
      current_structure_version: 50,
      is_stale: true,
      preview_path: "/plans/pln_01JSTALE",
      created_at: "2026-12-23T10:00:00Z",
      summary: {
        folders_created: 0,
        folders_updated: 0,
        folders_deleted: 0,
        tags_created: 0,
        tags_promoted: 0,
        tags_updated: 0,
        tags_merged: 0,
        tags_deleted: 0,
        items_moved: 0,
        items_retagged: 0,
        total_item_ops: 0,
      },
    };
    const { calls } = createMockFetch({
      "GET /api/v1/plans": (req) => {
        const isPendingFilter = req.url.includes("status=pending");
        if (discarded) {
          return jsonResponse({
            current_structure_version: 50,
            total: isPendingFilter ? 0 : 1,
            limit: 50,
            offset: 0,
            plans: isPendingFilter ? [] : [{ ...staleSummary, status: "discarded", is_stale: false }],
          });
        }
        return jsonResponse({
          current_structure_version: 50,
          total: 1,
          limit: 50,
          offset: 0,
          plans: [staleSummary],
        });
      },
      "GET /api/v1/plans/pln_01JSTALE": () =>
        jsonResponse({
          ...staleSummary,
          status: discarded ? "discarded" : "pending",
          is_stale: !discarded,
          plan_yaml: "schema_version: 1\nbase_version: 42\n",
          diff: {
            intent: "旧版计划",
            item_mode: "partial",
            summary: staleSummary.summary,
            before_tree: [],
            after_tree: [],
            folder_changes: [],
            tag_changes: [],
            item_moves: [],
          },
        }),
      "POST /api/v1/plans/pln_01JSTALE/discard": () => {
        discarded = true;
        return jsonResponse({
          ...staleSummary,
          status: "discarded",
          is_stale: false,
          plan_yaml: "schema_version: 1\nbase_version: 42\n",
          diff: {
            intent: "旧版计划",
            item_mode: "partial",
            summary: staleSummary.summary,
            before_tree: [],
            after_tree: [],
            folder_changes: [],
            tag_changes: [],
            item_moves: [],
          },
        });
      },
    });

    renderApp("/");
    const plansBtn = await screen.findByRole("button", { name: /待审计划/ });
    const staleCue = await within(plansBtn).findByText("已过期");
    expect(staleCue.className).not.toContain("bg-amber-100/80");
    expect(within(plansBtn).queryByText("1")).not.toBeInTheDocument();
    expect(plansBtn.getAttribute("title")).toContain("已过期");

    // Clicking 待审计划 opens the stale plan directly with a stale banner and 1-click discard.
    fireEvent.click(plansBtn);
    expect(await screen.findByText(/该计划已过期（基线 v42 ≠ 当前结构 v50）/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /确认执行计划/ })).toBeDisabled();

    fireEvent.click(screen.getByRole("button", { name: /一键放弃过期计划/ }));
    await waitFor(() => {
      expect(calls.some((c) => c.method === "POST" && c.url === "/api/v1/plans/pln_01JSTALE/discard")).toBe(true);
    });
    // Transitions cleanly to empty state with collapsible history containing the discarded plan.
    expect(await screen.findByText("当前无待审变更计划")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: /历史计划记录（1）/ })).toBeInTheDocument();
  });

  it("#57: /plans shows direct review with mid-flight warnings, or clean empty state with manual submit and collapsible history", async () => {
    const appliedHistory = {
      id: "pln_01JHIST",
      title: "历史已应用计划",
      actor: "claude-code",
      status: "applied",
      base_version: 40,
      current_structure_version: 42,
      is_stale: false,
      snapshot_id: "snp_01JPRE",
      preview_path: "/plans/pln_01JHIST",
      created_at: "2026-12-20T10:00:00Z",
      applied_at: "2026-12-20T10:05:00Z",
      summary: {
        folders_created: 1,
        folders_updated: 0,
        folders_deleted: 0,
        tags_created: 0,
        tags_promoted: 0,
        tags_updated: 0,
        tags_merged: 0,
        tags_deleted: 0,
        items_moved: 2,
        items_retagged: 0,
        total_item_ops: 2,
      },
    };

    // 1. Empty state when no active pending plan exists: manual YAML form shows operational base_version, history is collapsed by default.
    createMockFetch({
      "GET /api/v1/plans": (req) => {
        if (req.url.includes("status=pending")) {
          return jsonResponse({ current_structure_version: 42, total: 0, limit: 20, offset: 0, plans: [] });
        }
        return jsonResponse({
          current_structure_version: 42,
          total: 1,
          limit: 50,
          offset: 0,
          plans: [appliedHistory],
        });
      },
      "GET /api/v1/plans/pln_01JHIST": () =>
        jsonResponse({
          ...appliedHistory,
          plan_yaml: "schema_version: 1\nbase_version: 40\n",
          diff: {
            intent: "历史重构",
            item_mode: "partial",
            summary: appliedHistory.summary,
            before_tree: [],
            after_tree: [],
            folder_changes: [],
            tag_changes: [],
            item_moves: [],
          },
        }),
    });

    renderApp("/plans");
    expect(await screen.findByText("当前无待审变更计划")).toBeInTheDocument();
    expect(screen.queryByText(/当前结构 v42/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "全部" })).not.toBeInTheDocument();

    // Opening manual YAML submit reveals operational base_version hint.
    fireEvent.click(screen.getByRole("button", { name: /手动提交 YAML/ }));
    expect(await screen.findByText(/需匹配 base_version: 42/)).toBeInTheDocument();

    // History is collapsed by default; expanding shows historical plan and navigates to /plans/:id.
    expect(screen.queryByText("历史已应用计划")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /历史计划记录（1）/ }));
    const histItem = await screen.findByText("历史已应用计划");
    fireEvent.click(histItem);
    expect(await screen.findByText(/历史重构/)).toBeInTheDocument();
    expect(window.location.pathname).toBe("/plans/pln_01JHIST");

    // 2. Direct /plans review surfaces mid-flight warnings cleanly before apply.
    cleanup();
    createMockFetch({
      "GET /api/v1/plans/pln_01JTEST": () =>
        jsonResponse({
          id: "pln_01JTEST",
          title: "带实时提醒的待审计划",
          actor: "claude-code",
          status: "pending",
          base_version: 42,
          current_structure_version: 42,
          is_stale: false,
          preview_path: "/plans/pln_01JTEST",
          plan_yaml: "schema_version: 1\nbase_version: 42\n",
          created_at: "2026-12-23T10:00:00Z",
          diff: {
            intent: "重构并清理旧目录",
            item_mode: "full",
            summary: {
              folders_created: 0,
              folders_updated: 0,
              folders_deleted: 1,
              tags_created: 0,
              tags_promoted: 0,
              tags_updated: 0,
              tags_merged: 0,
              tags_deleted: 0,
              items_moved: 1,
              items_retagged: 0,
              total_item_ops: 1,
            },
            before_tree: [],
            after_tree: [],
            folder_changes: [],
            tag_changes: [],
            item_moves: [],
            warnings: [
              {
                code: "item_trashed_skipped",
                message: "skipped trashed",
                item_id: "itm_1",
                item_title: "已进回收站的书签",
              },
              {
                code: "item_moved_to_inbox_deleted_folder",
                message: "moved to inbox",
                item_id: "itm_2",
                item_title: "迟到新收藏",
                folder_id: "fld_old",
                folder_name: "旧目录",
              },
            ],
          },
        }),
    });

    renderApp("/plans");
    expect(await screen.findByText("带实时提醒的待审计划")).toBeInTheDocument();
    expect(await screen.findByText(/执行前实时变更提醒（2）/)).toBeInTheDocument();
    expect(screen.getByText(/已进回收站的书签.*自动跳过/)).toBeInTheDocument();
    expect(screen.getByText(/迟到新收藏.*旧目录.*收件箱/)).toBeInTheDocument();
  });

  it("#55 & #56: DiffView prevents badge/header wrapping and shows recursive subtree counts with tree guides", async () => {
    const sampleTree: DiffFolderNodeDTO = {
      id: "fld_lib",
      name: "Library",
      item_count: 0,
      children: [
        {
          id: "fld_ent",
          name: "Entertainment",
          item_count: 1,
          change: "updated",
          children: [
            {
              id: "fld_anime",
              name: "Anime-Video",
              item_count: 4,
              change: "added",
              children: [],
            },
          ],
        },
        {
          id: "fld_tools",
          name: "Tools",
          item_count: 2,
          children: [],
        },
      ],
    };
    expect(computeDiffSubtreeCount(sampleTree)).toBe(7);

    createMockFetch({
      "GET /api/v1/plans/pln_01JTEST": () =>
        jsonResponse({
          id: "pln_01JTEST",
          title: "多级目录与标签合并测试",
          actor: "claude-code",
          status: "pending",
          base_version: 42,
          current_structure_version: 42,
          is_stale: false,
          preview_path: "/plans/pln_01JTEST",
          plan_yaml: "schema_version: 1\nbase_version: 42\n",
          created_at: "2026-12-24T10:00:00Z",
          diff: {
            intent: "整理三层目录并合并长说明标签",
            item_mode: "partial",
            summary: {
              folders_created: 1,
              folders_updated: 1,
              folders_deleted: 0,
              tags_created: 0,
              tags_promoted: 0,
              tags_updated: 0,
              tags_merged: 1,
              tags_deleted: 0,
              items_moved: 4,
              items_retagged: 0,
              total_item_ops: 4,
            },
            before_tree: [{ id: "fld_lib", name: "Library", item_count: 0, children: [] }],
            after_tree: [sampleTree],
            folder_changes: [],
            tag_changes: [
              {
                action: "merged",
                id: "tag_old",
                name: "very-long-tag-name-for-layout-stress-test",
                into_name: "tech/soft-router",
                add_as_alias: true,
                details: ["这是一段非常长的标签合并说明文本用于测试第一列操作徽章与最后一列影响条目表头绝不会竖向换行"],
                affected_items: 12,
              },
            ],
            item_moves: [],
          },
        }),
    });

    renderApp("/plans/pln_01JTEST");

    expect(await screen.findByText("多级目录与标签合并测试")).toBeInTheDocument();

    // #56: Parent container folders display recursive subtree totals instead of 0, plus nested guide lines.
    const animeRow = screen.getByText("Anime-Video");
    expect(animeRow.closest("ul")?.className).toContain("border-l");
    const entRow = screen.getByText("Entertainment").closest("div")?.parentElement;
    expect(entRow?.textContent).toContain("5");
    expect(entRow?.textContent).toContain("(直属 1)");
    const libCount = screen.getByTitle("子树共 7 条");
    expect(libCount.textContent).toBe("7");

    // #55: TagChangesTable headers and action badges stay single-line via whitespace-nowrap.
    const actionHeader = screen.getByRole("columnheader", { name: "操作" });
    const affectedHeader = screen.getByRole("columnheader", { name: "影响条目" });
    expect(actionHeader.className).toContain("whitespace-nowrap");
    expect(affectedHeader.className).toContain("whitespace-nowrap");

    const mergeBadge = screen.getByText("合并");
    expect(mergeBadge.className).toContain("whitespace-nowrap");
    expect(mergeBadge.className).toContain("inline-flex");
  });

  it("handles click-out thumbnail auto-backfill, manual force refresh, cache-busted URLs, and icon framing (#63)", async () => {
    const itemsFixture = [
      {
        id: "itm_01JCOVER",
        url: "https://www.bilibili.com/video/BV1xx411c7mD",
        canonical_key: "bilibili:video:BV1xx411c7mD",
        platform: "bilibili",
        kind: "video",
        title: "封面视频条目",
        original_title: "封面视频条目",
        note: "",
        thumbnail_path: "aa/itm_01JCOVER.webp",
        meta: { thumbnail_kind: "cover", thumbnail_width: 640, thumbnail_height: 360 },
        capture_channel: "web",
        created_at: "2026-12-20T08:00:00Z",
        updated_at: "2026-12-20T08:00:00Z",
        tags: [],
      },
      {
        id: "itm_01JICON",
        url: "https://docs.example.com/guide",
        canonical_key: "url:https://docs.example.com/guide",
        platform: "web",
        kind: "link",
        title: "文档站点图标条目",
        original_title: "文档站点图标条目",
        note: "",
        thumbnail_path: "bb/itm_01JICON.webp",
        meta: { thumbnail_kind: "icon", thumbnail_width: 64, thumbnail_height: 64 },
        capture_channel: "web",
        created_at: "2026-12-21T08:00:00Z",
        updated_at: "2026-12-21T09:30:00Z",
        tags: [],
      },
      {
        id: "itm_01JBLANK",
        url: "https://blog.example.com/no-thumb",
        canonical_key: "url:https://blog.example.com/no-thumb",
        platform: "web",
        kind: "link",
        title: "无缩略图网页条目",
        original_title: "无缩略图网页条目",
        note: "",
        meta: {},
        capture_channel: "web",
        created_at: "2026-12-22T08:00:00Z",
        updated_at: "2026-12-22T08:00:00Z",
        tags: [],
      },
    ];

    const { calls } = createMockFetch({
      "GET /api/v1/items": () =>
        jsonResponse({
          items: itemsFixture,
          total: itemsFixture.length,
          limit: 50,
          offset: 0,
        }),
      "POST /api/v1/items/itm_01JBLANK/thumbnail/refresh": () =>
        jsonResponse({
          item_id: "itm_01JBLANK",
          status: "queued",
          job_id: "job_backfill_1",
        }),
      "POST /api/v1/items/itm_01JCOVER/thumbnail/refresh": () =>
        jsonResponse({
          item_id: "itm_01JCOVER",
          status: "queued",
          job_id: "job_force_1",
        }),
    });

    renderApp("/");
    expect(await screen.findByText("封面视频条目")).toBeInTheDocument();
    expect(screen.getByText("文档站点图标条目")).toBeInTheDocument();
    expect(screen.getByText("无缩略图网页条目")).toBeInTheDocument();

    // 1. Verify cache-busted ?v= query param + object-cover vs object-contain framing in List view.
    const listImgs = Array.from(document.querySelectorAll("img"));
    const coverImg = listImgs.find((img) =>
      img.getAttribute("src")?.includes("/api/v1/thumbnails/itm_01JCOVER"),
    );
    const iconImg = listImgs.find((img) =>
      img.getAttribute("src")?.includes("/api/v1/thumbnails/itm_01JICON"),
    );
    expect(coverImg?.getAttribute("src")).toBe(
      "/api/v1/thumbnails/itm_01JCOVER?v=2026-12-20T08%3A00%3A00Z",
    );
    expect(coverImg?.className).toContain("object-cover");
    expect(iconImg?.getAttribute("src")).toBe(
      "/api/v1/thumbnails/itm_01JICON?v=2026-12-21T09%3A30%3A00Z",
    );
    expect(iconImg?.className).toContain("object-contain");

    // 2. Verify Card view also renders icon thumbnail centered with object-contain instead of stretching.
    fireEvent.click(screen.getByRole("button", { name: "卡片" }));
    const cardIconImg = Array.from(document.querySelectorAll("img")).find((img) =>
      img.getAttribute("src")?.includes("/api/v1/thumbnails/itm_01JICON"),
    );
    expect(cardIconImg?.className).toContain("object-contain");

    // Switch back to List view and click outbound links:
    fireEvent.click(screen.getByRole("button", { name: /列表/ }));
    const outboundLinks = screen.getAllByRole("link", { name: "打开原始链接" });
    expect(outboundLinks).toHaveLength(3);

    // 3a. Clicking outbound link for item WITH thumbnail_path does NOT trigger refresh.
    fireEvent.click(outboundLinks[0]);
    expect(
      calls.filter((c) => c.url.includes("/thumbnail/refresh")),
    ).toHaveLength(0);

    // 3b. Clicking outbound link for item WITHOUT thumbnail_path fires keepalive POST force=false.
    fireEvent.click(outboundLinks[2]);
    await waitFor(() => {
      const backfillCalls = calls.filter(
        (c) =>
          c.method === "POST" &&
          c.url === "/api/v1/items/itm_01JBLANK/thumbnail/refresh",
      );
      expect(backfillCalls).toHaveLength(1);
      expect(backfillCalls[0].keepalive).toBe(true);
      expect(backfillCalls[0].body).toEqual({ force: false });
    });

    // 4. Open Detail Drawer for blank item, verify 「访问」 link triggers backfill too.
    fireEvent.click(screen.getByText("无缩略图网页条目"));
    const drawer = await screen.findByLabelText("条目详情");
    fireEvent.click(within(drawer).getByRole("link", { name: /访问/ }));
    await waitFor(() => {
      const backfillCalls = calls.filter(
        (c) =>
          c.method === "POST" &&
          c.url === "/api/v1/items/itm_01JBLANK/thumbnail/refresh",
      );
      expect(backfillCalls).toHaveLength(2);
      expect(backfillCalls[1].keepalive).toBe(true);
      expect(backfillCalls[1].body).toEqual({ force: false });
    });

    // 5. Open Detail Drawer for cover item and click manual 「刷新缩略图」 -> POST force: true.
    fireEvent.click(screen.getByText("封面视频条目"));
    const coverDrawer = await screen.findByLabelText("条目详情");
    const drawerImg = coverDrawer.querySelector("img");
    expect(drawerImg?.getAttribute("src")).toBe(
      "/api/v1/thumbnails/itm_01JCOVER?v=2026-12-20T08%3A00%3A00Z",
    );

    fireEvent.click(within(coverDrawer).getByRole("button", { name: /刷新缩略图/ }));
    await waitFor(() => {
      const forceCalls = calls.filter(
        (c) =>
          c.method === "POST" &&
          c.url === "/api/v1/items/itm_01JCOVER/thumbnail/refresh",
      );
      expect(forceCalls).toHaveLength(1);
      expect(forceCalls[0].body).toEqual({ force: true });
    });
    expect(
      await within(coverDrawer).findByText(/已加入缩略图刷新队列/),
    ).toBeInTheDocument();
  });

  it("de-emphasizes platform in everyday browsing/saving UI while keeping platform in SmartList and Imports (#50)", async () => {
    const itemsFixture = [
      {
        id: "itm_01JDOCS",
        url: "https://docs.rs/tokio/latest/tokio/",
        canonical_key: "url:https://docs.rs/tokio/latest/tokio/",
        platform: "web",
        kind: "link",
        title: "Tokio Rust Docs",
        original_title: "Tokio Rust Docs",
        note: "",
        meta: {},
        capture_channel: "web",
        created_at: "2026-12-22T08:00:00Z",
        updated_at: "2026-12-22T08:00:00Z",
        tags: [],
      },
      {
        id: "itm_01JBILI",
        url: "https://www.bilibili.com/video/BV1xx411c7mD",
        canonical_key: "bilibili:video:BV1xx411c7mD",
        platform: "bilibili",
        kind: "video",
        title: "软路由实操视频",
        original_title: "软路由实操视频",
        note: "",
        meta: { uploader: "网络实验室", duration: 605 },
        capture_channel: "web",
        created_at: "2026-12-21T08:00:00Z",
        updated_at: "2026-12-21T08:00:00Z",
        tags: [],
      },
    ];

    createMockFetch({
      "GET /api/v1/items": () =>
        jsonResponse({
          items: itemsFixture,
          total: itemsFixture.length,
          limit: 50,
          offset: 0,
        }),
      "POST /api/v1/items/check-url": () =>
        jsonResponse({
          normalized_url: "https://docs.rs/serde/latest/serde/",
          canonical_key: "url:https://docs.rs/serde/latest/serde/",
          platform: "web",
          kind: "link",
          exists: false,
          tombstoned: false,
        }),
    });

    renderApp("/");
    expect(await screen.findByText("Tokio Rust Docs")).toBeInTheDocument();

    // 1. Main workbench toolbar has no hardcoded platform dropdown, but keeps kind filter & sort.
    expect(screen.queryByLabelText("按平台筛选")).not.toBeInTheDocument();
    expect(screen.queryByText("全部平台")).not.toBeInTheDocument();
    expect(screen.getByLabelText("按类型筛选")).toBeInTheDocument();
    expect(screen.getByLabelText("排序方式")).toBeInTheDocument();

    // 2. List, Card, and Table views display clean URLs instead of hardcoded platform labels ("网页", "B 站").
    expect(screen.getByText("docs.rs/tokio/latest/tokio")).toBeInTheDocument();
    expect(screen.getByText("bilibili.com/video/BV1xx411c7mD")).toBeInTheDocument();
    expect(screen.queryByText(/网页 · 链接/)).not.toBeInTheDocument();
    expect(screen.queryByText(/B 站 · 视频/)).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "卡片" }));
    expect(screen.getByText("docs.rs/tokio/latest/tokio")).toBeInTheDocument();
    expect(screen.getByText("bilibili.com/video/BV1xx411c7mD")).toBeInTheDocument();
    expect(screen.queryByText("B 站")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "表格" }));
    expect(screen.getByText("docs.rs/tokio/latest/tokio")).toBeInTheDocument();
    expect(screen.getByText("bilibili.com/video/BV1xx411c7mD")).toBeInTheDocument();
    expect(screen.queryByText("语言 / 类型")).not.toBeInTheDocument();
    expect(screen.queryByText("Stars")).not.toBeInTheDocument();

    // 3. ItemDetailDrawer header shows real domain + kind instead of "网页".
    fireEvent.click(screen.getByText("Tokio Rust Docs"));
    const drawer = await screen.findByLabelText("条目详情");
    expect(within(drawer).getByText("docs.rs")).toBeInTheDocument();
    expect(within(drawer).getByText("链接")).toBeInTheDocument();
    expect(within(drawer).queryByText("网页")).not.toBeInTheDocument();
    fireEvent.click(within(drawer).getByRole("button", { name: "关闭详情抽屉" }));

    // 4. QuickSaveModal shows real domain + kind on URL check instead of "网页".
    fireEvent.click(screen.getByRole("button", { name: "保存链接" }));
    const quickDialog = await screen.findByRole("dialog", { name: "保存新链接" });
    const urlInput = within(quickDialog).getByLabelText("URL");
    fireEvent.change(urlInput, { target: { value: "https://docs.rs/serde/latest/serde/" } });
    fireEvent.blur(urlInput);
    expect(await within(quickDialog).findByText("docs.rs")).toBeInTheDocument();
    expect(within(quickDialog).getByText("链接")).toBeInTheDocument();
    expect(within(quickDialog).queryByText("网页")).not.toBeInTheDocument();
    fireEvent.click(within(quickDialog).getByRole("button", { name: "关闭弹窗" }));

    // 5. CommandPalette shows real domain + kind without hardcoded platformLabel.
    fireEvent.keyDown(window, { key: "k", metaKey: true });
    const palette = await screen.findByRole("dialog", { name: "全局命令面板" });
    fireEvent.change(within(palette).getByPlaceholderText(/搜索标题、笔记/), {
      target: { value: "Tokio" },
    });
    expect(await within(palette).findByText("docs.rs")).toBeInTheDocument();
    expect(within(palette).queryByText(/网页 · 链接/)).not.toBeInTheDocument();
    fireEvent.keyDown(window, { key: "Escape" });

    // 6. SmartListDialog defaults new condition rules to tag_id while keeping platform selectable.
    fireEvent.click(screen.getByRole("button", { name: "新建 SmartList 视图" }));
    const slDialog = await screen.findByRole("dialog", { name: "新建 SmartList 视图" });
    fireEvent.click(within(slDialog).getByRole("button", { name: "添加条件" }));
    const fieldSelect = within(slDialog).getByLabelText("条件字段") as HTMLSelectElement;
    expect(fieldSelect.value).toBe("tag_id");
    expect(within(fieldSelect).getByRole("option", { name: "平台 (platform)" })).toBeInTheDocument();
    fireEvent.change(fieldSelect, { target: { value: "platform" } });
    expect(within(slDialog).getByLabelText("选择平台")).toBeInTheDocument();
    fireEvent.click(within(slDialog).getByRole("button", { name: "关闭视图编辑器" }));

    // 7. StartPage live search shows real domain + kind without hardcoded platformLabel.
    fireEvent.click(screen.getByRole("button", { name: /\/start/ }));
    const startSearch = await screen.findByLabelText("启动页全局检索");
    fireEvent.change(startSearch, { target: { value: "Tokio" } });
    expect(await screen.findByText("docs.rs")).toBeInTheDocument();
    expect(screen.queryByText(/网页 · 链接/)).not.toBeInTheDocument();

    // 8. Imports/Tombstones keeps its platform filter intact.
    fireEvent.click(screen.getByRole("button", { name: "工作台" }));
    fireEvent.click(await screen.findByRole("button", { name: "导入与墓碑" }));
    fireEvent.click(await screen.findByRole("button", { name: /墓碑列表/ }));
    expect(await screen.findByLabelText("按平台筛选墓碑")).toBeInTheDocument();
  });

  it("#89: displays the server build in settings only after successful login", async () => {
    createMockFetch({
      "GET /api/v1/auth/me": () => jsonResponse({ status: 401 }, 401),
      "POST /api/v1/auth/login": () =>
        jsonResponse({ actor: "admin", auth_method: "session", scope: "admin", totp_enabled: false, version: "v1.2.3" }),
    });
    renderApp("/settings");
    fireEvent.change(await screen.findByLabelText("用户名"), { target: { value: "admin" } });
    expect(screen.queryByText(/v1\.2\.3/)).not.toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("密码"), { target: { value: "test-password" } });
    fireEvent.click(screen.getByRole("button", { name: "继续" }));
    expect(await screen.findByText("MarkHub v1.2.3")).toBeInTheDocument();
  });

  it("#104: keeps revoked tokens folded separately even when names are reused", async () => {
    const token = {
      id: "tok_current", name: "zen-ext", scope: "read_write",
      token_prefix: "mh_current", created_at: "2026-12-10T00:00:00Z",
    };
    const revokedAt = "2026-12-11T00:00:00Z";
    let revoked = false;
    createMockFetch({
      "GET /api/v1/tokens": () => jsonResponse({
        tokens: [
          { ...token, revoked_at: revoked ? revokedAt : undefined },
          { ...token, id: "tok_old", token_prefix: "mh_old", revoked_at: revokedAt },
        ],
      }),
      "DELETE /api/v1/tokens/tok_current": () => {
        revoked = true;
        return jsonResponse({ ok: true });
      },
    });
    renderApp("/settings");
    expect(await screen.findByText("mh_current…")).toBeVisible();
    expect(screen.getByText("mh_old…")).not.toBeVisible();
    expect(screen.getByText("已吊销 (1)")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "吊销" }));
    const toggle = await screen.findByText("已吊销 (2)");
    expect(screen.getByText("暂无有效 API Token")).toBeVisible();
    expect(screen.getByText("mh_current…")).not.toBeVisible();
    fireEvent.click(toggle);
    expect(screen.getByText("mh_current…")).toBeVisible();
    expect(screen.getByText("mh_old…")).toBeVisible();
    expect(screen.queryByRole("button", { name: "吊销" })).not.toBeInTheDocument();
  });

  it("#104: omits the history toggle when no tokens have been issued", async () => {
    createMockFetch({ "GET /api/v1/tokens": () => jsonResponse({ tokens: [] }) });
    renderApp("/settings");
    expect(await screen.findByText("暂无有效 API Token")).toBeVisible();
    expect(screen.queryByText(/已吊销/)).not.toBeInTheDocument();
  });

  it("#49: updates admin username alongside password in Security settings and refreshes displayed username", async () => {
    let currentActor = "ogas";
    const { calls } = createMockFetch({
      "GET /api/v1/auth/me": () =>
        jsonResponse({
          actor: currentActor,
          version: "dev",
          auth_method: "session",
          scope: "admin",
          totp_enabled: false,
        }),
      "POST /api/v1/auth/username": (req) => {
        const body = req.body as { current_password?: string; new_username?: string };
        if (body.current_password !== "super-secret-password") {
          return jsonResponse({ detail: "unauthorized" }, 401);
        }
        currentActor = body.new_username ?? currentActor;
        return jsonResponse({
          actor: currentActor,
          version: "dev",
          auth_method: "session",
          scope: "admin",
          totp_enabled: false,
        });
      },
    });

    renderApp("/settings");

    // Shows grouped admin account card, current username, and MARKHUB_INIT_* note.
    expect(await screen.findByText("管理员账号")).toBeInTheDocument();
    expect(screen.getByText("MarkHub dev")).toBeInTheDocument();
    expect(screen.getByTestId("current-admin-username")).toHaveTextContent("ogas");
    expect(screen.getByText(/MARKHUB_INIT_USER/)).toBeInTheDocument();
    expect(screen.getByText(/MARKHUB_INIT_PASS/)).toBeInTheDocument();

    const usernameInput = screen.getByLabelText("新用户名");
    const usernamePassInput = screen.getByLabelText("当前密码（修改用户名确认）");
    const submitUsernameBtn = screen.getByRole("button", { name: "更新用户名" });

    // Empty / whitespace input fails client-side validation without hitting API.
    fireEvent.change(usernameInput, { target: { value: "   " } });
    fireEvent.click(submitUsernameBtn);
    expect(await screen.findByRole("alert")).toHaveTextContent("请输入新用户名");
    expect(calls.some((c) => c.method === "POST" && c.url === "/api/v1/auth/username")).toBe(false);

    // Identical username fails client-side validation.
    fireEvent.change(usernameInput, { target: { value: "ogas" } });
    fireEvent.change(usernamePassInput, { target: { value: "super-secret-password" } });
    fireEvent.click(submitUsernameBtn);
    expect(await screen.findByRole("alert")).toHaveTextContent("新用户名与当前用户名相同");

    // Wrong current password surfaces localized error from 401 response.
    fireEvent.change(usernameInput, { target: { value: "ogas_new" } });
    fireEvent.change(usernamePassInput, { target: { value: "wrong-password" } });
    fireEvent.click(submitUsernameBtn);
    expect(await screen.findByRole("alert")).toHaveTextContent("当前密码不正确");

    // Valid username update trims whitespace, succeeds, and updates both Settings and Sidebar.
    fireEvent.change(usernameInput, { target: { value: "  ogas_new  " } });
    fireEvent.change(usernamePassInput, { target: { value: "super-secret-password" } });
    fireEvent.click(submitUsernameBtn);

    expect(await screen.findByText(/用户名已更新为 ogas_new/)).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByTestId("current-admin-username")).toHaveTextContent("ogas_new");
    });
    // Sidebar footer also reflects the updated username immediately.
    expect(screen.getAllByText("ogas_new").length).toBeGreaterThanOrEqual(2);
    const renameCall = calls
      .filter((c) => c.method === "POST" && c.url === "/api/v1/auth/username")
      .at(-1);
    expect(renameCall?.body).toEqual({
      current_password: "super-secret-password",
      new_username: "ogas_new",
    });
  });

  it("provides Raindrop-style Item context menus across List/Card/Table views, multi-select batch actions, Trash actions, and native right-click bypass (#61)", async () => {
    const trashedItem = {
      id: "itm_01JTRASH",
      url: "https://example.com/trashed",
      canonical_key: "url:https://example.com/trashed",
      platform: "web",
      kind: "link",
      title: "回收站待处理条目",
      original_title: "回收站待处理条目",
      note: "",
      meta: {},
      capture_channel: "web",
      deleted_at: "2026-12-23T08:00:00Z",
      created_at: "2026-12-20T08:00:00Z",
      updated_at: "2026-12-23T08:00:00Z",
      tags: [],
    };

    const { mockFn, calls } = createMockFetch({
      "GET /api/v1/items": (req) => {
        if (req.url.includes("trash=true")) {
          return jsonResponse({ items: [trashedItem], total: 1, limit: 50, offset: 0 });
        }
        return jsonResponse({
          items: [
            {
              id: "itm_01JVIDEO",
              url: "https://www.bilibili.com/video/BV1xx411c7mD",
              canonical_key: "bilibili:video:BV1xx411c7mD",
              platform: "bilibili",
              kind: "video",
              title: "家庭软路由 OpenWrt 实操教程",
              original_title: "家庭软路由 OpenWrt 实操教程",
              note: "重点看 **P2** 的旁路由配置",
              folder_id: "fld_01JNET",
              folder_name: "家庭网络",
              thumbnail_path: "itm_01JVIDEO.webp",
              meta: { uploader: "网络极客", duration: 605 },
              capture_channel: "import",
              created_at: "2026-12-20T08:00:00Z",
              updated_at: "2026-12-20T08:00:00Z",
              tags: [],
            },
            {
              id: "itm_01JREPO",
              url: "https://github.com/example/openwrt-tool",
              canonical_key: "github:repo:example/openwrt-tool",
              platform: "github",
              kind: "repo",
              title: "example/openwrt-tool",
              original_title: "example/openwrt-tool",
              note: "",
              meta: { primary_language: "Go", stars: 1280 },
              capture_channel: "import",
              created_at: "2026-12-19T08:00:00Z",
              updated_at: "2026-12-19T08:00:00Z",
              tags: [],
            },
          ],
          total: 2,
          limit: 50,
          offset: 0,
        });
      },
      "PATCH /api/v1/items/itm_01JVIDEO": (req) =>
        jsonResponse({
          id: "itm_01JVIDEO",
          url: "https://www.bilibili.com/video/BV1xx411c7mD",
          canonical_key: "bilibili:video:BV1xx411c7mD",
          platform: "bilibili",
          kind: "video",
          title: "家庭软路由 OpenWrt 实操教程",
          original_title: "家庭软路由 OpenWrt 实操教程",
          note: "重点看 **P2** 的旁路由配置",
          folder_id: (req.body as { folder_id?: string | null })?.folder_id ?? undefined,
          meta: {},
          capture_channel: "import",
          created_at: "2026-12-20T08:00:00Z",
          updated_at: "2026-12-24T08:00:00Z",
          tags: [],
        }),
      "POST /api/v1/items/itm_01JVIDEO/thumbnail/refresh": () =>
        jsonResponse({ status: "queued", job_id: "job_thumb_1" }),
      "DELETE /api/v1/items/itm_01JVIDEO": () => jsonResponse({ ok: true }),
      "DELETE /api/v1/items/itm_01JREPO": () => jsonResponse({ ok: true }),
      "POST /api/v1/items/batch": () =>
        jsonResponse({
          dry_run: false,
          matched_count: 2,
          updated_count: 2,
          items_moved: 2,
          items_retagged: 0,
          structure_version: 43,
          changes: [],
        }),
      "POST /api/v1/items/itm_01JTRASH/restore": () =>
        jsonResponse({ ...trashedItem, deleted_at: undefined }),
      "DELETE /api/v1/items/itm_01JTRASH/purge": () => jsonResponse({ ok: true }),
    });
    vi.stubGlobal("fetch", mockFn);

    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
    const openSpy = vi.spyOn(window, "open").mockImplementation(() => null);
    const confirmSpy = vi.spyOn(window, "confirm").mockReturnValue(true);

    renderApp("/");
    const listItemHeading = await screen.findByText("家庭软路由 OpenWrt 实操教程");

    // 1. Shift + Right-Click preserves native menu
    fireEvent.contextMenu(listItemHeading, { shiftKey: true, clientX: 120, clientY: 120 });
    expect(screen.queryByRole("menu", { name: "条目操作菜单" })).not.toBeInTheDocument();

    // 2. Right-click inside search input preserves native menu
    const searchInput = screen.getByLabelText("检索书签元数据");
    fireEvent.contextMenu(searchInput, { clientX: 100, clientY: 50 });
    expect(screen.queryByRole("menu", { name: "条目操作菜单" })).not.toBeInTheDocument();

    // 3. Right-click with selected text preserves native menu
    const selSpy = vi.spyOn(window, "getSelection").mockReturnValue({
      toString: () => "OpenWrt",
    } as Selection);
    fireEvent.contextMenu(listItemHeading, { clientX: 120, clientY: 120 });
    expect(screen.queryByRole("menu", { name: "条目操作菜单" })).not.toBeInTheDocument();
    selSpy.mockRestore();

    // 4. List view item context menu: Copy URL + toast
    fireEvent.contextMenu(listItemHeading, { clientX: 140, clientY: 160 });
    const listMenu = await screen.findByRole("menu", { name: "条目操作菜单" });
    expect(within(listMenu).getByRole("menuitem", { name: "在新标签页打开" })).toBeInTheDocument();
    expect(within(listMenu).getByRole("menuitem", { name: "复制链接" })).toBeInTheDocument();
    expect(within(listMenu).getByRole("menuitem", { name: "编辑详情" })).toBeInTheDocument();
    expect(within(listMenu).getByRole("menuitem", { name: "移动到文件夹…" })).toBeInTheDocument();
    expect(within(listMenu).getByRole("menuitem", { name: "刷新缩略图" })).toBeInTheDocument();
    expect(within(listMenu).getByRole("menuitem", { name: "移入回收站" })).toBeInTheDocument();

    fireEvent.click(within(listMenu).getByRole("menuitem", { name: "复制链接" }));
    expect(writeText).toHaveBeenCalledWith("https://www.bilibili.com/video/BV1xx411c7mD");
    expect(await screen.findByRole("status")).toHaveTextContent("已复制链接");

    // 5. Open in new tab + Refresh thumbnail (force: true) + Move to Inbox via submenu
    fireEvent.contextMenu(listItemHeading, { clientX: 140, clientY: 160 });
    fireEvent.click(screen.getByRole("menuitem", { name: "在新标签页打开" }));
    expect(openSpy).toHaveBeenCalledWith(
      "https://www.bilibili.com/video/BV1xx411c7mD",
      "_blank",
      "noopener,noreferrer",
    );

    fireEvent.contextMenu(listItemHeading, { clientX: 140, clientY: 160 });
    fireEvent.click(screen.getByRole("menuitem", { name: "刷新缩略图" }));
    await waitFor(() => {
      expect(
        calls.some(
          (c) =>
            c.method === "POST" &&
            c.url === "/api/v1/items/itm_01JVIDEO/thumbnail/refresh" &&
            (c.body as { force?: boolean })?.force === true,
        ),
      ).toBe(true);
    });
    expect(await screen.findByRole("status")).toHaveTextContent("已加入缩略图刷新队列");

    fireEvent.contextMenu(listItemHeading, { clientX: 140, clientY: 160 });
    fireEvent.click(screen.getByRole("menuitem", { name: "移动到文件夹…" }));
    const moveDialog = await screen.findByRole("dialog", { name: "移动到文件夹" });
    expect(within(moveDialog).getByRole("option", { name: /收件箱 \(Inbox\)/ })).toBeInTheDocument();
    expect(within(moveDialog).getByRole("option", { name: /家庭网络/ })).toBeInTheDocument();
    fireEvent.click(within(moveDialog).getByRole("option", { name: /收件箱 \(Inbox\)/ }));
    await waitFor(() => {
      expect(
        calls.some(
          (c) =>
            c.method === "PATCH" &&
            c.url === "/api/v1/items/itm_01JVIDEO" &&
            (c.body as { folder_id?: string | null })?.folder_id === null,
        ),
      ).toBe(true);
    });

    // Single-item "移入回收站"
    fireEvent.contextMenu(listItemHeading, { clientX: 140, clientY: 160 });
    fireEvent.click(screen.getByRole("menuitem", { name: "移入回收站" }));
    await waitFor(() => {
      expect(calls.some((c) => c.method === "DELETE" && c.url === "/api/v1/items/itm_01JVIDEO")).toBe(true);
    });
    expect(await screen.findByRole("status")).toHaveTextContent("已移入回收站");

    // 6. Card view item context menu -> 编辑详情 opens ItemDetailDrawer (and right-click inside textarea bypasses menu)
    const switcher = screen.getByRole("group", { name: "切换展示视图" });
    fireEvent.click(within(switcher).getByRole("button", { name: "卡片" }));
    const cardTitle = await screen.findByText("家庭软路由 OpenWrt 实操教程");
    fireEvent.contextMenu(cardTitle, { clientX: 200, clientY: 200 });
    fireEvent.click(screen.getByRole("menuitem", { name: "编辑详情" }));
    const drawer = await screen.findByLabelText("条目详情");
    const noteTextarea = within(drawer).getByLabelText(/个人笔记/);
    fireEvent.contextMenu(noteTextarea, { clientX: 300, clientY: 300 });
    expect(screen.queryByRole("menu", { name: "条目操作菜单" })).not.toBeInTheDocument();
    fireEvent.click(within(drawer).getByRole("button", { name: "关闭详情抽屉" }));

    // 7. Table view item context menu -> Multi-selection batch move & batch trash
    fireEvent.click(within(switcher).getByRole("button", { name: "表格" }));
    const check1 = await screen.findByLabelText("选择条目 家庭软路由 OpenWrt 实操教程");
    const check2 = screen.getByLabelText("选择条目 example/openwrt-tool");
    fireEvent.click(check1);
    fireEvent.click(check2);

    const tableRowText = screen.getByText("example/openwrt-tool");
    fireEvent.contextMenu(tableRowText, { clientX: 240, clientY: 240 });
    const batchMenu = await screen.findByRole("menu", { name: "条目操作菜单" });
    expect(within(batchMenu).getByText("已选 2 项")).toBeInTheDocument();
    expect(
      within(batchMenu).getByRole("menuitem", { name: "移动已选 2 项到文件夹…" }),
    ).toBeInTheDocument();
    expect(
      within(batchMenu).getByRole("menuitem", { name: "将已选 2 项移入回收站" }),
    ).toBeInTheDocument();

    fireEvent.click(
      within(batchMenu).getByRole("menuitem", { name: "移动已选 2 项到文件夹…" }),
    );
    const batchMoveDialog = await screen.findByRole("dialog", { name: "移动已选 2 项到文件夹" });
    fireEvent.click(within(batchMoveDialog).getByRole("option", { name: /家庭网络/ }));
    await waitFor(() => {
      expect(
        calls.some(
          (c) =>
            c.method === "POST" &&
            c.url === "/api/v1/items/batch" &&
            (c.body as { folder_id?: string; item_ids?: string[] })?.folder_id === "fld_01JNET" &&
            (c.body as { item_ids?: string[] })?.item_ids?.length === 2,
        ),
      ).toBe(true);
    });

    // Re-select both items and test batch move from floating batch action bar
    fireEvent.click(screen.getByLabelText("选择条目 家庭软路由 OpenWrt 实操教程"));
    fireEvent.click(screen.getByLabelText("选择条目 example/openwrt-tool"));
    const batchBar = screen.getByRole("region", { name: "批量操作栏" });
    fireEvent.click(within(batchBar).getByRole("button", { name: "移动到文件夹…" }));
    const barMoveDialog = await screen.findByRole("dialog", { name: "移动已选 2 项到文件夹" });
    fireEvent.click(within(barMoveDialog).getByRole("option", { name: /收件箱 \(Inbox\)/ }));
    await waitFor(() => {
      expect(
        calls.some(
          (c) =>
            c.method === "POST" &&
            c.url === "/api/v1/items/batch" &&
            (c.body as { folder_id?: string | null; item_ids?: string[] })?.folder_id === null &&
            (c.body as { item_ids?: string[] })?.item_ids?.length === 2,
        ),
      ).toBe(true);
    });

    // Re-select both items and test batch move to trash
    fireEvent.click(screen.getByLabelText("选择条目 家庭软路由 OpenWrt 实操教程"));
    fireEvent.click(screen.getByLabelText("选择条目 example/openwrt-tool"));
    fireEvent.contextMenu(screen.getByText("example/openwrt-tool"), { clientX: 240, clientY: 240 });
    fireEvent.click(screen.getByRole("menuitem", { name: "将已选 2 项移入回收站" }));
    await waitFor(() => {
      expect(calls.some((c) => c.method === "DELETE" && c.url === "/api/v1/items/itm_01JVIDEO")).toBe(true);
      expect(calls.some((c) => c.method === "DELETE" && c.url === "/api/v1/items/itm_01JREPO")).toBe(true);
    });

    // 8. Trash scope context menu: Restore & Purge with confirmation
    fireEvent.click(screen.getByRole("button", { name: /回收站/ }));
    const trashRow = await screen.findByText("回收站待处理条目");
    fireEvent.contextMenu(trashRow, { clientX: 180, clientY: 180 });
    const trashMenu = await screen.findByRole("menu", { name: "条目操作菜单" });
    expect(within(trashMenu).getByRole("menuitem", { name: "还原条目" })).toBeInTheDocument();
    expect(within(trashMenu).getByRole("menuitem", { name: "彻底清除" })).toBeInTheDocument();
    expect(within(trashMenu).queryByRole("menuitem", { name: "移入回收站" })).not.toBeInTheDocument();

    fireEvent.click(within(trashMenu).getByRole("menuitem", { name: "还原条目" }));
    await waitFor(() => {
      expect(
        calls.some((c) => c.method === "POST" && c.url === "/api/v1/items/itm_01JTRASH/restore"),
      ).toBe(true);
    });

    fireEvent.contextMenu(trashRow, { clientX: 180, clientY: 180 });
    fireEvent.click(screen.getByRole("menuitem", { name: "彻底清除" }));
    expect(confirmSpy).toHaveBeenCalled();
    await waitFor(() => {
      expect(
        calls.some((c) => c.method === "DELETE" && c.url === "/api/v1/items/itm_01JTRASH/purge"),
      ).toBe(true);
    });
  });

  it("replaces cramped Sidebar hover icons with single ⋯ button and wires Folder & SmartList context menus (#61)", async () => {
    let leafIsPrivate = false;
    const { mockFn, calls } = createMockFetch({
      "GET /api/v1/folders": () =>
        jsonResponse({
          structure_version: 42,
          inbox_count: 5,
          trash_count: 1,
          folders: [
            {
              id: "fld_01JTECH",
              name: "技术",
              icon: "",
              sort_order: 0,
              is_private: false,
              item_count: 0,
              subtree_item_count: 3,
              created_at: "2026-12-01T00:00:00Z",
              updated_at: "2026-12-01T00:00:00Z",
            },
            {
              id: "fld_01JNET",
              parent_id: "fld_01JTECH",
              name: "家庭网络",
              icon: "",
              sort_order: 0,
              is_private: leafIsPrivate,
              item_count: 3,
              subtree_item_count: 3,
              created_at: "2026-12-01T00:00:00Z",
              updated_at: "2026-12-01T00:00:00Z",
            },
          ],
          tree: [
            {
              id: "fld_01JTECH",
              name: "技术",
              icon: "",
              sort_order: 0,
              is_private: false,
              item_count: 0,
              subtree_item_count: 3,
              created_at: "2026-12-01T00:00:00Z",
              updated_at: "2026-12-01T00:00:00Z",
              children: [
                {
                  id: "fld_01JNET",
                  parent_id: "fld_01JTECH",
                  name: "家庭网络",
                  icon: "",
                  sort_order: 0,
                  is_private: leafIsPrivate,
                  item_count: 3,
                  subtree_item_count: 3,
                  created_at: "2026-12-01T00:00:00Z",
                  updated_at: "2026-12-01T00:00:00Z",
                  children: [],
                },
              ],
            },
          ],
        }),
      "PATCH /api/v1/folders/fld_01JNET": (req) => {
        leafIsPrivate = Boolean((req.body as { is_private?: boolean })?.is_private);
        return jsonResponse({
          id: "fld_01JNET",
          parent_id: "fld_01JTECH",
          name: "家庭网络",
          icon: "",
          sort_order: 0,
          is_private: leafIsPrivate,
          item_count: 3,
          subtree_item_count: 3,
          created_at: "2026-12-01T00:00:00Z",
          updated_at: "2026-12-24T00:00:00Z",
        });
      },
      "DELETE /api/v1/folders/fld_01JNET": () => jsonResponse({ ok: true }),
      "DELETE /api/v1/smartlists/smt_01JBILI": () => jsonResponse({ ok: true }),
    });
    vi.stubGlobal("fetch", mockFn);
    const confirmSpy = vi.spyOn(window, "confirm").mockReturnValue(true);

    renderApp("/");
    const sidebar = (await screen.findByText("技术")).closest("aside")!;
    expect(sidebar).toBeInTheDocument();

    // 1. Old cramped hover buttons are gone; only a single ⋯ menu button per Folder / SmartList row exists.
    expect(within(sidebar).queryByLabelText("在 技术 下新建子文件夹")).not.toBeInTheDocument();
    expect(within(sidebar).queryByLabelText("编辑文件夹 技术")).not.toBeInTheDocument();
    expect(within(sidebar).queryByLabelText("合并文件夹 技术")).not.toBeInTheDocument();
    expect(within(sidebar).queryByLabelText("删除文件夹 家庭网络")).not.toBeInTheDocument();
    expect(within(sidebar).queryByLabelText("编辑视图 B站收藏")).not.toBeInTheDocument();

    const parentFolderTrigger = within(sidebar).getByRole("button", { name: "文件夹操作 技术" });
    const leafFolderTrigger = within(sidebar).getByRole("button", { name: "文件夹操作 家庭网络" });
    const smartListTrigger = within(sidebar).getByRole("button", { name: "视图操作 B站收藏" });
    expect(parentFolderTrigger).toHaveAttribute("aria-haspopup", "menu");
    expect(leafFolderTrigger).toHaveAttribute("aria-haspopup", "menu");
    expect(smartListTrigger).toHaveAttribute("aria-haspopup", "menu");

    // 2. Clicking ⋯ on non-leaf folder opens Folder menu WITHOUT "删除文件夹"
    fireEvent.click(parentFolderTrigger);
    const parentMenu = await screen.findByRole("menu", { name: "文件夹操作菜单" });
    expect(within(parentMenu).getByRole("menuitem", { name: "新建子文件夹" })).toBeInTheDocument();
    expect(within(parentMenu).getByRole("menuitem", { name: "重命名 / 编辑" })).toBeInTheDocument();
    expect(within(parentMenu).getByRole("menuitem", { name: "合并到其他文件夹" })).toBeInTheDocument();
    expect(within(parentMenu).getByRole("menuitem", { name: "设为隐私文件夹" })).toBeInTheDocument();
    expect(within(parentMenu).queryByRole("menuitem", { name: "删除文件夹" })).not.toBeInTheDocument();

    // Clicking the same ⋯ trigger toggles menu closed
    fireEvent.click(parentFolderTrigger);
    expect(screen.queryByRole("menu", { name: "文件夹操作菜单" })).not.toBeInTheDocument();

    // 3. Right-clicking leaf folder ("家庭网络") opens Folder menu WITH "删除文件夹" & toggles privacy
    const leafFolderBtn = within(sidebar).getByRole("button", { name: "家庭网络" });
    fireEvent.contextMenu(leafFolderBtn, { clientX: 80, clientY: 220 });
    const leafMenu = await screen.findByRole("menu", { name: "文件夹操作菜单" });
    expect(within(leafMenu).getByRole("menuitem", { name: "删除文件夹" })).toBeInTheDocument();

    fireEvent.click(within(leafMenu).getByRole("menuitem", { name: "设为隐私文件夹" }));
    await waitFor(() => {
      expect(
        calls.some(
          (c) =>
            c.method === "PATCH" &&
            c.url === "/api/v1/folders/fld_01JNET" &&
            (c.body as { is_private?: boolean })?.is_private === true,
        ),
      ).toBe(true);
    });

    // After refetch, folder is private so menu offers "取消隐私文件夹"
    await waitFor(() => {
      expect(within(sidebar).getByTitle("隐私文件夹")).toBeInTheDocument();
    });
    fireEvent.contextMenu(leafFolderBtn, { clientX: 80, clientY: 220 });
    fireEvent.click(await screen.findByRole("menuitem", { name: "取消隐私文件夹" }));
    await waitFor(() => {
      expect(
        calls.some(
          (c) =>
            c.method === "PATCH" &&
            c.url === "/api/v1/folders/fld_01JNET" &&
            (c.body as { is_private?: boolean })?.is_private === false,
        ),
      ).toBe(true);
    });

    // Open merge dialog via context menu
    fireEvent.contextMenu(leafFolderBtn, { clientX: 80, clientY: 220 });
    fireEvent.click(screen.getByRole("menuitem", { name: "合并到其他文件夹" }));
    expect(await screen.findByText("合并文件夹 · 家庭网络")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "关闭弹窗" }));

    // Delete leaf folder via context menu
    fireEvent.contextMenu(leafFolderBtn, { clientX: 80, clientY: 220 });
    fireEvent.click(screen.getByRole("menuitem", { name: "删除文件夹" }));
    expect(confirmSpy).toHaveBeenCalled();
    await waitFor(() => {
      expect(calls.some((c) => c.method === "DELETE" && c.url === "/api/v1/folders/fld_01JNET")).toBe(
        true,
      );
    });

    // 4. SmartList context menu via ⋯ button and right-click
    fireEvent.click(smartListTrigger);
    const slMenu = await screen.findByRole("menu", { name: "视图操作菜单" });
    expect(within(slMenu).getByRole("menuitem", { name: "新建子视图" })).toBeInTheDocument();
    expect(within(slMenu).getByRole("menuitem", { name: "编辑视图" })).toBeInTheDocument();
    expect(within(slMenu).getByRole("menuitem", { name: "删除视图" })).toBeInTheDocument();

    fireEvent.click(within(slMenu).getByRole("menuitem", { name: "编辑视图" }));
    expect(await screen.findByRole("dialog", { name: /编辑 SmartList 视图/ })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "关闭视图编辑器" }));

    // Shift + Right-Click on SmartList preserves native browser menu
    const slRowBtn = within(sidebar).getByRole("button", { name: "B站收藏" });
    fireEvent.contextMenu(slRowBtn, { shiftKey: true, clientX: 90, clientY: 320 });
    expect(screen.queryByRole("menu", { name: "视图操作菜单" })).not.toBeInTheDocument();

    // Right-click SmartList and delete
    fireEvent.contextMenu(slRowBtn, { clientX: 90, clientY: 320 });
    fireEvent.click(screen.getByRole("menuitem", { name: "删除视图" }));
    await waitFor(() => {
      expect(calls.some((c) => c.method === "DELETE" && c.url === "/api/v1/smartlists/smt_01JBILI")).toBe(
        true,
      );
    });
  });
});

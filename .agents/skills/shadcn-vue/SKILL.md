---
name: shadcn-vue
description: >-
  Give the assistant project-aware shadcn-vue context for termux-panel:
  components.json, the registry-only install rule, CLI usage behind the local
  proxy, reka-ui composition, theming, and the traps this project already hit.
  Use when working on anything under web/src — UI components, forms, dialogs,
  toasts, theming. Overview aligns with https://www.shadcn-vue.com/docs/skills;
  full upstream skill text is vendored under vendor/shadcn-vue/.
---

<!-- Canonical overview: https://www.shadcn-vue.com/docs/skills -->

# Skills (shadcn-vue)

Skills give AI assistants project-aware context about shadcn-vue. When used, the assistant knows how to find, install, compose, and customize components using the correct APIs and patterns for this project.

The skill reads `web/components.json` and provides framework, aliases, installed components, icon library, and resolved paths so it can generate correct code on the first try.

---

## Hard rules for this repository

These come first because they have already been violated once, at the cost of a full re-migration:

1. **Every component in `web/src/components/ui/` comes from the registry via the CLI.** Never hand-write a component, a "slimmed-down" variant, or a same-named substitute — not to save a dependency, not to save bundle size, not because the registry version looks heavy. If you think the registry component is wrong for the panel, say so and let the user decide.
2. **Install with `npx`**, from `web/`. Not by copying files out of the registry JSON, not by fetching raw GitHub.
3. **Outbound network needs the proxy** (`http://127.0.0.1:7890`). npm itself goes to `registry.npmmirror.com` and should bypass it.

```bash
cd web
HTTPS_PROXY=http://127.0.0.1:7890 HTTP_PROXY=http://127.0.0.1:7890 \
  NO_PROXY=registry.npmmirror.com,localhost,127.0.0.1 \
  npx --yes shadcn-vue@latest add <component>
```

4. **Git exists, but back up before `--overwrite`.** This repo was initialized as a git repository on 2026-09-12; commit first, and still copy `web/src/components/ui/` somewhere before an `--overwrite` — anything uncommitted is not recoverable from git.
5. **Project-specific additions to an installed component are allowed; rewrites are not.** Extending `badgeVariants` with `ok`/`warn` is fine. Replacing `Badge.vue` with your own is not. Mark such edits with a comment saying they are project additions.

Full detail and the current inventory of deviations: [`rules/termux-panel.md`](./rules/termux-panel.md).

---

## Project context

Run this for ground truth instead of assuming:

```bash
cd web && npx --yes shadcn-vue@latest info --json   # proxy env as above
```

As of 2026-08-28 (CLI 2.8.2):

| Field | Value |
| --- | --- |
| framework | `vite`, TypeScript, `src/` layout |
| tailwind | v4, no config file, tokens in `web/src/style.css` |
| style | `new-york` → the CLI resolves the registry URL to `new-york-v4` because tailwind is v4 |
| iconLibrary | `tabler` → `@tabler/icons-vue`; the CLI rewrites upstream `@lucide/vue` imports on install |
| packageManager | `pnpm` (the CLI uses it for dependency installs; the *shadcn-vue CLI itself* is still run with `npx` per rule 2) |
| aliases | `@/components`, `@/components/ui`, `@/lib`, `@/lib/utils`, `@/composables` |
| registry | `https://shadcn-vue.com/r/styles/{style}/{name}.json` |

**`info --json` does not list installed components in 2.8.2.** To see what is installed, list `web/src/components/ui/`.

---

## Where the vendored upstream text does not apply here

The vendored bundle documents a newer generation than this project's installed components. Verified against the actual files in `web/src/components/ui/`:

- **`data-icon` does not work here.** Upstream tells you to write `<SearchIcon data-icon="inline-start" />` inside `Button`. The installed `new-york-v4` `Button.vue` has no such handling — it sizes icons through `[&_svg:not([class*='size-'])]:size-4` and spaces them with `gap-2` in `buttonVariants`. Pass a bare icon as the first or last child; adding `data-icon` is a no-op attribute.
- **Presets (`nova`, `vega`, `apply <code>`) are not this project's world.** `components.json` predates them and has no `base` field. Don't run `apply` or `init --preset` here.
- **Field-based forms are not adopted.** The registry has `field`, but every form in `web/src` is `div.grid gap-1.5` + `Label` + control. Upstream's "forms use `FieldGroup` + `Field`" is a real improvement, not a bug to fix silently — propose it, don't rewrite forms mid-task.
- Everything else in the vendored rules (semantic colors, `gap-*` over `space-*`, `size-*`, `cn()`, no manual `z-index`, no manual `dark:` overrides) does apply, and the project already complies.

---

## How it works

1. **Project detection** — applies when `components.json` exists (here: `web/components.json`).
2. **Context injection** — `shadcn-vue info --json` is ground truth for imports, aliases, and paths.
3. **Pattern enforcement** — [`rules/termux-panel.md`](./rules/termux-panel.md) first (it wins on conflict), then [`vendor/shadcn-vue/rules/`](./vendor/shadcn-vue/rules/) for general markup checks.
4. **Component discovery** — `npx shadcn-vue@latest search @shadcn -q "<term>"`, or read [`vendor/shadcn-vue/registry-index.md`](./vendor/shadcn-vue/registry-index.md) for the full list of 66 items. Check the list before concluding a component doesn't exist — `native-select`, `sonner`, `spinner`, `empty`, `progress`, and `tooltip` all exist and were all hand-rolled here at some point.

---

## Learn more (web)

- [Skills](https://www.shadcn-vue.com/docs/skills) — canonical overview; official install is `pnpm dlx skills add unovue/shadcn-vue`
- [CLI](https://www.shadcn-vue.com/docs/cli) — complements [`vendor/shadcn-vue/cli.md`](./vendor/shadcn-vue/cli.md)
- [Theming](https://www.shadcn-vue.com/docs/theming)
- [Registry](https://www.shadcn-vue.com/docs/registry)
- [reka-ui](https://reka-ui.com) — the primitives underneath; component props forward to these

---

## Vendored upstream bundle (deep rules)

Snapshot from [unovue/shadcn-vue `skills/shadcn-vue`](https://github.com/unovue/shadcn-vue/tree/dev/skills/shadcn-vue); revision note in [`vendor/shadcn-vue/UPSTREAM.txt`](./vendor/shadcn-vue/UPSTREAM.txt). The upstream workflow is stored as a reference file with its skill frontmatter removed, so the vendored copy is not discovered as a second local skill.

| Doc | Path |
| --- | --- |
| **Project rules (read first)** | [`rules/termux-panel.md`](./rules/termux-panel.md) |
| Registry inventory (66 items) | [`vendor/shadcn-vue/registry-index.md`](./vendor/shadcn-vue/registry-index.md) |
| Official shadcn-vue workflow reference | [`vendor/shadcn-vue/official-shadcn-vue-workflow.md`](./vendor/shadcn-vue/official-shadcn-vue-workflow.md) |
| CLI reference | [`vendor/shadcn-vue/cli.md`](./vendor/shadcn-vue/cli.md) |
| Theming / customization | [`vendor/shadcn-vue/customization.md`](./vendor/shadcn-vue/customization.md) |
| MCP | [`vendor/shadcn-vue/mcp.md`](./vendor/shadcn-vue/mcp.md) |
| Forms | [`vendor/shadcn-vue/rules/forms.md`](./vendor/shadcn-vue/rules/forms.md) |
| Composition | [`vendor/shadcn-vue/rules/composition.md`](./vendor/shadcn-vue/rules/composition.md) |
| Icons | [`vendor/shadcn-vue/rules/icons.md`](./vendor/shadcn-vue/rules/icons.md) |
| Styling | [`vendor/shadcn-vue/rules/styling.md`](./vendor/shadcn-vue/rules/styling.md) |

**Workflow:** Prefer this **root** `SKILL.md` for repo paths (`web/`, npx, proxy) and [`rules/termux-panel.md`](./rules/termux-panel.md) for what this codebase actually does. Read **`vendor/shadcn-vue/official-shadcn-vue-workflow.md`** only when you need the complete official component, registry, or preset workflow. Use **`vendor/shadcn-vue/rules/*.md`** when validating concrete markup.

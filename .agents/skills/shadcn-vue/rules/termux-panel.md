# Project rules — termux-panel

These override the vendored upstream text wherever the two disagree. Everything here was verified
against `web/src` on 2026-08-28, not inferred.

## Contents

- Registry-only, installed with npx
- Back up before overwriting (git exists now)
- Extending an installed component
- The theme bug that started all of this
- tailwind-merge and breakpoint-prefixed classes
- NativeSelect's wrapper is `w-fit`
- Reaching component internals through `data-slot`
- AlertDialogAction / AlertDialogCancel swallow the click
- Chinese UI strings inside installed components
- Toasts go through `@/lib/toast`
- Long forms in a Dialog
- Known deviations still outstanding

---

## Registry-only, installed with npx

Nothing in `web/src/components/ui/` may be hand-written. On 2026-08-28 an audit found all 13 component
directories — 46 files — were hand-written lookalikes rather than registry output. The tell was simple:
`data-slot` appeared **zero** times in the whole tree, while nearly every registry component carries it.

The lookalikes had systematically dropped the dark-mode classes (`dark:bg-input/30`,
`dark:hover:bg-input/50`, `border-input`, `aria-invalid:*`), which is why the theme was subtly wrong in
more places than the one the user noticed.

Two ways to check for a regression, cheapest first:

```bash
cd web
# 41 of 46 .vue files should contain data-slot. Zero, or a big drop, means someone hand-wrote again.
echo "$(grep -rl 'data-slot' src/components/ui --include=*.vue | wc -l) / $(find src/components/ui -name '*.vue' | wc -l)"
```

The five legitimate exceptions that carry no `data-slot`: `AlertDialogAction`, `AlertDialogCancel`,
`DialogScrollContent`, `Sonner`, `TableEmpty`. Anything else missing it is suspect.

For a real answer, ask the CLI instead of grepping — it compares against the registry for you:

```bash
npx --yes shadcn-vue@latest add <component> --dry-run          # what would change
npx --yes shadcn-vue@latest add <component> --diff <file>      # local vs upstream
```

Local drift is expected in the handful of files listed under "Extending an installed component",
"Chinese UI strings", and the CLI's own rewrites (alias paths, `@lucide/vue` → `@tabler/icons-vue`).
Drift anywhere else needs an explanation.

---

## Back up before overwriting (git exists now)

This repo was initialized as a git repository on 2026-09-12: commit before an `--overwrite`, and for
anything still uncommitted make a manual copy — `git checkout` only restores what was committed:

```bash
cd web && cp -r src/components/ui ".ui-backup-$(date +%F)"
```

The 2026-08-28 migration left `web/.ui-backup-2026-08-28/` behind for exactly this reason (local-only,
gitignored). Delete old backups only when the user says so.

---

## Extending an installed component

Allowed, and preferred over a fork. Keep the upstream file otherwise byte-identical so the next
`add --diff` stays readable, and comment the addition.

The panel reports health, so `badgeVariants` in `src/components/ui/badge/index.ts` carries two variants
upstream does not ship, used in eight places across `OverviewView`, `ServicesView`, `SettingsView`,
`TerminalView`, and `FilesView`:

```ts
// Project additions: the panel reports health, so it needs a "this is
// fine" and a "look at this" badge next to the four upstream variants.
ok:   "border-transparent bg-ok/15 text-ok [a&]:hover:bg-ok/25",
warn: "border-transparent bg-warn/15 text-warn [a&]:hover:bg-warn/25",
```

`--ok` and `--warn` are defined for both themes in `src/style.css`. Re-apply this after any
`add badge --overwrite`; typecheck catches it if you forget.

---

## The theme bug that started all of this

The hand-written `NativeSelect` styled only the `<select>`, never the options. In dark mode the option
text inherited a near-white `--foreground` while the popup background fell back to the browser's light
default — white on white.

The registry fix is structural, not a class tweak: `native-select` ships three components, and the two
option components carry `bg-popover text-popover-foreground`.

**Incorrect:**

```html
<NativeSelect v-model="value">
  <option value="">None</option>
  <optgroup label="Group"><option value="a">A</option></optgroup>
</NativeSelect>
```

**Correct:**

```html
<NativeSelect v-model="value">
  <NativeSelectOption value="">None</NativeSelectOption>
  <NativeSelectOptGroup label="Group">
    <NativeSelectOption value="a">A</NativeSelectOption>
  </NativeSelectOptGroup>
</NativeSelect>
```

Same rule for any native control the registry wraps: if it ships a sub-component, use it.

---

## tailwind-merge and breakpoint-prefixed classes

`cn()` can only replace a class with one at the same variant. Upstream `DialogContent` sets
`max-w-[calc(100%-2rem)] sm:max-w-lg`, so an unprefixed override at the call site loses above `sm`.

```html
<DialogContent class="max-w-4xl">     <!-- wrong: sm:max-w-lg still wins ≥640px -->
<DialogContent class="sm:max-w-4xl">  <!-- correct -->
```

Live examples: `FilesView.vue` (`sm:max-w-4xl`) and `PromptDialog.vue` (`sm:max-w-sm`). Before
overriding any class on an installed component, read its class string and match the variant.

---

## NativeSelect's wrapper is `w-fit`

Upstream wraps the `<select>` in `<div class="... w-fit">` and forwards `class` and `$attrs` to the
inner `<select>`, so nothing you pass reaches the wrapper. With long option labels the wrapper grows to
the widest option and overflows its column.

Constrain it from the parent instead of editing the component:

```html
<div class="grid gap-1.5 *:data-[slot=native-select-wrapper]:w-full">
  <Label for="x">…</Label>
  <NativeSelect id="x" v-model="value">…</NativeSelect>
</div>
```

Used in `SettingsView.vue` and `ServiceFormDialog.vue`. Verify it compiled — the built CSS should
contain `[data-slot=native-select-wrapper]{width:100%}`.

---

## Reaching component internals through `data-slot`

That is what `data-slot` is for. Prefer a `*:data-[slot=…]:` or `[&_[data-slot=…]]:` variant on a
parent over editing an installed file. Available slots are visible in the component source.

---

## AlertDialogAction / AlertDialogCancel swallow the click

Both are `DialogClose` underneath, and Vue runs a component's own handler before a listener inherited
from the parent. So `@click="settle(true)"` on an `AlertDialogAction` fires *after* the close has driven
the `open` setter and already resolved the promise with `false`: every confirm silently answered "no".

`ConfirmDialog.vue` therefore owns plain `Button`s inside `AlertDialogFooter`. Do not "clean that up"
into the standard composition — the comment in the file explains why, and `npm run check:ui` is what
catches the regression.

---

## Chinese UI strings inside installed components

The panel's UI is Chinese. Registry components ship English visible and `sr-only` text; re-localize
after install. Currently: `关闭` in `DialogContent.vue` and `DialogScrollContent.vue`.

---

## Toasts go through `@/lib/toast`

The registry component is `sonner` (`vue-sonner`), mounted once in `App.vue` with the panel's
placement and timing as props:

```html
<Toaster position="top-center" :duration="4500" close-button />
```

`vue-sonner/style.css` is imported from `src/style.css`. Call sites import `toast` from `@/lib/toast`,
not from `vue-sonner` directly — that adapter exists only because ~30 call sites pass whatever `catch`
gave them (`unknown`) and sonner needs a string. Adding an adapter is fine; re-implementing a toast
component is not.

---

## Long forms in a Dialog

A tall form on a phone must scroll rather than run off screen. Upstream `DialogContent` does not cap
its height, so pass it at the call site (`ServiceFormDialog.vue`):

```html
<DialogContent class="max-h-[calc(100dvh-2rem)] overflow-y-auto">
```

`DialogScrollContent` is the registry's alternative, but its content is `max-w-lg` unprefixed with no
side margin, so it touches both screen edges on a phone. Prefer the call-site class here.

---

## Known deviations still outstanding

Real gaps, not bugs to fix mid-task. Propose before acting:

| Hand-rolled | Registry component | Where |
| --- | --- | --- |
| meter div with inline width | `progress` | `StatTile.vue` |
| `IconLoader2` + `animate-spin` | `spinner` | `LoginView`, `ServicesView` ×2, `FilesView` ×2 |
| text inside a `TableCell` | `TableEmpty` / `empty` | `FilesView`, `ServicesView` |
| `title="…"` attributes | `tooltip` | `App.vue` + three views |
| `<p role="alert">` | `alert` | `LoginView.vue` |
| `Button` row as a tab strip | `tabs` | `FilesView.vue` — closable multi-tabs, `Tabs` does not model this; needs discussion |
| uPlot charts | `chart` (Unovis) | `MetricChart.vue` — deliberate, bundle size; do not swap without asking |
| `div.grid gap-1.5` + `Label` | `field` | every form in `web/src` |

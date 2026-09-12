# Registry inventory

Snapshot of `https://www.shadcn-vue.com/r/index.json`, fetched 2026-08-28. 66 items.

Generated, not hand-written — regenerate with:

```bash
curl -x http://127.0.0.1:7890 -sS https://www.shadcn-vue.com/r/index.json
```

**Read this before concluding a component does not exist.** `native-select`, `sonner`, `spinner`,
`empty`, `progress`, `tooltip`, and `skeleton` are all here, and each was hand-rolled in this
project at some point instead of installed.

`✓` = a directory of that name exists in `web/src/components/ui/` today.

| Component | Installed | npm deps | Files |
| --- | :-: | --- | --: |
| `accordion` |  | reka-ui, @vueuse/core | 5 |
| `alert` |  | — | 4 |
| `alert-dialog` | ✓ | reka-ui, @vueuse/core | 10 |
| `aspect-ratio` |  | reka-ui | 2 |
| `attachment` |  | reka-ui | 10 |
| `avatar` |  | reka-ui, @vueuse/core | 4 |
| `badge` | ✓ | reka-ui, @vueuse/core | 2 |
| `breadcrumb` |  | reka-ui | 8 |
| `bubble` |  | reka-ui | 5 |
| `button` | ✓ | reka-ui | 2 |
| `button-group` |  | reka-ui, @vueuse/core | 4 |
| `calendar` |  | reka-ui, @vueuse/core | 13 |
| `card` | ✓ | — | 8 |
| `carousel` |  | embla-carousel-vue, @vueuse/core | 8 |
| `chart` |  | reka-ui, @vueuse/core | 6 |
| `checkbox` | ✓ | reka-ui, @vueuse/core | 2 |
| `collapsible` |  | reka-ui | 4 |
| `combobox` |  | reka-ui, @vueuse/core | 12 |
| `command` |  | reka-ui, @vueuse/core | 10 |
| `context-menu` |  | reka-ui, @vueuse/core | 16 |
| `dialog` | ✓ | reka-ui, @vueuse/core | 11 |
| `drawer` |  | reka-ui, @vueuse/core | 10 |
| `dropdown-menu` |  | reka-ui, @vueuse/core | 15 |
| `empty` |  | — | 7 |
| `field` |  | — | 11 |
| `form` |  | reka-ui, vee-validate, @vee-validate/zod, zod@3.25.76 | 8 |
| `hover-card` |  | reka-ui, @vueuse/core | 4 |
| `input` | ✓ | @vueuse/core | 2 |
| `input-group` |  | — | 7 |
| `input-otp` |  | vue-input-otp, @vueuse/core, reka-ui | 5 |
| `item` |  | reka-ui | 11 |
| `kbd` |  | — | 3 |
| `label` | ✓ | reka-ui, @vueuse/core | 2 |
| `marker` |  | reka-ui | 4 |
| `menubar` |  | reka-ui, @vueuse/core | 16 |
| `message` |  | reka-ui | 7 |
| `message-scroller` |  | — | 8 |
| `native-select` | ✓ | reka-ui, @vueuse/core | 4 |
| `navigation-menu` |  | reka-ui, @vueuse/core | 9 |
| `number-field` |  | reka-ui, @vueuse/core | 6 |
| `pagination` |  | reka-ui, @vueuse/core | 9 |
| `pin-input` |  | reka-ui, @vueuse/core | 5 |
| `popover` |  | reka-ui, @vueuse/core | 5 |
| `progress` |  | reka-ui, @vueuse/core | 2 |
| `questionnaire` |  | reka-ui | 17 |
| `radio-group` |  | reka-ui, @vueuse/core | 3 |
| `range-calendar` |  | reka-ui, @vueuse/core | 13 |
| `resizable` |  | reka-ui, @vueuse/core | 4 |
| `scroll-area` |  | reka-ui, @vueuse/core | 3 |
| `select` |  | reka-ui, @vueuse/core | 12 |
| `separator` |  | reka-ui, @vueuse/core | 2 |
| `sheet` |  | reka-ui, @vueuse/core | 10 |
| `sidebar` |  | reka-ui, @vueuse/core | 26 |
| `skeleton` |  | — | 2 |
| `slider` |  | reka-ui, @vueuse/core | 2 |
| `sonner` | ✓ | vue-sonner | 2 |
| `spinner` |  | — | 2 |
| `stepper` |  | reka-ui, @vueuse/core | 8 |
| `switch` | ✓ | reka-ui, @vueuse/core | 2 |
| `table` | ✓ | @vueuse/core | 10 |
| `tabs` |  | reka-ui, @vueuse/core | 5 |
| `tags-input` |  | reka-ui, @vueuse/core | 6 |
| `textarea` | ✓ | @vueuse/core | 2 |
| `toggle` |  | reka-ui, @vueuse/core | 2 |
| `toggle-group` |  | reka-ui, @vueuse/core | 3 |
| `tooltip` |  | reka-ui, @vueuse/core | 5 |

Install any of them with:

```bash
cd web
HTTPS_PROXY=http://127.0.0.1:7890 HTTP_PROXY=http://127.0.0.1:7890 \
  NO_PROXY=registry.npmmirror.com,localhost,127.0.0.1 \
  npx --yes shadcn-vue@latest add <name>
```
